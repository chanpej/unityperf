package services

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"unityperf/internal/ioslogs"
)

const iosLogLimit = 5000

type IOSLogBatch struct {
	State   string          `json:"state"`
	Error   string          `json:"error"`
	Rows    []ioslogs.Entry `json:"rows"`
	Dropped uint64          `json:"dropped"`
}

type iosLogSession struct {
	mu             sync.Mutex
	generation     uint64
	cancel         context.CancelFunc
	done           chan struct{}
	state, problem string
	cursor         uint64
	cleared        uint64
	ring           []ioslogs.Entry
}

func (s *iosLogSession) append(row ioslogs.Entry) {
	row.ID = s.cursor + 1
	s.ring[s.cursor%iosLogLimit] = row
	s.cursor++
}

// A stale unmount or late reply must never stop the new tab's log stream.
func (p *PerfService) StartIOSLogs() uint64 {
	s := &p.iosLogs
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.generation++
	id := s.generation
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	s.ring = make([]ioslogs.Entry, iosLogLimit)
	s.cleared = 0
	s.state, s.problem, s.cursor = "connecting", "", 0
	go func() {
		defer close(done)
		defer cancel()
		update := func(fn func()) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if id == s.generation && s.cancel != nil {
				fn()
			}
		}
		err := ioslogs.Stream(ctx, func() { update(func() { s.state = "live" }) }, func(row ioslogs.Entry) {
			update(func() { s.append(row) })
		})
		if err != nil {
			update(func() { s.state = "error"; s.problem = err.Error() })
		}
	}()
	return id
}

func (p *PerfService) IOSLogsAfter(id, after uint64) IOSLogBatch {
	s := &p.iosLogs
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.generation || s.ring == nil {
		return IOSLogBatch{State: "stopped"}
	}
	batch := IOSLogBatch{State: s.state, Error: s.problem}
	after = max(after, s.cleared)
	// Bound work per poll on noisy phones and make any skipped lines visible.
	if s.cursor > after && s.cursor-after > iosLogLimit {
		batch.Dropped = s.cursor - after - iosLogLimit
		after = s.cursor - iosLogLimit
	}
	for after < s.cursor && len(batch.Rows) < 1000 {
		batch.Rows = append(batch.Rows, s.ring[after%iosLogLimit])
		after++
	}
	// Drain any remaining batches before signalling a disconnect to the UI.
	if after < s.cursor && s.state == "error" {
		batch.State, batch.Error = "live", ""
	}
	return batch
}

func (p *PerfService) ClearIOSLogs(id uint64) uint64 {
	s := &p.iosLogs
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != id {
		return 0
	}
	clear(s.ring)
	s.cleared = s.cursor
	return s.cursor
}

func (s *iosLogSession) stop(id uint64) {
	s.mu.Lock()
	if (id != 0 && s.generation != id) || s.cancel == nil {
		s.mu.Unlock()
		return
	}
	s.cancel()
	done := s.done
	s.cancel = nil
	s.ring = nil
	s.mu.Unlock()
	if id == 0 && done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

func (p *PerfService) StopIOSLogs(id uint64) {
	if id != 0 {
		p.iosLogs.stop(id)
	}
}

func (p *PerfService) IOSReports() (ioslogs.ReportList, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 32*time.Second)
	defer cancel()
	return ioslogs.List(ctx)
}

type IOSReportPreview struct {
	Text      string `json:"text"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

func (p *PerfService) PreviewIOSReport(device, name string) (IOSReportPreview, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var buf bytes.Buffer
	size, err := ioslogs.Read(ctx, device, name, true, &buf)
	if err != nil {
		return IOSReportPreview{}, err
	}
	return IOSReportPreview{Text: strings.ToValidUTF8(buf.String(), "�"), Size: size, Truncated: size > ioslogs.PreviewBytes}, nil
}

// File bytes are staged only on an explicit copy. Share the log clipboard's
// 24-hour cleanup policy and never remove or alter reports on the phone.
func (p *PerfService) CopyIOSReport(device, name string) (LogCopyResult, error) {
	if !p.logTransferMu.TryLock() {
		return LogCopyResult{}, errors.New("日志文件正在复制，请稍候")
	}
	defer p.logTransferMu.Unlock()
	base, err := os.UserCacheDir()
	if err != nil {
		return LogCopyResult{}, err
	}
	root := filepath.Join(base, "unityperf", "log-copies")
	if err = os.MkdirAll(root, 0700); err != nil {
		return LogCopyResult{}, err
	}
	expireLogCopies(root, time.Now())
	dir, err := os.MkdirTemp(root, "transfer-")
	if err != nil {
		return LogCopyResult{}, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	local := filepath.Join(dir, localLogName(name, map[string]bool{}))
	file, err := os.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return LogCopyResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err = ioslogs.Read(ctx, device, name, false, file)
	err = errors.Join(err, file.Close())
	if err == nil {
		err = copyFilesToClipboard([]string{local})
	}
	if err != nil {
		return LogCopyResult{}, err
	}
	return LogCopyResult{Count: 1, FirstPath: local}, nil
}
