package services

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/gpucounters"
	"unityperf/internal/gpuprobe"
	"unityperf/internal/sdpcli"
)

type gpuCounterState struct {
	track          gpucounters.Track
	serial, preset string
	status         string
	failed         bool
	enabled        bool
	iphone         bool // serial is an iPhone, not an ADB device.
	cancel         context.CancelFunc
	// generation changes whenever the track is replaced, so rows still in
	// flight for the previous one are dropped.
	generation uint64
	segment    int
	done       chan struct{}      // Closed when the last worker has left the phone.
	open       gpucounters.Opener // Replaced in tests.
}

type GPUCounterSeries struct {
	Metric string     `json:"metric"`
	Values []*float64 `json:"values"`
}

type GPUCounterView struct {
	Enabled bool   `json:"enabled"`
	Serial  string `json:"serial"`
	Preset  string `json:"preset"`
	GPU     string `json:"gpu"`
	Status  string `json:"status"`
	Failed  bool   `json:"failed"`
	Samples int    `json:"samples"`
	// Metrics lists everything recorded; Latest follows the same order.
	Metrics []string           `json:"metrics"`
	Latest  []*float64         `json:"latest"`
	Series  []GPUCounterSeries `json:"series"`
	// SampleAxis marks a 30 second window without Unity frames.
	SampleAxis    bool  `json:"sampleAxis"`
	HistoryMaxMS  int64 `json:"historyMaxMs"`
	WindowStartMS int64 `json:"windowStartMs"`
}

func gpuCounterProgram(vendor gpucounters.Vendor) ([]byte, error) {
	if vendor == gpucounters.Adreno {
		return sdpcli.Program()
	}
	return gpuprobe.Program()
}

func (p *PerfService) stopGPUCountersLocked() {
	if p.gpu.cancel != nil {
		p.gpu.cancel()
		p.gpu.cancel = nil
	}
}

func (p *PerfService) resetGPUCountersLocked() {
	p.stopGPUCountersLocked()
	p.gpu.generation++
	p.gpu.track = gpucounters.Track{}
	p.gpu.status, p.gpu.failed = "", false
}

func (p *PerfService) disableGPUCountersLocked(status string) {
	p.stopGPUCountersLocked()
	p.gpu.enabled = false
	p.gpu.status, p.gpu.failed = status, false
}

func (p *PerfService) pauseGPUCountersLocked() {
	p.stopGPUCountersLocked()
	if p.gpu.enabled {
		p.gpu.status, p.gpu.failed = "已暂停", false
	}
}

func (p *PerfService) GPUCounterPresets() []gpucounters.Preset {
	if _, ok := p.onIPhone(); ok {
		return gpucounters.Presets[:1] // iOS always reports the same few.
	}
	return gpucounters.Presets
}

// GPUCounterDevices lists ADB phones, the one running the game first. While an
// iPhone is profiled it is the only choice.
func (p *PerfService) GPUCounterDevices() ([]adbforward.Device, error) {
	if serial, ok := p.onIPhone(); ok {
		handshake, _ := p.client.Handshake()
		return []adbforward.Device{{Serial: serial, Model: cmp.Or(handshake.DeviceModel, "iPhone")}}, nil
	}
	p.mu.Lock()
	run, player := p.adbRun, p.usbSerial
	p.mu.Unlock()
	devices, err := adbforward.ListDevices(run)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(devices, func(a, b adbforward.Device) int {
		switch {
		case a.Serial == player && b.Serial != player:
			return -1
		case b.Serial == player && a.Serial != player:
			return 1
		}
		return 0
	})
	return devices, nil
}

// SetGPUCounterCapture turns the counter track on or off. An empty serial means
// the phone running the game, or the only one connected.
func (p *PerfService) SetGPUCounterCapture(enabled bool, serial, preset string) error {
	if !enabled {
		p.mu.Lock()
		p.disableGPUCountersLocked("")
		p.mu.Unlock()
		return nil
	}
	serial = strings.TrimSpace(serial)
	if preset == "" {
		preset = "core"
	}
	if !slices.ContainsFunc(gpucounters.Presets, func(v gpucounters.Preset) bool { return v.ID == preset }) {
		return errors.New("未知的指标组")
	}
	devices, err := p.GPUCounterDevices()
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	iphone := p.transport == iphoneTransport
	if iphone {
		serial = p.iphoneSerial
	}
	if serial == "" {
		if len(devices) == 0 {
			return errors.New("没有找到 ADB 手机，请连接手机并允许 USB 调试")
		}
		if len(devices) > 1 && devices[0].Serial != p.usbSerial {
			return errors.New("连接了多台手机，请选择其中一台")
		}
		serial = devices[0].Serial
	}
	if p.sourceFile != "" {
		return errors.New("请先清空回放或开始新录制")
	}
	if len(p.gpu.track.Samples) > 0 && p.gpu.track.Device != serial {
		return errors.New("更换手机前请保存并清空当前录制")
	}
	p.stopGPUCountersLocked()
	p.gpu.enabled, p.gpu.serial, p.gpu.preset, p.gpu.iphone = true, serial, preset, iphone
	p.gpu.status, p.gpu.failed = "", false
	if !p.recording {
		p.gpu.status = "已暂停"
	}
	p.startGPUCountersLocked()
	return nil
}

func (p *PerfService) startGPUCountersLocked() {
	g := &p.gpu
	if !g.enabled || !p.recording || p.sourceFile != "" || g.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	previous, done := g.done, make(chan struct{})
	g.cancel, g.done = cancel, done
	g.status, g.failed = "正在连接手机", false
	generation, serial, preset, run, open, iphone := g.generation, g.serial, g.preset, p.adbRun, g.open, g.iphone
	if iphone && p.capturePhone != nil {
		g.track.GPU = p.capturePhone.GPU
	}
	if open == nil {
		open = gpucounters.OpenADB
	}
	go func() {
		defer close(done)
		defer cancel()
		if previous != nil {
			<-previous // The phone runs one tool at a time.
		}
		recorded := false
		detected := func(model string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if g.generation == generation {
				g.track.GPU = model
			}
		}
		emit := func(row gpucounters.Row) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if g.generation != generation {
				return
			}
			if row.First {
				g.segment++
			}
			// Same clock as the frame offsets, which never jumps.
			at := energyClock.UnixNano() + row.Time.Sub(energyClock).Nanoseconds()
			g.track.Device = serial
			if g.track.Append(at, g.segment, row.Names, row.Values) {
				recorded = true
			}
			if ctx.Err() != nil {
				return
			}
			g.status, g.failed = "采集中", false
			if len(g.track.Samples) >= gpucounters.MaxSamples {
				p.disableGPUCountersLocked("采样记录已达上限")
			}
		}
		for ctx.Err() == nil {
			var err error
			if iphone {
				err = p.iphoneGPUStream(ctx, serial, emit)
			} else {
				err = gpucounters.Stream(ctx, gpucounters.Options{Serial: serial, Preset: preset, Tool: gpuCounterProgram, Detected: detected, Run: run, Open: open}, emit)
			}
			p.mu.Lock()
			if ctx.Err() == nil && err != nil {
				if !recorded {
					// Nothing ever worked: do not keep pushing files to the phone.
					p.disableGPUCountersLocked(err.Error())
				} else {
					g.status = "采集中断，正在重试：" + err.Error()
				}
				g.failed = true
			}
			p.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
			}
		}
	}()
}

// GPUCounterWindow returns the requested metrics for a range of frames. Without
// aligned frames it returns 30 seconds; positionMS picks where, -1 the newest.
func (p *PerfService) GPUCounterWindow(offset, count int, positionMS int64, metrics []string) GPUCounterView {
	p.mu.Lock()
	defer p.mu.Unlock()
	g := &p.gpu
	view := GPUCounterView{Enabled: g.enabled, Serial: g.serial, Preset: g.preset, GPU: g.track.GPU, Status: g.status, Failed: g.failed,
		Samples: len(g.track.Samples), Metrics: slices.Clone(g.track.Metrics)}
	if view.Samples == 0 {
		return view
	}
	if view.GPU == "" && p.capturePhone != nil {
		view.GPU = p.capturePhone.GPU
	}
	last := g.track.Samples[view.Samples-1]
	view.Latest = make([]*float64, len(view.Metrics))
	copy(view.Latest, last.Values)

	type span struct{ start, end int64 }
	frames := p.session.RangeFrames(max(0, offset), max(0, min(count, 108000)))
	spans := make([]span, len(frames))
	aligned := false
	for i, f := range frames {
		if shift, ok := g.track.Offsets[f.ClockEpoch]; ok && f.PlayerEndNS > f.PlayerStartNS {
			spans[i] = span{f.PlayerStartNS + shift, f.PlayerEndNS + shift}
			aligned = true
		}
	}
	if !aligned {
		const bins = 300
		const step = int64(100 * time.Millisecond)
		const ms = int64(time.Millisecond)
		view.SampleAxis = true
		first, end := g.track.Samples[0].TimeNS-int64(gpucounters.Period), last.TimeNS
		view.HistoryMaxMS = max(0, (end-first-step*bins+ms-1)/ms)
		view.WindowStartMS = view.HistoryMaxMS
		if positionMS >= 0 {
			view.WindowStartMS = min(positionMS, view.HistoryMaxMS)
			end = min(end, first+view.WindowStartMS*ms+step*bins)
		}
		spans = make([]span, bins)
		for i := range spans {
			start := end - int64(bins-i)*step
			spans[i] = span{start, start + step}
		}
	}
	for _, name := range metrics {
		at := slices.Index(g.track.Metrics, name)
		if at < 0 {
			continue
		}
		series := GPUCounterSeries{Metric: name, Values: make([]*float64, len(spans))}
		for i, s := range spans {
			series.Values[i] = g.track.Mean(at, s.start, s.end)
		}
		view.Series = append(view.Series, series)
	}
	return view
}

// waitGPUCounters lets the phone stop sampling and clean up before exit.
func (p *PerfService) waitGPUCounters() {
	p.mu.Lock()
	p.disableGPUCountersLocked("")
	done := p.gpu.done
	p.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(8 * time.Second):
	}
}
