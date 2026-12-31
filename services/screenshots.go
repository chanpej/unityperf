package services

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/screenshots"
)

type screenState struct {
	track     screenshots.Track
	epoch     int
	cancel    context.CancelFunc
	runID     uint64
	revision  uint64
	lastError string
	mode      string
	serial    string
}

type ScreenThumbnail struct {
	ID        string `json:"id"`
	Frame     int    `json:"frame"`
	Image     string `json:"image"`
	DeltaMs   int64  `json:"deltaMs"`
	CaptureMs int64  `json:"captureMs"`
	Streamed  bool   `json:"streamed"`
}

type ScreenFilmstrip struct {
	StandaloneCount int               `json:"standaloneCount"`
	Enabled         bool              `json:"enabled"`
	Available       bool              `json:"available"`
	Error           string            `json:"error"`
	Mode            string            `json:"mode"`
	Thumbnails      []ScreenThumbnail `json:"thumbnails"`
	Selected        *ScreenThumbnail  `json:"selected"`
}

func (p *PerfService) SetScreenCapture(enabled bool) error {
	return p.setScreenCapture(enabled, "")
}

func (p *PerfService) StartWirelessScreenCapture(address string) error {
	endpoint, err := wirelessEndpoint(address)
	if err != nil {
		return err
	}
	return p.setScreenCapture(true, endpoint)
}

func (p *PerfService) setScreenCapture(enabled bool, endpoint string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !enabled {
		p.stopScreenLocked()
		return nil
	}
	if p.screen.cancel != nil {
		return nil
	}
	if !p.connectedLocked() || p.sourceFile != "" {
		return errors.New("请先连接 Player")
	}
	if err := p.androidOnlyLocked("采集画面"); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.screen.cancel = cancel
	p.screen.lastError = ""
	p.screen.mode, p.screen.serial = "", ""
	p.screen.runID++
	go p.captureScreen(ctx, p.screen.runID, p.adbRun, p.usbSerial, endpoint, p.liveHost)
	return nil
}

func (p *PerfService) captureScreen(ctx context.Context, runID uint64, run adbforward.Runner, serial, endpoint, playerHost string) {
	if endpoint != "" {
		if err := connectScreenDevice(ctx, run, endpoint); err != nil {
			p.screenCaptureError(runID, err)
			return
		}
		serial = endpoint
	} else if serial == "" {
		selected, err := selectScreenDevice(ctx, run, playerHost)
		if err != nil {
			p.screenCaptureError(runID, err)
			return
		}
		serial = selected
	}
	p.mu.Lock()
	if p.screen.runID == runID {
		p.screen.serial = serial
	}
	p.mu.Unlock()
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	recorder := screenshots.NewRecorder(serial)
	var retryStream time.Time
	var backoff screenshots.Backoff
	failures, lastEpoch := 0, 0
	for {
		p.mu.Lock()
		epoch, revision := p.screen.epoch, p.screen.revision
		active := p.recording && p.connectedLocked() && epoch > 0
		p.mu.Unlock()
		if active && ctx.Err() == nil {
			store := func(shot screenshots.Shot, mode string) bool {
				p.mu.Lock()
				defer p.mu.Unlock()
				if ctx.Err() != nil || p.screen.epoch != epoch || p.screen.revision != revision || !p.recording {
					return false
				}
				shot.Epoch = epoch
				p.screen.track.Append(shot)
				p.screen.mode = mode
				return true
			}
			if epoch != lastEpoch {
				// The Player reconnected, so earlier failures no longer count.
				lastEpoch, retryStream = epoch, time.Time{}
				backoff.Reset()
				recorder = screenshots.NewRecorder(serial)
			}
			// A stream can fail for a moment, for example when the cable is
			// touched. Single screenshots bridge the time until the next try.
			if !time.Now().Before(retryStream) {
				if recorder.Stream(ctx, func(shot screenshots.Shot) bool { return store(shot, recorder.Mode()) }) {
					backoff.Reset()
					continue
				}
				retryStream = time.Now().Add(backoff.Next())
			}
			captureCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			shot, err := screenshots.Capture(captureCtx, serial)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				failures++
				if failures >= 3 {
					p.screenCaptureError(runID, err)
					return
				}
			} else {
				failures = 0
				store(shot, screenshots.ModeSingle)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func selectScreenDevice(ctx context.Context, run adbforward.Runner, playerHost string) (string, error) {
	devices, err := adbforward.ListDevices(run)
	if err != nil {
		return "", err
	}
	if len(devices) == 1 {
		return devices[0].Serial, nil
	}
	if len(devices) == 0 {
		return "", errors.New("没有在线 ADB 设备，请连接手机后重试")
	}
	host, err := netip.ParseAddr(playerHost)
	if err == nil && host.IsGlobalUnicast() {
		for _, d := range devices {
			if endpoint, err := netip.ParseAddrPort(d.Serial); err == nil && endpoint.Addr().Unmap() == host.Unmap() {
				return d.Serial, nil
			}
		}
		var matched string
		for _, d := range devices {
			probe, cancel := context.WithTimeout(ctx, 3*time.Second)
			out, err := run(probe, "-s", d.Serial, "shell", phoneProbe)
			cancel()
			if err == nil && readPhone(d, out).IP == host.String() {
				if matched != "" {
					matched = ""
					break
				}
				matched = d.Serial
			}
		}
		if matched != "" {
			return matched, nil
		}
	}
	return "", errors.New("有多个在线 ADB 连接，无法确定当前 Player 的手机，请在无线截图中指定地址")
}
func (p *PerfService) screenCaptureError(runID uint64, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.screen.runID == runID && p.screen.cancel != nil {
		p.screen.lastError = err.Error()
		p.stopScreenLocked()
	}
}

func (p *PerfService) stopScreenLocked() {
	if p.screen.cancel != nil {
		p.screen.cancel()
		p.screen.cancel = nil
	}
}

func (p *PerfService) resetScreenLocked(stop bool) {
	if stop {
		p.stopScreenLocked()
	}
	p.screen.track = screenshots.Track{}
	p.screen.lastError = ""
	p.screen.revision++
	if stop {
		p.screen.epoch = 0
	}
}

func (p *PerfService) screenTrackLocked() screenshots.Track {
	return screenshots.Track{Offsets: maps.Clone(p.screen.track.Offsets), Shots: slices.Clip(p.screen.track.Shots)}
}

func (p *PerfService) shotImage(shot screenshots.Shot) string {
	image, err := shot.Image()
	if err != nil {
		p.logf("无法读取截图：%v", err)
	}
	return base64.StdEncoding.EncodeToString(image)
}

func (p *PerfService) ScreenFilmstrip(offset, count, selected int) ScreenFilmstrip {
	p.mu.Lock()
	track := p.screenTrackLocked()
	result := ScreenFilmstrip{Enabled: p.screen.cancel != nil, Available: len(track.Shots) > 0, Error: p.screen.lastError, Mode: p.screen.mode}
	p.mu.Unlock()
	if !result.Available {
		return result
	}
	if p.session.Len() == 0 {
		result.StandaloneCount = len(track.Shots)
		if selected >= 0 && selected < len(track.Shots) {
			shot := track.Shots[selected]
			result.Selected = &ScreenThumbnail{Frame: selected, ID: strconv.FormatInt(shot.TimeNS, 10), Image: p.shotImage(shot), CaptureMs: shot.CaptureMs, Streamed: shot.Streamed}
		}
		return result
	}
	const maxThumbs = 10
	window := min(count, 2000)
	frames := p.session.RangeFrames(offset, window)
	var candidates []filmstripCandidate
	for position, frame := range frames {
		shot, delta, ok := track.Nearest(frame.ClockEpoch, frame.PlayerEndNS)
		if !ok {
			continue
		}
		item := filmstripCandidate{ScreenThumbnail{ID: strconv.FormatInt(shot.TimeNS, 10), Frame: offset + position, DeltaMs: delta, CaptureMs: shot.CaptureMs, Streamed: shot.Streamed}, shot}
		last := len(candidates) - 1
		if last < 0 || candidates[last].shot.TimeNS != shot.TimeNS {
			candidates = append(candidates, item)
		} else if absolute(delta) < absolute(candidates[last].thumbnail.DeltaMs) {
			candidates[last] = item
		}
	}
	for _, item := range stableThumbnails(candidates, window, maxThumbs) {
		item.thumbnail.Image = p.shotImage(item.shot)
		result.Thumbnails = append(result.Thumbnails, item.thumbnail)
	}
	if frame, ok := p.session.FrameAt(selected); ok {
		if shot, delta, found := track.Nearest(frame.ClockEpoch, frame.PlayerEndNS); found {
			result.Selected = &ScreenThumbnail{ID: strconv.FormatInt(shot.TimeNS, 10), Frame: selected, Image: p.shotImage(shot), DeltaMs: delta, CaptureMs: shot.CaptureMs, Streamed: shot.Streamed}
		}
	}
	return result
}

type filmstripCandidate struct {
	thumbnail ScreenThumbnail
	shot      screenshots.Shot
}

// stableThumbnails 把帧窗口按固定宽度分格，每格取最早的一张截图。格宽只由窗口帧数决定
// （2 的幂，至多约 limit 格），实时录制时窗口右移，仍在窗口内的格子保持同一张截图，
// 缩略图不会每次刷新都换图、跳位置。candidates 须按帧序号递增。
func stableThumbnails(candidates []filmstripCandidate, window, limit int) []filmstripCandidate {
	cell := 1
	for cell*limit < window {
		cell *= 2
	}
	picked := make([]filmstripCandidate, 0, limit+1)
	last := -1
	for _, item := range candidates {
		if index := item.thumbnail.Frame / cell; index != last {
			last = index
			picked = append(picked, item)
		}
	}
	return picked
}

func absolute(delta int64) int64 {
	return max(delta, -delta)
}
