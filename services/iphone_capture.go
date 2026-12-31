package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"unityperf/internal/gpucounters"
	"unityperf/internal/iosdevice"
	"unityperf/internal/memsnap"
	"unityperf/internal/screenshots"
)

const screenModeIPhone = "ios"

// iphoneCapture is what package iosdevice measures. Tests replace it.
type iphoneCapture struct {
	screen func(ctx context.Context, serial string, consume func(screenshots.Shot) bool) error
	gpu    func(ctx context.Context, serial string, consume func([]string, []float64) bool) error
	memory func(ctx context.Context, serial, name string) (iosdevice.Footprint, error)
}

var realIPhone = iphoneCapture{iosdevice.Screen, iosdevice.GPU, iosdevice.Memory}

func (u *iphoneUSB) device() iphoneCapture {
	if u.capture != nil {
		return *u.capture
	}
	return realIPhone
}

// captureIPhoneScreen follows the recording like captureScreen does for Android.
func (p *PerfService) captureIPhoneScreen(ctx context.Context, runID uint64, serial string) {
	p.mu.Lock()
	if p.screen.runID == runID {
		p.screen.serial = serial
	}
	p.mu.Unlock()
	worked, failures := false, 0
	for ctx.Err() == nil {
		p.mu.Lock()
		epoch, revision := p.screen.epoch, p.screen.revision
		active := p.recording && p.connectedLocked() && epoch > 0
		p.mu.Unlock()
		pause := 500 * time.Millisecond
		if active {
			err := p.iphones.device().screen(ctx, serial, func(shot screenshots.Shot) bool {
				failures = 0
				worked = true
				return p.storeShot(ctx, epoch, revision, shot, screenModeIPhone)
			})
			if err != nil && ctx.Err() == nil {
				p.logf("iPhone 画面采集中断：%v", err)
				// Once it has worked, an error is most likely a pulled cable.
				if failures++; !worked || failures >= 20 {
					p.screenCaptureError(runID, err)
					return
				}
				pause = 3 * time.Second
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// storeShot adds a picture unless the recording it was taken for has ended.
func (p *PerfService) storeShot(ctx context.Context, epoch int, revision uint64, shot screenshots.Shot, mode string) bool {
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

// iphoneGPUStream adapts the iPhone's readings to the counter track.
func (p *PerfService) iphoneGPUStream(ctx context.Context, serial string, emit func(gpucounters.Row)) error {
	first := true
	return p.iphones.device().gpu(ctx, serial, func(names []string, values []float64) bool {
		emit(gpucounters.Row{Time: time.Now(), Names: names, Values: values, First: first})
		first = false
		return true
	})
}

func (p *PerfService) onIPhone() (serial string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.iphoneSerial, p.transport == iphoneTransport
}

func (p *PerfService) captureIPhoneMemory(serial string) (MemorySample, error) {
	session := p.memorySession()
	p.mu.Lock()
	name := p.liveHS.AppVersion // The project name, by default also the app's.
	thumbnail := p.memoryThumbnailLocked(time.Now().UnixMilli())
	p.mu.Unlock()
	result, err := p.iphones.device().memory(context.Background(), serial, name)
	if err != nil {
		return MemorySample{}, err
	}
	target := fmt.Sprintf("iPhone · %s PID %d", cmp.Or(result.Bundle, result.Name), result.PID)
	return p.rememberMemory(session, "", MemorySample{Thumbnail: thumbnail, Source: "pss", Target: target,
		Rows: []memsnap.Row{{Name: "Footprint", Bytes: result.Bytes}}})
}

// iphoneModel turns "iPhone12,1" into the name people know and its chip.
// Unknown models keep their identifier.
func iphoneModel(identifier string) (name, chip string) {
	if entry, ok := iphoneModels[identifier]; ok {
		name, chip, _ = strings.Cut(entry, "|")
		return "iPhone " + name, "Apple " + chip
	}
	return identifier, ""
}

var iphoneModels = map[string]string{
	"iPhone10,1": "8|A11", "iPhone10,4": "8|A11", "iPhone10,2": "8 Plus|A11", "iPhone10,5": "8 Plus|A11", "iPhone10,3": "X|A11", "iPhone10,6": "X|A11",
	"iPhone11,2": "XS|A12", "iPhone11,4": "XS Max|A12", "iPhone11,6": "XS Max|A12", "iPhone11,8": "XR|A12",
	"iPhone12,1": "11|A13", "iPhone12,3": "11 Pro|A13", "iPhone12,5": "11 Pro Max|A13", "iPhone12,8": "SE 2|A13",
	"iPhone13,1": "12 mini|A14", "iPhone13,2": "12|A14", "iPhone13,3": "12 Pro|A14", "iPhone13,4": "12 Pro Max|A14",
	"iPhone14,4": "13 mini|A15", "iPhone14,5": "13|A15", "iPhone14,2": "13 Pro|A15", "iPhone14,3": "13 Pro Max|A15", "iPhone14,6": "SE 3|A15",
	"iPhone14,7": "14|A15", "iPhone14,8": "14 Plus|A15", "iPhone15,2": "14 Pro|A16", "iPhone15,3": "14 Pro Max|A16",
	"iPhone15,4": "15|A16", "iPhone15,5": "15 Plus|A16", "iPhone16,1": "15 Pro|A17 Pro", "iPhone16,2": "15 Pro Max|A17 Pro",
	"iPhone17,3": "16|A18", "iPhone17,4": "16 Plus|A18", "iPhone17,1": "16 Pro|A18 Pro", "iPhone17,2": "16 Pro Max|A18 Pro", "iPhone17,5": "16e|A18",
}

var errIPhoneWireless = errors.New("iPhone 的画面通过数据线采集，请取消「无线截图」")
