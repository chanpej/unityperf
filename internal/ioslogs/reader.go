// Package ioslogs reads the paired iPhone's public syslog and diagnostic reports.
package ioslogs

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"unityperf/internal/iosenergy"
	"unityperf/internal/procutil"
)

//go:embed worker.py
var worker string

const PreviewBytes = 2 << 20
const MaxCopyBytes = 128 << 20

type Entry struct {
	ID       uint64 `json:"id"`
	Time     string `json:"time"`
	PID      int    `json:"pid"`
	Process  string `json:"process"`
	Image    string `json:"image"`
	Level    string `json:"level"`
	Category string `json:"category"`
	Message  string `json:"message"`
}

type ReportList struct {
	Device string   `json:"device"`
	Names  []string `json:"names"`
}

type message struct {
	ReportList
	Row   *Entry `json:"row"`
	Ready bool   `json:"ready"`
	Size  int64  `json:"size"`
	Count int64  `json:"count"`
	Error string `json:"error"`
}

func command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	python, err := iosenergy.Python()
	if err != nil {
		return nil, err
	}
	parameters := append([]string{"-X", "utf8", "-u", "-c", worker}, args...)
	return procutil.CommandContext(ctx, python, parameters...), nil
}

func decode(line []byte) (message, error) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		return m, errors.New("iOS 日志服务返回了无法识别的数据")
	}
	if m.Error != "" {
		return m, errors.New(m.Error)
	}
	return m, nil
}

func Stream(ctx context.Context, ready func(), receive func(Entry)) error {
	cmd, err := command(ctx, "stream")
	if err != nil {
		return err
	}
	// On Windows a virtualenv launcher can spawn a second process. A closed
	// stdin also stops the interpreter when the launcher exits first.
	stop, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stop.Close()
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	closeOnCancel := context.AfterFunc(ctx, func() { stop.Close() })
	defer closeOnCancel()
	timeout := time.AfterFunc(32*time.Second, func() { stop.Close() })
	defer timeout.Stop()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(nil, 512<<10)
	for scanner.Scan() {
		m, e := decode(scanner.Bytes())
		if e != nil {
			err = e
			break
		}
		if m.Ready {
			timeout.Stop()
			ready()
		}
		if m.Row != nil {
			receive(*m.Row)
		}
	}
	stop.Close()
	if err != nil || scanner.Err() != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if scanner.Err() != nil {
		return fmt.Errorf("读取 iOS 日志失败：%w", scanner.Err())
	}
	return errors.New("iPhone 日志连接已关闭，请检查 USB 和信任状态后重连")
}

var datePattern = regexp.MustCompile(`\d{4}-\d\d-\d\d[-_ ]?\d{0,6}`)
var devicePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidName(name string) bool {
	file := strings.TrimPrefix(name, "Retired/")
	if file == "" || strings.ContainsAny(file, "/\\:") || strings.IndexFunc(file, unicode.IsControl) >= 0 {
		return false
	}
	switch strings.ToLower(path.Ext(file)) {
	case ".ips", ".crash", ".hang", ".spin", ".panic", ".diag", ".log":
		return true
	case ".synced":
		return strings.HasSuffix(strings.ToLower(file), ".ips.synced")
	}
	return false
}

func List(ctx context.Context) (ReportList, error) {
	cmd, err := command(ctx, "list")
	if err != nil {
		return ReportList{}, err
	}
	out, runErr := cmd.Output()
	if ctx.Err() != nil {
		return ReportList{}, errors.New("读取 iPhone 报告超时，请解锁手机并确认信任")
	}
	m, err := decode(out)
	if err != nil {
		return ReportList{}, err
	}
	if runErr != nil || !devicePattern.MatchString(m.Device) {
		return ReportList{}, errors.New("未能获取 iPhone 报告列表")
	}
	result := ReportList{Device: m.Device}
	dates := make(map[string]string)
	for _, name := range m.Names {
		if ValidName(name) {
			dates[name] = datePattern.FindString(name)
			result.Names = append(result.Names, name)
		}
	}
	sort.Slice(result.Names, func(i, j int) bool {
		a, b := result.Names[i], result.Names[j]
		if dates[a] == dates[b] {
			return a > b
		}
		return dates[a] > dates[b]
	})
	return result, nil
}

func Read(ctx context.Context, device, name string, preview bool, dst io.Writer) (int64, error) {
	if !ValidName(name) || !devicePattern.MatchString(device) {
		return 0, errors.New("请选择当前 iPhone 列表中的报告")
	}
	mode := "copy"
	if preview {
		mode = "preview"
	}
	cmd, err := command(ctx, mode, device, name)
	if err != nil {
		return 0, err
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	closeOnCancel := context.AfterFunc(ctx, func() { pipe.Close() })
	defer closeOnCancel()
	size, err := readReport(pipe, dst, preview)
	if err != nil {
		pipe.Close()
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return 0, errors.New("读取 iPhone 报告超时，请检查 USB 连接")
	}
	if err != nil {
		return 0, err
	}
	if waitErr != nil {
		return 0, errors.New("报告未完整传回，请刷新后重试")
	}
	return size, nil
}

func readReport(src io.Reader, dst io.Writer, preview bool) (int64, error) {
	reader := bufio.NewReaderSize(src, 32<<10)
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return 0, errors.New("未收到 iPhone 报告，请检查 USB 连接")
	}
	m, err := decode(header)
	if err != nil {
		return 0, err
	}
	want := m.Size
	if preview {
		want = min(want, PreviewBytes)
	}
	if want <= 0 || want > MaxCopyBytes || m.Count != want {
		return 0, errors.New("异常的 iPhone 报告大小")
	}
	n, err := io.Copy(dst, io.LimitReader(reader, want+1))
	if err != nil {
		return 0, err
	}
	if n != want {
		return 0, errors.New("报告未完整传回，请刷新后重试")
	}
	return m.Size, nil
}
