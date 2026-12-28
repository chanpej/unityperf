package services

import (
	"fmt"
	"runtime"
	"sync"

	"unityperf/internal/collector"
	"unityperf/internal/profileframe"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

// newFrameSpool gives a new recording its own temporary files. Files of the
// previous one go away with its frames.
func (p *PerfService) newFrameSpool() *upac.FrameSpool { return upac.NewFrameSpool(p.spoolDir) }

func (p *PerfService) spoolFailed(err error) {
	p.logf("无法把录制写入临时文件，之后的帧保留在内存中：%v", err)
}

// frameReplay decodes a raw stream while moving finished frames to disk.
// Decoding is sequential; the slower compression runs on several cores.
type frameReplay struct {
	*unityprofiler.StreamReplay
	p       *PerfService
	jobs    chan int
	workers sync.WaitGroup
	closed  bool

	mu      sync.Mutex
	frames  []profileframe.Frame
	failure error
}

func (p *PerfService) newFrameReplay() *frameReplay {
	r := &frameReplay{p: p, jobs: make(chan int)}
	spool := p.newFrameSpool()
	for range max(2, runtime.NumCPU()/2) {
		r.workers.Go(func() {
			for index := range r.jobs {
				r.mu.Lock()
				frame := r.frames[index]
				r.mu.Unlock()
				detail, err := spool.Store(frame)
				r.mu.Lock()
				if err == nil {
					r.frames[index] = frame.Archived(detail)
				} else {
					r.failure = err
				}
				r.mu.Unlock()
			}
		})
	}
	r.StreamReplay = unityprofiler.NewStreamReplay(func(frame profileframe.Frame) {
		r.mu.Lock()
		r.frames = append(r.frames, frame)
		index := len(r.frames) - 1 - collector.LoadedFrames
		r.mu.Unlock()
		if index >= 0 {
			r.jobs <- index
		}
	})
	return r
}

// close stops the workers. It must be called even when the result is unused.
func (r *frameReplay) close() {
	if !r.closed {
		r.closed = true
		close(r.jobs)
		r.workers.Wait()
	}
}

func (r *frameReplay) finish() ([]profileframe.Frame, error) {
	r.close()
	if err := r.Finish(); err != nil {
		return nil, err
	}
	if r.failure != nil {
		r.p.spoolFailed(r.failure)
	}
	return r.frames, nil
}

func (p *PerfService) replayFrames(raw [][]byte, progress unityprofiler.ReplayProgress) ([]profileframe.Frame, error) {
	replay := p.newFrameReplay()
	defer replay.close()
	for i, chunk := range raw {
		if !replay.Feed(chunk) {
			break
		}
		if progress != nil {
			progress(i+1, len(raw))
		}
	}
	return replay.finish()
}

// loadFrames reads archived frames in order, several at a time.
func (p *PerfService) loadFrames(frames []profileframe.Frame, visit func(profileframe.Frame)) error {
	type result struct {
		frame profileframe.Frame
		err   error
	}
	pending := make(chan chan result, max(2, runtime.NumCPU()/2))
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		defer close(pending)
		for _, frame := range frames {
			done := make(chan result, 1)
			select {
			case pending <- done:
			case <-stop:
				return
			}
			go func() {
				loaded, err := frame.Load()
				if err != nil {
					err = fmt.Errorf("无法从存档读取第 %d 帧：%w", frame.Summary.FrameIndex, err)
				}
				done <- result{loaded, err}
			}()
		}
	}()
	for done := range pending {
		next := <-done
		if next.err != nil {
			p.logf("%v", next.err)
			return next.err
		}
		visit(next.frame)
	}
	return nil
}
