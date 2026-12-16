// Package capturectl controls the profiler session owned by a running desktop process.
package capturectl

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"unityperf/services"
)

type Session interface {
	Status() services.Status
	SetRecording(bool)
	Clear()
	ExportCapture(string) error
}

type Reply struct {
	Status services.Status `json:"status"`
	Path   string          `json:"path,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func Address(pid int) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "unityperf", "ctl-"+strconv.Itoa(pid)+".sock"), nil
}

func run(s Session, command, outDir string) (string, error) {
	switch command {
	case "status":
	case "arm", "scene":
		if !s.Status().Connected {
			return "", errors.New("Player is offline")
		}
		s.SetRecording(true)
		if command == "scene" {
			s.Clear()
		}
	case "finish":
		s.SetRecording(false)
		if err := os.MkdirAll(outDir, 0700); err != nil {
			return "", err
		}
		path := filepath.Join(outDir, "castle-10050-"+time.Now().Format("20060102-150405.000000000")+".upac")
		if err := s.ExportCapture(path); err != nil {
			return "", err
		}
		return path, nil
	default:
		return "", fmt.Errorf("unknown command %q", command)
	}
	return "", nil
}

func Listen(s Session, outDir string) (net.Listener, error) {
	return listen(s, outDir, nil)
}

// ListenDesktop accepts the original string protocol and the versioned
// JSON command envelope on the same per-user, local-only socket.
func ListenDesktop(s *services.PerfService, outDir string, notify func(Args)) (net.Listener, error) {
	return listen(s, outDir, NewEngine(s, notify))
}

func listen(s Session, outDir string, engine *Engine) (net.Listener, error) {
	path, err := Address(os.Getpid())
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if _, err = os.Lstat(path); err == nil { // PID reuse after an unclean exit.
		if c, dialErr := net.DialTimeout("unix", path, time.Second); dialErr == nil {
			c.Close()
			return nil, errors.New("capture control already running")
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	go serve(l, s, outDir, engine)
	return l, nil
}

func serve(l net.Listener, s Session, outDir string, engine *Engine) {
	if engine != nil {
		defer engine.Close()
	}
	var legacy sync.Mutex
	slots := make(chan struct{}, 16)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		slots <- struct{}{}
		go func(c net.Conn) {
			defer func() { <-slots }()
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			var raw json.RawMessage
			err := json.NewDecoder(io.LimitReader(c, MaxRequest)).Decode(&raw)
			if err == nil && len(raw) > 0 && raw[0] == '{' {
				request, problem := Decode(raw)
				if problem != nil {
					writeResult(c, *problem)
					return
				}
				if engine == nil {
					writeResult(c, Failure(request, "unsupported", errors.New("此实例未启用命令接口")))
					return
				}
				writeResult(c, engine.Execute(request))
				return
			}
			var cmd string
			if err == nil {
				err = json.Unmarshal(raw, &cmd)
			}
			var path string
			if err == nil {
				legacy.Lock()
				defer legacy.Unlock()
				if engine != nil {
					engine.mu.Lock()
					defer engine.mu.Unlock()
				}
				path, err = run(s, cmd, outDir)
			}
			r := Reply{Status: s.Status(), Path: path}
			if err != nil {
				r.Error = err.Error()
			}
			json.NewEncoder(c).Encode(r)
		}(c)
	}
}
