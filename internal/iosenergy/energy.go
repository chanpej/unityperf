package iosenergy

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unityperf/internal/procutil"
)

//go:embed worker.py
var worker string

const MaxSamples = 250000

type Sample struct {
	Source  string      `json:"source,omitempty"`
	TimeNS  int64       `json:"timeNS"`
	Segment int         `json:"segment"`
	PID     int         `json:"pid"`
	Name    string      `json:"name"`
	Device  string      `json:"device"`
	Seconds float64     `json:"seconds"`
	Values  [5]*float64 `json:"values"`
}
type Track struct {
	Samples []Sample
	Offsets map[int]int64
}
type Bin struct {
	Values     [5]*float64 `json:"values"`
	CoveredMs  float64     `json:"coveredMs"`
	DurationMs float64     `json:"durationMs"`
	PID        int         `json:"pid"`
	Name       string      `json:"name"`
	Seconds    float64     `json:"seconds"`
	Segment    int         `json:"segment"`
}

// Only consecutive observations in the same sampling run establish coverage.
func (t *Track) Window(epoch int, start, end int64) Bin {
	var b Bin
	if end <= start {
		return b
	}
	b.DurationMs = float64(end-start) / 1e6
	offset, ok := t.Offsets[epoch]
	if !ok {
		return b
	}
	start += offset
	end += offset
	i := sort.Search(len(t.Samples), func(i int) bool { return t.Samples[i].TimeNS >= start })
	if i > 0 {
		i--
	}
	for ; i < len(t.Samples); i++ {
		s := t.Samples[i]
		if s.TimeNS >= end {
			break
		}
		until := s.TimeNS
		if i+1 < len(t.Samples) {
			next := t.Samples[i+1]
			if next.Segment == s.Segment && next.TimeNS-s.TimeNS <= 300000000 {
				until = next.TimeNS
			}
		}
		if until <= start && s.TimeNS < start {
			continue
		}
		b.CoveredMs += float64(max(int64(0), min(until, end)-max(s.TimeNS, start))) / 1e6
		b.Name, b.PID, b.Seconds, b.Segment = s.Name, s.PID, s.Seconds, s.Segment
		for k, v := range s.Values {
			if v != nil && (b.Values[k] == nil || *v > *b.Values[k]) {
				b.Values[k] = v
			}
		}
	}
	return b
}

func Python() (string, error) {
	if p := os.Getenv("UNITYPERF_IOS_PYTHON"); p != "" {
		return p, nil
	}
	local := filepath.Join(os.Getenv("LOCALAPPDATA"), "unityperf", "ios-energy", "Scripts", "python.exe")
	if _, err := os.Stat(local); err == nil {
		return local, nil
	}
	if cli, err := exec.LookPath("pymobiledevice3"); err == nil {
		p := filepath.Join(filepath.Dir(cli), "python.exe")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("请安装 pymobiledevice3==11.74.0，并用 UNITYPERF_IOS_PYTHON 指定该环境的 python.exe")
}
func Stream(ctx context.Context, python, target string, receive func(Sample, string)) error {
	cmd := procutil.CommandContext(ctx, python, "-u", "-c", strings.TrimPrefix(worker, "\ufeff"), target)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	scan := bufio.NewScanner(pipe)
	var status string
	for scan.Scan() {
		var msg struct {
			Sample
			Status string `json:"status"`
		}
		if err = json.Unmarshal(scan.Bytes(), &msg); err != nil {
			break
		}
		status = msg.Status
		receive(msg.Sample, status)
	}
	if err == nil {
		err = scan.Err()
	}
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if err != nil {
		return err
	}
	if status != "" {
		return errors.New(status)
	}
	if wait != nil {
		return fmt.Errorf("%v %s", wait, strings.TrimSpace(stderr.String()))
	}
	return errors.New("采样连接已关闭")
}

type Process struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	Bundle string `json:"bundle"`
}

func ListProcesses(ctx context.Context) ([]Process, error) {
	python, err := Python()
	if err != nil {
		return nil, err
	}
	cmd := procutil.CommandContext(ctx, python, "-u", "-c", strings.TrimPrefix(worker, "\ufeff"), "", "--list")
	out, runErr := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var reply struct {
		Processes []Process `json:"processes"`
		Status    string    `json:"status"`
	}
	err = json.Unmarshal(out, &reply)
	if reply.Status != "" {
		return nil, errors.New(reply.Status)
	}
	if runErr != nil {
		return nil, runErr
	}
	if err != nil {
		return nil, err
	}
	return reply.Processes, nil
}
