package capturectl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const MaxRequest = 1 << 20

func Decode(data []byte) (Request, *Result) {
	var req Request
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	d.DisallowUnknownFields()
	d.UseNumber()
	err := d.Decode(&req)
	if err == nil && d.Decode(new(any)) != io.EOF {
		err = errors.New("每行只允许一条请求")
	}
	if err == nil && req.Command == "" {
		err = errors.New("缺少 command")
	}
	if err != nil {
		problem := Failure(req, "invalid_json", err)
		return req, &problem
	}
	return req, nil
}

func writeResult(c net.Conn, r Result) {
	_ = c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if err := json.NewEncoder(c).Encode(r); err != nil {
		_ = json.NewEncoder(c).Encode(Failure(Request{Command: r.Command, ID: r.ID}, "encode", err))
	}
}

func Call(pid int, req Request, timeout time.Duration) Result {
	path, err := Address(pid)
	if err != nil {
		return Failure(req, "transport", err)
	}
	conn, err := net.DialTimeout("unix", path, min(timeout, 2*time.Second))
	if err != nil {
		return Failure(req, "unavailable", fmt.Errorf("无法连接 UnityPerf PID %d，请用 instances 查看运行中的新版实例：%w", pid, err))
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err = json.NewEncoder(conn).Encode(req); err != nil {
		return Failure(req, "transport", err)
	}
	var response Result
	decoder := json.NewDecoder(conn)
	decoder.UseNumber()
	if err = decoder.Decode(&response); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return Failure(req, "timeout", errors.New("等待桌面端响应超时，操作可能仍在执行，请先查询状态"))
		}
		return Failure(req, "transport", fmt.Errorf("无法读取回复，请检查桌面端版本：%w", err))
	}
	if response.Command != req.Command || !response.OK && response.Error == nil {
		return Failure(req, "protocol", errors.New("需要支持 JSON 命令的新版本 UnityPerf"))
	}
	return response
}

func Instances() ([]Args, error) {
	path, err := Address(1)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	rows := []Args{}
	for _, entry := range entries {
		raw, ok := strings.CutPrefix(entry.Name(), "ctl-")
		if !ok || !strings.HasSuffix(raw, ".sock") {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSuffix(raw, ".sock"))
		if err != nil || pid <= 0 {
			continue
		}
		r := Call(pid, Request{Command: "status"}, 900*time.Millisecond)
		if r.OK {
			rows = append(rows, Args{"pid": pid, "status": r.Data})
		}
	}
	return rows, nil
}
