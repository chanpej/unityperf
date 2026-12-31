package services

import (
	"context"
	"net"
	"strconv"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/upac"
)

const playerLogCapacity = 500

type playerLogBuffer struct {
	entries  [playerLogCapacity]upac.UnityLog
	next     int64
	count    int64
	track    upac.LogTrack
	bytes    int
	hasFrame bool
}

func (buffer *playerLogBuffer) reset(track upac.LogTrack) {
	// Live log cursors are monotonic. Replay uses the archive's original IDs.
	*buffer = playerLogBuffer{next: buffer.next, track: track}
}

func (p *PerfService) appendLogLocked(level, text string, deviceAt int64, history bool) {
	if text == "" || p.sourceFile != "" {
		return
	}
	buffer := &p.playerLogs
	buffer.next++
	row := upac.UnityLog{ID: buffer.next, ReceivedAt: time.Now().UnixMilli(), Level: level, Text: text, DeviceAt: deviceAt, History: history}
	if !history && p.recording && buffer.hasFrame {
		if frame, ok := p.session.FrameAt(p.session.Len() - 1); ok {
			row.ClockEpoch = frame.ClockEpoch
			row.LastFrameIndex = strconv.FormatUint(frame.Summary.FrameIndex, 10)
		}
	}
	buffer.entries[(buffer.next-1)%playerLogCapacity] = row
	if buffer.count < playerLogCapacity {
		buffer.count++
	}
	if !p.recording {
		return
	}
	if len(text) > upac.MaxLogTextBytes {
		buffer.track.Dropped++
		return
	}
	for len(buffer.track.Entries) >= upac.MaxUnityLogs || buffer.bytes+len(text) > upac.MaxLogTextBytes {
		buffer.bytes -= len(buffer.track.Entries[0].Text)
		buffer.track.Entries[0] = upac.UnityLog{}
		buffer.track.Entries = buffer.track.Entries[1:]
		buffer.track.Dropped++
	}
	buffer.track.Entries = append(buffer.track.Entries, row)
	buffer.bytes += len(text)
}

// ClearPlayerLogs removes only displayed live records. A concurrent append
// after the caller's cursor remains available to both the viewer and export.
func (p *PerfService) ClearPlayerLogs(through int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sourceFile != "" {
		return
	}
	b := &p.playerLogs
	for b.count > 0 && b.next-b.count < through {
		b.entries[(b.next-b.count)%playerLogCapacity] = upac.UnityLog{}
		b.count--
	}
	for len(b.track.Entries) > 0 && b.track.Entries[0].ID <= through {
		b.bytes -= len(b.track.Entries[0].Text)
		b.track.Entries[0] = upac.UnityLog{}
		b.track.Entries = b.track.Entries[1:]
	}
	if through > 0 {
		b.track.Dropped = 0
	}
}

func (p *PerfService) PlayerLogs(after int64) []upac.UnityLog {
	p.mu.Lock()
	defer p.mu.Unlock()
	buffer := &p.playerLogs
	if p.sourceFile != "" {
		rows := buffer.track.Entries
		for len(rows) > 0 && rows[0].ID <= after {
			rows = rows[1:]
		}
		return append([]upac.UnityLog(nil), rows...)
	}
	start := max(after, buffer.next-buffer.count)
	if start >= buffer.next {
		return nil
	}
	logs := make([]upac.UnityLog, 0, buffer.next-start)
	for index := start; index < buffer.next; index++ {
		logs = append(logs, buffer.entries[index%playerLogCapacity])
	}
	return logs
}

func (p *PerfService) onPlayerLog(level, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if text != "" && (p.incoming != nil || p.transport == "adb" || p.transport == "tcp" || p.transport == iphoneTransport) {
		p.appendLogLocked(level, text, 0, false)
	}
}

func (p *PerfService) startAndroidLogsLocked(run adbforward.Runner, serial, packageID, host string, fresh bool) {
	if p.usbLogCancel != nil {
		p.usbLogCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.usbLogCancel = cancel
	generation := p.captureGeneration
	go func() {
		if host != "" {
			devices, err := adbforward.ListDevices(run)
			if err != nil {
				return
			}
			for _, device := range devices {
				probe, cancelProbe := context.WithTimeout(ctx, 3*time.Second)
				info, err := run(probe, "-s", device.Serial, "shell", phoneProbe)
				cancelProbe()
				if err == nil && net.ParseIP(host).Equal(net.ParseIP(readPhone(device, info).IP)) {
					serial = device.Serial
					break
				}
			}
			if serial == "" || ctx.Err() != nil {
				return
			}
			packageID = adbforward.ForegroundPackage(run, serial)
		}
		err := adbforward.StreamUnityLogs(ctx, run, serial, packageID, func(level, text string, at int64, history bool) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if history && (!fresh || generation != p.captureGeneration) {
				return
			}
			if ctx.Err() == nil && (p.transport == "adb" || p.transport == "tcp") {
				p.appendLogLocked(level, text, at, history)
			}
		})
		if err != nil && ctx.Err() == nil {
			p.logf("读取 Android Unity 日志失败: %v", err)
		}
	}()
}
