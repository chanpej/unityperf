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

// replayFrames decodes a raw stream while moving finished frames to disk.
// Decoding is sequential; the slower compression runs on several cores.
func (p *PerfService) replayFrames(raw [][]byte, progress unityprofiler.ReplayProgress) ([]profileframe.Frame, error) {
	type job struct {
		index int
		frame profileframe.Frame
	}
	var frames []profileframe.Frame
	var mu sync.Mutex
	var failure error
	stored := make(map[int]profileframe.Frame)
	spool := p.newFrameSpool()
	jobs := make(chan job)
	var workers sync.WaitGroup
	for range max(2, runtime.NumCPU()/2) {
		workers.Go(func() {
			for next := range jobs {
				result := next.frame
				if detail, err := spool.Store(next.frame); err == nil {
					result = next.frame.Archived(detail)
				} else {
					mu.Lock()
					failure = err
					mu.Unlock()
				}
				mu.Lock()
				stored[next.index] = result
				mu.Unlock()
			}
		})
	}
	err := unityprofiler.VisitFrames(raw, progress, func(frame profileframe.Frame) {
		frames = append(frames, frame)
		if index := len(frames) - 1 - collector.LoadedFrames; index >= 0 {
			jobs <- job{index, frames[index]}
			frames[index] = profileframe.Frame{}
		}
	})
	close(jobs)
	workers.Wait()
	if err != nil {
		return nil, err
	}
	if failure != nil {
		p.spoolFailed(failure)
	}
	for index, frame := range stored {
		frames[index] = frame
	}
	return frames, nil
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
