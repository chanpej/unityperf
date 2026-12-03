package services

import (
	"context"
	"net"
	"time"

	"unityperf/internal/adbforward"
)

const playerLogCapacity = 500

type PlayerLog struct {
	ID         int64  `json:"id"`
	ReceivedAt int64  `json:"receivedAt"`
	Level      string `json:"level"`
	Text       string `json:"text"`
}

type playerLogBuffer struct {
	entries [playerLogCapacity]PlayerLog
	next    int64
	count   int64
}

func (buffer *playerLogBuffer) append(level, text string) {
	buffer.next++
	buffer.entries[(buffer.next-1)%playerLogCapacity] = PlayerLog{buffer.next, time.Now().UnixMilli(), level, text}
	if buffer.count < playerLogCapacity {
		buffer.count++
	}
}

func (p *PerfService) PlayerLogs(after int64) []PlayerLog {
	p.mu.Lock()
	defer p.mu.Unlock()
	buffer := &p.playerLogs
	start := max(after, buffer.next-buffer.count)
	if start >= buffer.next {
		return nil
	}
	logs := make([]PlayerLog, 0, buffer.next-start)
	for index := start; index < buffer.next; index++ {
		logs = append(logs, buffer.entries[index%playerLogCapacity])
	}
	return logs
}

func (p *PerfService) onPlayerLog(level, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if text != "" && (p.incoming != nil || p.transport == "adb" || p.transport == "tcp") {
		p.playerLogs.append(level, text)
	}
}

func (p *PerfService) startAndroidLogsLocked(run adbforward.Runner, serial, packageID, host string) {
	if p.usbLogCancel != nil {
		p.usbLogCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.usbLogCancel = cancel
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
		err := adbforward.StreamUnityLogs(ctx, run, serial, packageID, func(level, text string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if ctx.Err() == nil && (p.transport == "adb" || p.transport == "tcp") {
				p.playerLogs.append(level, text)
			}
		})
		if err != nil && ctx.Err() == nil {
			p.logf("读取 Android Unity 日志失败: %v", err)
		}
	}()
}
