// Package androidenergy reads Android's Perfetto battery counters over ADB.
package androidenergy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/iosenergy"
	"unityperf/internal/procutil"
)

const Config = `buffers { size_kb: 1024 fill_policy: RING_BUFFER }
write_into_file: true
file_write_period_ms: 1000
flush_period_ms: 1000
duration_ms: 3600000
max_file_size_bytes: 67108864
data_sources { config { name: "android.power" android_power_config {
 battery_poll_ms: 250
 battery_counters: BATTERY_COUNTER_CURRENT
 battery_counters: BATTERY_COUNTER_VOLTAGE
} } }`

// Each trace starts its own clock mapping. Device timestamps are CLOCK_BOOTTIME.
func Stream(ctx context.Context, serial string, receive func(iosenergy.Sample, string)) error {
	if err := checkPower(ctx, serial, adbforward.DefaultRun); err != nil {
		return err
	}
	modelCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	model, err := adbforward.DefaultRun(modelCtx, "-s", serial, "shell", "getprop", "ro.product.model")
	cancel()
	if err != nil {
		return err
	}
	if model == "SM-G9650" {
		return streamGalaxy(ctx, serial, receive)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	before := time.Now()
	out, err := adbforward.DefaultRun(probeCtx, "-s", serial, "shell", "cat /proc/uptime")
	after := time.Now()
	cancel()
	if err != nil {
		return err
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return errors.New("无法读取设备时钟")
	}
	uptime, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(uptime) || math.IsInf(uptime, 0) || uptime < 0 {
		return errors.New("无效的设备时钟")
	}
	clockOffset := before.UnixNano() + after.Sub(before).Nanoseconds()/2 - int64(uptime*1e9)
	tmp, err := os.CreateTemp("", "unityperf-power-*.pbtxt")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(Config); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	base := filepath.Base(tmp.Name())
	tracePath := "/data/misc/perfetto-traces/" + base + ".trace"
	tracePID := ""
	logPath := "/data/local/tmp/" + base + ".log"
	remote := "/data/misc/perfetto-configs/" + base
	prep, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err = adbforward.DefaultRun(prep, "-s", serial, "push", tmp.Name(), remote)
	cancel()
	if err != nil {
		return err
	}
	// Generated paths identify only processes and files belonging to this run.
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		listing, _ := adbforward.DefaultRun(clean, "-s", serial, "shell", "ps", "-A", "-o", "PID,ARGS")
		for _, line := range strings.Split(listing, "\n") {
			cols := strings.Fields(line)
			if len(cols) > 1 && (cols[1] == "perfetto" || cols[1] == "tail") && cols[len(cols)-1] == tracePath {
				if pid, err := strconv.Atoi(cols[0]); err == nil && pid > 1 {
					_, _ = adbforward.DefaultRun(clean, "-s", serial, "shell", "kill", "-TERM", cols[0])
				}
			}
		}
		_, _ = adbforward.DefaultRun(clean, "-s", serial, "shell", "rm", "-f", remote, tracePath, logPath)
	}()
	launch, cancel := context.WithTimeout(ctx, 35*time.Second)
	_, err = adbforward.DefaultRun(launch, "-s", serial, "shell", "perfetto --background-wait --txt -c "+remote+" -o "+tracePath+" > "+logPath+" 2>&1")
	output, readErr := adbforward.DefaultRun(launch, "-s", serial, "shell", "cat", logPath)
	if err == nil {
		err = readErr
	}
	cancel()
	if err != nil {
		return err
	}

	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	listing, err := adbforward.DefaultRun(query, "-s", serial, "shell", "ps", "-A", "-o", "PID,ARGS")
	cancel()
	if err != nil {
		return err
	}
	for _, line := range strings.Split(listing, "\n") {
		cols := strings.Fields(line)
		if len(cols) > 1 && cols[1] == "perfetto" && cols[len(cols)-1] == tracePath {
			if n, e := strconv.Atoi(cols[0]); e == nil && n > 1 {
				tracePID = cols[0]
				break
			}
		}
	}
	if tracePID == "" {
		return fmt.Errorf("无法启动 Perfetto: %s", output)
	}
	command := "exec tail -c +1 -f " + tracePath + " 2>/dev/null"
	streamCtx, stop := context.WithTimeout(ctx, time.Hour)
	defer stop()
	cmd := procutil.CommandContext(streamCtx, "adb", "-s", serial, "exec-out", command)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	count := 0
	// An unsupported battery source or a stopped trace must not leave the UI waiting forever.
	idle := time.AfterFunc(20*time.Second, stop)
	defer idle.Stop()
	var powerErr error
	var checked time.Time
	err = ReadTrace(pipe, func(timestamp int64, current, voltage float64) {
		if powerErr != nil || streamCtx.Err() != nil {
			return
		}
		// Perfetto flushes samples in batches. Recheck before publishing a batch.
		if time.Since(checked) >= time.Second {
			powerErr = checkPower(streamCtx, serial, adbforward.DefaultRun)
			if powerErr != nil {
				stop()
				return
			}
			checked = time.Now()
		}
		idle.Reset(20 * time.Second)
		watts := math.Abs(current) * voltage / 1e12
		ma := math.Abs(current) / 1000
		volts := voltage / 1e6
		receive(iosenergy.Sample{Source: "android-battery", TimeNS: timestamp + clockOffset, Device: serial, Name: "整机电池", Seconds: float64(timestamp) / 1e9, Values: [5]*float64{&watts, &ma, &volts}}, "")
		count++
	})
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if powerErr != nil {
		return powerErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if wait != nil {
		return fmt.Errorf("Perfetto: %v %s", wait, stderr.String())
	}
	if count == 0 {
		return errors.New("设备未返回电流和电压；需要支持 android.power 的系统")
	}
	return nil
}

// Fields reads only standard protobuf wire types and bounds every length before allocation.
func fields(data []byte, visit func(int, uint64, []byte)) error {
	for len(data) > 0 {
		key, n := binary.Uvarint(data)
		if n <= 0 || key>>3 == 0 {
			return errors.New("invalid protobuf field")
		}
		data = data[n:]
		var value uint64
		var body []byte
		switch key & 7 {
		case 0:
			value, n = binary.Uvarint(data)
			if n <= 0 {
				return io.ErrUnexpectedEOF
			}
			data = data[n:]
		case 1, 5:
			n = 8
			if key&7 == 5 {
				n = 4
			}
			if len(data) < n {
				return io.ErrUnexpectedEOF
			}
			data = data[n:]
		case 2:
			size, m := binary.Uvarint(data)
			if m <= 0 {
				return io.ErrUnexpectedEOF
			}
			data = data[m:]
			if size > uint64(len(data)) {
				return io.ErrUnexpectedEOF
			}
			body = data[:int(size)]
			data = data[int(size):]
		default:
			return errors.New("unsupported protobuf wire type")
		}
		visit(int(key>>3), value, body)
	}
	return nil
}
func ReadTrace(input io.Reader, receive func(int64, float64, float64)) error {
	r := bufio.NewReader(input)
	for {
		tag, err := binary.ReadUvarint(r)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if tag != 10 {
			return errors.New("invalid Perfetto trace packet")
		}
		size, err := binary.ReadUvarint(r)
		if err != nil {
			return err
		}
		if size > 4<<20 {
			return errors.New("Perfetto packet exceeds limit")
		}
		data := make([]byte, int(size))
		if _, err = io.ReadFull(r, data); err != nil {
			return err
		}
		var stamp uint64
		var battery []byte
		var clock uint64
		if err = fields(data, func(k int, v uint64, b []byte) {
			switch k {
			case 8:
				stamp = v
			case 38:
				battery = b
			case 58:
				clock = v
			}
		}); err != nil {
			return err
		}
		if battery == nil || stamp == 0 || (clock != 0 && clock != 6) {
			continue
		}
		var current, voltage int64
		var hasCurrent, hasVoltage bool
		var name string
		if err = fields(battery, func(k int, v uint64, b []byte) {
			switch k {
			case 3:
				current = int64(v)
				hasCurrent = true
			case 7:
				voltage = int64(v)
				hasVoltage = true
			case 5:
				name = string(b)
			}
		}); err != nil {
			return err
		}
		// Named secondary batteries must not be mistaken for a whole-device reading.
		if hasCurrent && hasVoltage && name == "" && voltage > 0 && voltage < 30000000 && math.Abs(float64(current)) < 100000000 {
			receive(int64(stamp), float64(current), float64(voltage))
		}
	}
}
