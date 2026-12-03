package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ADBLogTail reads a bounded snapshot without consuming or clearing the device log buffers.
func (p *PerfService) ADBLogTail(serial string) (string, error) {
	return p.ReadADBLogs(serial, "default", 500)
}

func (p *PerfService) ReadADBLogs(serial, buffer string, limit int) (string, error) {
	if limit != 200 && limit != 500 && limit != 2000 && limit != 5000 {
		return "", errors.New("无效的日志条数")
	}
	args := []string{"-s", serial, "logcat"}
	switch buffer {
	case "default":
	case "main", "system", "crash", "events", "all":
		args = append(args, "-b", buffer)
	default:
		return "", errors.New("无效的日志缓冲区")
	}
	if strings.TrimSpace(serial) == "" {
		return "", errors.New("请选择在线 ADB 设备")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.adbRun(ctx, append(args, "-d", "-t", strconv.Itoa(limit), "-v", "threadtime", "*:V")...)
}

func (p *PerfService) SaveADBLogText(path, text string) error {
	if !strings.EqualFold(filepath.Ext(path), ".txt") {
		return errors.New("日志文件请使用 .txt 后缀")
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".adb-log-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = out.WriteString(text)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}
