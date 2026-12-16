package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/screenshots"
	"unityperf/internal/upac"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type MemoryRecord struct {
	Thumbnail []byte       `json:"thumbnail,omitempty"`
	ID        string       `json:"id"`
	Session   string       `json:"session"`
	Time      int64        `json:"time"`
	Path      string       `json:"path"`
	Sample    MemorySample `json:"sample"`
}
type MemoryLibrary struct {
	Session string         `json:"session"`
	Records []MemoryRecord `json:"records"`
}

func (p *PerfService) memorySession() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return fmt.Sprintf("%s-%d", p.historyInstance, p.captureGeneration)
}
func (p *PerfService) rememberMemory(session, path string, sample MemorySample) (MemorySample, error) {
	var data []byte
	if path != "" {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return MemorySample{}, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if session != fmt.Sprintf("%s-%d", p.historyInstance, p.captureGeneration) {
		return MemorySample{}, errors.New("采集期间会话已切换，请重新采集")
	}
	p.memoryEntries = append(p.memoryEntries, upac.MemoryEntry{Thumbnail: sample.Thumbnail, Time: time.Now().UnixMilli(), Source: sample.Source, Target: sample.Target, Rows: sample.Rows, Data: data})
	return sample, nil
}
func (p *PerfService) OpenMemorySnapshot(path string) (MemorySample, error) {
	return readMemorySnapshot(path)
}
func (p *PerfService) MemorySnapshotLibrary() (MemoryLibrary, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	session := fmt.Sprintf("%s-%d", p.historyInstance, p.captureGeneration)
	result := MemoryLibrary{Session: session, Records: []MemoryRecord{}}
	for i := len(p.memoryEntries) - 1; i >= 0; i-- {
		e := p.memoryEntries[i]
		thumbnail := e.Thumbnail
		// A standalone ADB snapshot is not necessarily from the phone that
		// supplied the last screen track before disconnecting.
		if len(thumbnail) == 0 && (p.sourceFile != "" || p.usbSerial != "" || p.liveHost != "") {
			thumbnail = p.memoryThumbnailLocked(e.Time)
		}
		result.Records = append(result.Records, MemoryRecord{Thumbnail: thumbnail, ID: fmt.Sprintf("%s-%d", session, i), Session: session, Time: e.Time, Sample: MemorySample{Source: e.Source, Target: e.Target, Rows: e.Rows}})
	}
	return result, nil
}

// Only use an image close to the capture time, so old snapshots never show
// an unrelated image from the currently connected game.
func (p *PerfService) memoryThumbnailLocked(at int64) []byte {
	best := int64(3000)
	var image []byte
	for _, shot := range p.screen.track.Shots {
		delta := shot.TimeNS/int64(time.Millisecond) - at
		if delta < 0 {
			delta = -delta
		}
		if delta <= best && len(shot.JPEG) > 0 {
			best = delta
			image = shot.JPEG
		}
	}
	return image
}

func memoryPlayerDevice(ctx context.Context, run adbforward.Runner, host string) (string, error) {
	serial, err := selectScreenDevice(ctx, run, host)
	if err != nil {
		return "", err
	}
	// Even a single attached Android device may be unrelated to an iPhone Player.
	if host != "" {
		probe, err := run(ctx, "-s", serial, "shell", phoneProbe)
		if err != nil || readPhone(adbforward.Device{Serial: serial}, probe).IP != host {
			return "", fmt.Errorf("ADB 设备与 Player 地址 %s 不匹配", host)
		}
	}
	return serial, nil
}

// Android snapshots already selected their ADB transport. Only a mini-game
// snapshot may need to discover the transport from a connected Player.
func (p *PerfService) captureMemoryThumbnail(serial string, capture func(context.Context, string) (screenshots.Shot, error)) []byte {
	p.mu.Lock()
	run, usb, host := p.adbRun, p.usbSerial, p.liveHost
	var image []byte
	// A standalone snapshot may follow a disconnect from a different phone.
	if serial == "" || serial == usb || host != "" {
		image = p.memoryThumbnailLocked(time.Now().UnixMilli())
	}
	p.mu.Unlock()
	if serial == "" {
		serial = usb
	} else if usb != "" && usb != serial {
		return nil
	}
	if len(image) > 0 {
		return image
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if serial == "" {
		var err error
		serial, err = memoryPlayerDevice(ctx, run, host)
		if err != nil {
			p.logf("内存快照缩略图获取失败：%v", err)
			return nil
		}
	}
	shot, err := capture(ctx, serial)
	if err != nil {
		p.logf("内存快照缩略图获取失败：%v", err)
		return nil
	}
	return shot.JPEG
}
func (p *PerfService) ShowMemoryWindow() {
	p.memoryWindowMu.Lock()
	defer p.memoryWindowMu.Unlock()
	app := application.Get()
	if w, ok := app.Window.GetByName("memory-snapshots"); ok {
		if w.IsMinimised() {
			w.Restore()
		}
		w.Show()
		w.Focus()
		return
	}
	app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "memory-snapshots", Title: "内存快照 · unityperf", URL: "/?window=memory", Width: 1020, Height: 680, MinWidth: 700, MinHeight: 440, BackgroundColour: application.NewRGB(255, 255, 255), Windows: application.WindowsWindow{Theme: application.Light}})
}
