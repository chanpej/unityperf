package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"unityperf/internal/iosusb"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

const iphoneTransport = "ios"

// IPhone is a phone or tablet on a cable. Whether a game runs on it is only
// known after connecting: asking would disturb the game.
type IPhone struct {
	Serial  string `json:"serial"`
	Name    string `json:"name"`
	Model   string `json:"model"`
	Version string `json:"version"`
}

type IPhoneList struct {
	// Service tells whether Apple's USB driver is installed and running.
	Service bool `json:"service"`
	// Detected means that Windows sees an iPhone although Devices is empty.
	Detected bool     `json:"detected"`
	Error    string   `json:"error"`
	Devices  []IPhone `json:"devices"`
}

type iphoneUSB struct {
	mux     *iosusb.Mux // Only set by tests, like present.
	present func() bool
	capture *iphoneCapture

	mu    sync.Mutex
	known map[string]iosusb.Info // By serial. The list is polled.
}

func (u *iphoneUSB) service() iosusb.Mux {
	if u.mux != nil {
		return *u.mux
	}
	return iosusb.Default()
}

func (u *iphoneUSB) info(ctx context.Context, device iosusb.Device) iosusb.Info {
	u.mu.Lock()
	defer u.mu.Unlock()
	if info, ok := u.known[device.Serial]; ok {
		return info
	}
	info, err := u.service().Info(ctx, device.ID)
	if err != nil {
		return iosusb.Info{} // Asked again next time, for example once unlocked.
	}
	if u.known == nil {
		u.known = make(map[string]iosusb.Info)
	}
	u.known[device.Serial] = info
	return info
}

// IPhones lists iPhones and iPads connected by USB.
func (p *PerfService) IPhones() IPhoneList {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result := IPhoneList{Devices: []IPhone{}}
	devices, err := p.iphones.service().Devices(ctx)
	result.Service = !errors.Is(err, iosusb.ErrNoService)
	if len(devices) == 0 {
		present := p.iphones.present
		if present == nil {
			present = iosusb.Present
		}
		result.Detected = present()
	}
	if err != nil {
		if result.Service {
			result.Error = err.Error()
		}
		return result
	}
	for _, device := range devices {
		info := p.iphones.info(ctx, device)
		model, _ := iphoneModel(info.Model)
		result.Devices = append(result.Devices, IPhone{device.Serial, info.Name, model, info.Version})
	}
	return result
}

// ConnectIPhone connects to the Development Player on an iPhone over USB. An
// empty serial means the only one connected.
func (p *PerfService) ConnectIPhone(serial string) (protocol.Handshake, error) {
	return p.connectExclusive(func(ctx context.Context) (protocol.Handshake, error) {
		return p.dialIPhone(ctx, serial, true)
	})
}

func (p *PerfService) dialIPhone(ctx context.Context, serial string, fresh bool) (protocol.Handshake, error) {
	mux := p.iphones.service()
	devices, err := mux.Devices(ctx)
	if ctx.Err() != nil {
		return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
	}
	if err != nil {
		return protocol.Handshake{}, err
	}
	if serial == "" && len(devices) > 1 {
		return protocol.Handshake{}, errors.New("连接了多台 iPhone，请选择其中一台")
	}
	var device iosusb.Device
	for _, candidate := range devices {
		if serial == "" || candidate.Serial == serial {
			device = candidate
		}
	}
	if device.Serial == "" {
		return protocol.Handshake{}, errors.New("没有找到 iPhone，请解锁手机并点「信任」，或拔下数据线重新插上")
	}
	info := p.iphones.info(ctx, device)
	p.mu.Lock()
	p.iphoneSerial = device.Serial
	if fresh {
		// It would keep measuring an Android phone that is not being profiled.
		p.disableGPUCountersLocked("")
	}
	p.mu.Unlock()
	hs, err := p.connectPlayer(ctx, "", iphoneTransport, fresh, func() (protocol.Handshake, int, error) {
		return p.client.ConnectVia(ctx, func(ctx context.Context, port int) (net.Conn, error) {
			conn, err := mux.Dial(ctx, device.ID, port)
			if errors.Is(err, iosusb.ErrRefused) {
				err = unityprofiler.ErrPortClosed
			}
			return conn, err
		}, p.onFrame, p.onClosed)
	})
	if errors.Is(err, unityprofiler.ErrPortClosed) {
		return protocol.Handshake{}, fmt.Errorf("已找到 %s，但上面没有正在运行的 Unity 开发包。请打开 Unity 2022 的 Development Build 并保持在前台",
			cmp.Or(info.Name, "iPhone"))
	}
	if err != nil {
		return protocol.Handshake{}, err
	}
	model, chip := iphoneModel(info.Model)
	p.client.PatchHandshake(func(h *protocol.Handshake) {
		h.DeviceModel = cmp.Or(model, h.DeviceModel)
		if info.Version != "" {
			h.OS = "iOS " + info.Version
		}
	})
	if patched, err := p.client.Handshake(); err == nil {
		hs = patched
		p.mu.Lock()
		if p.wantLive {
			p.liveHS, p.loadedHS = hs, hs
			if p.capturePhone == nil && model != "" {
				phone := upac.PhoneInfo{Brand: "Apple", Model: model, SoC: chip}
				if chip != "" {
					phone.GPU = chip + " GPU"
				}
				p.capturePhone = &phone
			}
		}
		p.mu.Unlock()
	}
	return hs, nil
}
