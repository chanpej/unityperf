// Package iosdevice measures an iPhone from outside the game: its screen, GPU
// load and memory. Apple only offers these through Instruments' services, which
// the separately installed pymobiledevice3 speaks. Reading the Unity Profiler
// does not need any of this, see package iosusb.
package iosdevice

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"unityperf/internal/iosenergy"
	"unityperf/internal/procutil"
	"unityperf/internal/screenshots"
)

//go:embed worker.py
var worker string

const maxPicture = 64 << 20

type message struct {
	Error string `json:"error"`

	Size int   `json:"size"`
	Time int64 `json:"time"`
	MS   int64 `json:"ms"`

	Values map[string]float64 `json:"values"`

	PID       int    `json:"pid"`
	Name      string `json:"name"`
	Bundle    string `json:"bundle"`
	Footprint uint64 `json:"footprint"`
}

// run passes each message to receive until it returns false, ctx ends or the
// worker fails.
func run(ctx context.Context, receive func(message, []byte) bool, args ...string) error {
	python, err := iosenergy.Python()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := procutil.CommandContext(ctx, python, append([]string{"-u", "-c", strings.TrimPrefix(worker, "\ufeff")}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 iOS 采集组件：%w", err)
	}
	problem := func() error {
		input := bufio.NewReaderSize(pipe, 1<<20)
		for {
			line, err := input.ReadBytes('\n')
			if err != nil {
				return io.EOF
			}
			var next message
			if err := json.Unmarshal(line, &next); err != nil {
				return fmt.Errorf("iOS 采集组件返回了无法识别的内容：%.200s", bytes.TrimSpace(line))
			}
			if next.Error != "" {
				return errors.New(next.Error)
			}
			if next.Size < 0 || next.Size > maxPicture {
				return errors.New("iPhone 返回的截图过大")
			}
			data := make([]byte, next.Size)
			if _, err := io.ReadFull(input, data); err != nil {
				return io.EOF
			}
			if !receive(next, data) {
				return nil
			}
		}
	}()
	stopped := ctx.Err()
	cancel()
	_ = cmd.Wait()
	switch {
	case stopped != nil:
		return stopped
	case problem == io.EOF:
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		return fmt.Errorf("iOS 采集组件意外退出：%s", lines[len(lines)-1])
	}
	return problem
}

// Screen takes pictures one after another, about two per second.
func Screen(ctx context.Context, serial string, consume func(screenshots.Shot) bool) error {
	var broken error
	err := run(ctx, func(next message, data []byte) bool {
		var shot screenshots.Shot
		if shot, broken = screenshots.FromPNG(data); broken != nil {
			return false
		}
		shot.TimeNS, shot.CaptureMs = next.Time, next.MS
		return consume(shot)
	}, serial, "screen")
	if broken != nil {
		return broken
	}
	return err
}

// The names are the ones other phones use, so that the same curves appear.
var gpuMetrics = []struct{ apple, name string }{
	{"Device Utilization %", "GPU % Utilization"},
	{"Renderer Utilization %", "% Renderer active"},
	{"Tiler Utilization %", "% Tiler active"},
	{"In use system memory", "GPU Memory (Bytes)"},
	{"CoreAnimationFramesPerSecond", "Display Frames / Second"},
}

// GPU reports the load of the whole phone, about once per second.
func GPU(ctx context.Context, serial string, consume func(names []string, values []float64) bool) error {
	return run(ctx, func(next message, _ []byte) bool {
		var names []string
		var values []float64
		for _, metric := range gpuMetrics {
			if value, ok := next.Values[metric.apple]; ok {
				names, values = append(names, metric.name), append(values, value)
			}
		}
		return len(names) == 0 || consume(names, values)
	}, serial, "gpu")
}

// Footprint is the memory iOS charges a process for. It decides when the system
// ends an app, and is what Xcode shows.
type Footprint struct {
	PID          int
	Name, Bundle string
	Bytes        uint64
}

// Memory measures the game once. name helps when several apps are in front.
func Memory(ctx context.Context, serial, name string) (Footprint, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var result Footprint
	err := run(ctx, func(next message, _ []byte) bool {
		result = Footprint{next.PID, next.Name, next.Bundle, next.Footprint}
		return false
	}, serial, "memory", name)
	return result, err
}
