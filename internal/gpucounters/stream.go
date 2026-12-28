package gpucounters

import (
	"bufio"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/procutil"
)

//go:embed run.sh
var script string

// Opener starts a long adb command and returns its output.
type Opener func(ctx context.Context, args ...string) (io.ReadCloser, error)

type process struct {
	io.Reader
	stop func() error
}

func (p process) Close() error { return p.stop() }

// OpenADB runs adb from PATH.
func OpenADB(ctx context.Context, args ...string) (io.ReadCloser, error) {
	cmd := procutil.CommandContext(ctx, "adb", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return process{out, func() error {
		_ = cmd.Process.Kill()
		return cmd.Wait()
	}}, nil
}

type Options struct {
	Serial string
	// Tool returns the program that reads the counters of a GPU.
	Tool   func(Vendor) ([]byte, error)
	Preset string
	// Detected receives the GPU model before sampling starts.
	Detected func(model string)
	Run      adbforward.Runner
	Open     Opener
	// Patience is how long to wait for the first row before assuming the tool
	// only writes its CSV when it exits.
	Patience time.Duration
}

const (
	defaultPatience = 15 * time.Second
	drainTime       = 5 * time.Second
	silence         = 15 * time.Second
)

// Stream samples until ctx ends or something fails. Rows that arrive while the
// phone is shutting the tool down are still delivered before it returns.
func Stream(ctx context.Context, o Options, emit func(Row)) error {
	if o.Patience == 0 {
		o.Patience = defaultPatience
	}
	rows := 0
	count := func(row Row) { rows++; emit(row) }
	stalled, err := session(ctx, o, "stream", count)
	if stalled && ctx.Err() == nil {
		// Rows only appear at exit on this version: use short runs instead.
		stalled, err = session(ctx, o, "chunks", count)
		if stalled && ctx.Err() == nil {
			return errors.New(failure("", ""))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func session(ctx context.Context, o Options, mode string, emit func(Row)) (stalled bool, err error) {
	dir := "/data/local/tmp/unityperf-gpu-" + strings.ToLower(rand.Text())
	adb := func(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return o.Run(ctx, append([]string{"-s", o.Serial}, args...)...)
	}
	background := context.WithoutCancel(ctx)
	about, err := adb(ctx, 10*time.Second, "shell", vendorProbe)
	if err != nil {
		return false, err
	}
	vendor, model, busy, err := parseVendor(about)
	if busy {
		return false, errors.New("手机上已有 GPU 计数器在采集（例如 Snapdragon Profiler），请先关闭它")
	}
	if err != nil {
		return false, err
	}
	tool, err := o.Tool(vendor)
	if err != nil {
		return false, err
	}
	if o.Detected != nil {
		o.Detected(model)
	}
	program := vendor.program()
	local, err := os.MkdirTemp("", "unityperf-gpu-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(local)
	files := map[string][]byte{program: tool, "run.sh": []byte(strings.ReplaceAll(script, "\r\n", "\n"))}
	defer adb(background, 5*time.Second, "shell", "rm -rf "+dir)
	if _, err = adb(ctx, 8*time.Second, "shell", "mkdir -m 700 "+dir); err != nil {
		return false, err
	}
	for name, data := range files {
		path := filepath.Join(local, name)
		if err = os.WriteFile(path, data, 0o600); err != nil {
			return false, err
		}
		if _, err = adb(ctx, 60*time.Second, "push", path, dir+"/"+name); err != nil {
			return false, err
		}
	}
	out, err := adb(ctx, 25*time.Second, "shell", "cd "+dir+" && chmod 700 "+program+" && ./"+program+" r l -v 2>&1")
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil && out == "" {
		return false, err
	}
	list, err := parseCatalog(vendor, out)
	if err != nil {
		return false, err
	}
	ids, _, err := choose(list, vendor, o.Preset)
	if err != nil {
		return false, err
	}

	streamCtx, kill := context.WithCancel(background)
	defer kill()
	pipe, err := o.Open(streamCtx, "-s", o.Serial, "exec-out", "sh "+dir+"/run.sh "+ids+" "+strconv.FormatInt(Period.Milliseconds(), 10)+" "+mode+" "+program)
	if err != nil {
		return false, err
	}
	defer pipe.Close()

	lines := make(chan string, 256)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		scan := bufio.NewScanner(pipe)
		for scan.Scan() {
			select {
			case lines <- scan.Text():
			case <-streamCtx.Done():
				return
			}
		}
		readErr <- scan.Err()
	}()

	got := false
	r := &reader{emit: func(row Row) { got = true; emit(row) }}
	// The script answers a stop file by ending sdpcli and sending what is left.
	stop := func() <-chan time.Time {
		go adb(background, 5*time.Second, "shell", "touch "+dir+"/stop")
		return time.After(drainTime)
	}
	done := ctx.Done()
	patience := time.After(o.Patience)
	quiet := time.NewTimer(silence)
	defer quiet.Stop()
	var deadline <-chan time.Time
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				if stalled || ctx.Err() != nil {
					return stalled, ctx.Err()
				}
				select {
				case err = <-readErr:
				default:
				}
				if err != nil {
					return false, err
				}
				if text := strings.TrimSpace(r.log.String()); text != "" {
					return false, errors.New(failure(vendor, text))
				}
				return false, errors.New("采样连接已关闭")
			}
			quiet.Reset(silence)
			if err = r.line(line, time.Now()); err != nil {
				return false, err
			}
		case <-done:
			done, deadline = nil, stop()
		case <-patience:
			if !got && deadline == nil {
				stalled = true
				done, deadline = nil, stop()
			}
		case <-quiet.C:
			// Even without samples the script reports several times a second.
			if deadline != nil {
				continue
			}
			return false, errors.New("手机没有响应，请检查 USB 或无线 ADB 连接")
		case <-deadline:
			return stalled, ctx.Err()
		}
	}
}
