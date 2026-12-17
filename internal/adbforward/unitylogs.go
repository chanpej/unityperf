package adbforward

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"unityperf/internal/procutil"
)

var unityLogLine = regexp.MustCompile(`^([VDIWEAF])/Unity\s*\(\s*[0-9]+\): ?(.*)$`)

// Binary logcat preserves record boundaries, including blank lines in stacks.
// Text formatters prefix every physical line and lose this information.
func readUnityLogRecords(r io.Reader, emit func(string, string)) error {
	return readTimedUnityLogs(r, func(level, text string, _ int64) { emit(level, text) })
}

func readTimedUnityLogs(r io.Reader, emit func(string, string, int64)) error {
	var header [256]byte
	for {
		var prefix [4]byte
		if _, err := io.ReadFull(r, prefix[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		size := int(binary.LittleEndian.Uint16(prefix[:2]))
		headerSize := int(binary.LittleEndian.Uint16(prefix[2:]))
		if headerSize == 0 {
			headerSize = 20
		} // legacy logger_entry
		if headerSize < 20 || headerSize > 256 || size < 3 {
			return fmt.Errorf("invalid Android log record header")
		}
		if _, err := io.ReadFull(r, header[4:headerSize]); err != nil {
			return err
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(r, payload); err != nil {
			return err
		}
		tag, body, ok := bytes.Cut(payload[1:], []byte{0})
		if !ok || string(tag) != "Unity" {
			continue
		}
		level := "Log"
		switch payload[0] {
		case 5:
			level = "Warning"
		case 6, 7:
			level = "Error"
		}
		text := strings.ToValidUTF8(string(bytes.TrimSuffix(body, []byte{0})), "\ufffd")
		if text != "" {
			sec := binary.LittleEndian.Uint32(header[12:16])
			ns := binary.LittleEndian.Uint32(header[16:20])
			emit(level, text, int64(sec)*1000+int64(ns)/1e6)
		}
	}
}

func parseUnityLog(line string) (level, text string, ok bool) {
	parts := unityLogLine.FindStringSubmatch(line)
	if parts == nil {
		return "", "", false
	}
	level = "Log"
	switch parts[1] {
	case "W":
		level = "Warning"
	case "E", "F":
		level = "Error"
	case "A":
		level = "Assert"
	}
	return level, parts[2], true
}

func StreamUnityLogs(ctx context.Context, run Runner, serial, packageID string, emit func(string, string, int64, bool)) error {
	if err := ValidatePackageID(packageID); err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, adbTimeout)
	out, err := run(probeCtx, adbArgs(serial, "shell", "pidof", "-s", packageID)...)
	cancel()
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || pid <= 0 {
		return fmt.Errorf("未找到 Unity 应用进程 %s", packageID)
	}
	// Compare with the phone's own wall clock. The initial logcat tail can
	// predate the connection by hours, even if received alongside new frames.
	clockCtx, stopClock := context.WithTimeout(ctx, adbTimeout)
	clock, _ := run(clockCtx, adbArgs(serial, "shell", "date", "+%s%N")...)
	stopClock()
	started, errClock := strconv.ParseInt(strings.TrimSpace(clock), 10, 64)
	started /= 1e6
	tail := "500"
	if errClock != nil || started <= 0 {
		// No reliable device clock. Ask only for the last record, which may
		// be historical, and treat subsequent stream records as live.
		tail = "1"
		started = 0
	}
	// exec-out bypasses shell newline translation, which corrupts binary lengths.
	cmd := procutil.CommandContext(ctx, "adb", adbArgs(serial, "exec-out", "logcat", "--pid", strconv.Itoa(pid), "-B", "-T", tail, "-s", "Unity:V")...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	first := true
	if err := readTimedUnityLogs(stdout, func(level, text string, at int64) {
		emit(level, text, at, (started == 0 && first) || at < started)
		first = false
	}); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	return cmd.Wait()
}
