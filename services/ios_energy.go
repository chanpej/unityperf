package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unityperf/internal/adbforward"
	"unityperf/internal/androidenergy"
	"unityperf/internal/iosenergy"
)

var energyClock = time.Now()

func energyNowNS() int64 { return energyClock.UnixNano() + time.Since(energyClock).Nanoseconds() }

type energyState struct {
	workers        sync.WaitGroup
	track          iosenergy.Track
	target, status string
	enabled        bool
	cancel         context.CancelFunc
	segment        int
}
type EnergyView struct {
	Source        string            `json:"source"`
	HistoryMaxMS  int64             `json:"historyMaxMs"`
	WindowStartMS int64             `json:"windowStartMs"`
	SampleAxis    bool              `json:"sampleAxis"`
	Enabled       bool              `json:"enabled"`
	Target        string            `json:"target"`
	Status        string            `json:"status"`
	Samples       int               `json:"samples"`
	Bins          []iosenergy.Bin   `json:"bins"`
	Latest        *iosenergy.Sample `json:"latest"`
}

func (p *PerfService) stopEnergyLocked() {
	if p.energy.cancel != nil {
		p.energy.cancel()
		p.energy.cancel = nil
	}
	p.energy.segment++
}
func (p *PerfService) resetEnergyLocked() {
	p.stopEnergyLocked()
	p.energy.track = iosenergy.Track{}
	p.energy.status = ""
}
func (p *PerfService) SetEnergyCapture(enabled bool, target string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	target = strings.TrimSpace(target)
	if target == "" {
		target = "com.tencent.xin"
	}
	if enabled && p.sourceFile != "" {
		return errors.New("请先清空回放或开始新录制")
	}
	android := strings.HasPrefix(target, "android:")
	if enabled && android && !androidenergy.Wireless(strings.TrimPrefix(target, "android:")) {
		return errors.New("安卓功耗仅支持无线 ADB，请选择无线设备")
	}
	if enabled && len(p.energy.track.Samples) > 0 && (p.energy.track.Samples[0].Source == "android-battery") != android {
		return errors.New("切换能耗来源前请保存并清空当前录制")
	}
	if enabled && !android {
		if _, err := iosenergy.Python(); err != nil {
			return err
		}
	}
	p.stopEnergyLocked()
	p.energy.enabled = enabled
	p.energy.target = target
	p.energy.status = ""
	p.startEnergyLocked()
	return nil
}
func (p *PerfService) startEnergyLocked() {
	e := &p.energy
	if !e.enabled || !p.recording || p.sourceFile != "" || e.cancel != nil {
		return
	}
	python, err := "", error(nil)
	android := strings.HasPrefix(e.target, "android:")
	if !android {
		python, err = iosenergy.Python()
	}
	if err != nil {
		e.status = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.status = "正在连接 iPhone"
	if android {
		e.status = "正在检查无线 ADB 和电池供电状态"
	}
	target := e.target
	e.workers.Add(1)
	go func() {
		defer e.workers.Done()
		for ctx.Err() == nil {
			receive := func(s iosenergy.Sample, status string) {
				p.mu.Lock()
				defer p.mu.Unlock()
				if ctx.Err() != nil {
					return
				}
				if status != "" {
					e.status = status
					e.segment++
					return
				}
				if (s.PID <= 0 && s.Source != "android-battery") || s.Values[0] == nil {
					return
				}
				if len(e.track.Samples) >= iosenergy.MaxSamples {
					p.stopEnergyLocked()
					e.enabled = false
					e.status = "采样记录已达上限"
					return
				}
				if n := len(e.track.Samples); n > 0 && (e.track.Samples[n-1].PID != s.PID || e.track.Samples[n-1].Device != s.Device) {
					e.segment++
				}
				if s.Source != "android-battery" {
					s.TimeNS = energyNowNS()
				}
				if n := len(e.track.Samples); n > 0 && s.TimeNS <= e.track.Samples[n-1].TimeNS {
					return
				}
				s.Segment = e.segment
				e.track.Samples = append(e.track.Samples, s)
				e.status = fmt.Sprintf("%s · PID %d", s.Name, s.PID)
				if android {
					e.status = "无线 ADB · 电池放电中"
				}
			}
			var err error
			if android {
				err = androidenergy.Stream(ctx, strings.TrimPrefix(target, "android:"), receive)
			} else {
				err = iosenergy.Stream(ctx, python, target, receive)
			}
			p.mu.Lock()
			if ctx.Err() == nil {
				if err != nil {
					e.status = err.Error()
				}
				e.segment++
			}
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
}
func (p *PerfService) EnergyWindow(offset, count int) EnergyView {
	return p.EnergyHistoryWindow(offset, count, -1)
}

// A negative history position follows the newest sample. Other positions are milliseconds from the first sample.
func (p *PerfService) EnergyHistoryWindow(offset, count int, positionMS int64) EnergyView {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := &p.energy
	view := EnergyView{Enabled: e.enabled, Target: e.target, Status: e.status, Samples: len(e.track.Samples)}
	if strings.HasPrefix(e.target, "android:") {
		view.Source = "android-battery"
	}
	if view.Samples == 0 {
		return view
	}
	latest := e.track.Samples[view.Samples-1]
	view.Latest = &latest
	view.Source = latest.Source
	frames := p.session.RangeFrames(max(0, offset), max(0, min(count, 108000)))
	view.Bins = make([]iosenergy.Bin, len(frames))
	aligned := false
	for i, f := range frames {
		_, ok := e.track.Offsets[f.ClockEpoch]
		aligned = aligned || (ok && f.PlayerEndNS > f.PlayerStartNS)
		view.Bins[i] = e.track.Window(f.ClockEpoch, f.PlayerStartNS, f.PlayerEndNS)
	}
	if !aligned {
		// A standalone energy recording has no Unity frame clock. Show the last
		// 30 seconds on the host acquisition clock, including real gaps and zeros.
		view.SampleAxis = true
		track := iosenergy.Track{Samples: e.track.Samples, Offsets: map[int]int64{0: 0}}
		const step = int64(100 * time.Millisecond)
		const bins = 300
		end := latest.TimeNS + 1
		first := e.track.Samples[0].TimeNS
		const ms = int64(time.Millisecond)
		view.HistoryMaxMS = max(0, (end-first-step*bins+ms-1)/ms)
		view.WindowStartMS = view.HistoryMaxMS
		if positionMS >= 0 {
			view.WindowStartMS = min(positionMS, view.HistoryMaxMS)
			end = min(end, first+view.WindowStartMS*ms+step*bins)
		}
		view.Bins = make([]iosenergy.Bin, bins)
		for i := range view.Bins {
			start := end - int64(bins-i)*step
			view.Bins[i] = track.Window(0, start, start+step)
		}
	}
	return view
}

func (p *PerfService) IPhoneProcesses() ([]iosenergy.Process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return iosenergy.ListProcesses(ctx)
}

func (p *PerfService) AndroidEnergyDevices() ([]adbforward.Device, error) {
	p.mu.Lock()
	run := p.adbRun
	p.mu.Unlock()
	devices, err := adbforward.ListDevices(run)
	if err != nil {
		return nil, err
	}
	wireless := devices[:0]
	for _, device := range devices {
		if androidenergy.Wireless(device.Serial) {
			wireless = append(wireless, device)
		}
	}
	return wireless, nil
}

// Wait for the remote Perfetto stop/cleanup before the desktop process exits.
func (p *PerfService) waitEnergyShutdown() {
	done := make(chan struct{})
	go func() { p.energy.workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
	}
}
