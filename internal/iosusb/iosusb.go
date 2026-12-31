// Package iosusb opens TCP connections to an iPhone over its USB cable.
//
// Apple's driver package runs usbmuxd, which forwards a connection to a port on
// the phone's own loopback interface. The Unity Editor profiles iOS players the
// same way. No jailbreak or extra software on the phone is involved.
package iosusb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"time"
)

var (
	// ErrNoService means that Apple's USB service is missing or stopped.
	ErrNoService = errors.New("没有检测到 Apple 的 USB 服务，请安装 iTunes 或「Apple 设备」应用")
	// ErrRefused means that nothing listens on the requested port.
	ErrRefused = errors.New("iPhone 上的端口没有打开")
	// ErrUnplugged means that the phone went away.
	ErrUnplugged = errors.New("iPhone 已断开，请重新插入数据线并解锁手机")
)

const (
	replyTimeout = 3 * time.Second
	lockdownPort = 62078

	resultOK          = 0
	resultBadDevice   = 2
	resultConnRefused = 3
)

// Device is one iPhone or iPad on a cable. ID changes with every connection,
// Serial does not.
type Device struct {
	ID     int
	Serial string
}

// Info is what a phone tells without being paired.
type Info struct {
	Name    string // Chosen by its owner.
	Model   string // For example iPhone14,2.
	Version string
}

// Mux talks to usbmuxd at Address, "host:port" or the path of a Unix socket.
type Mux struct{ Address string }

// Default returns the system's usbmuxd. The variable is the one libimobiledevice
// uses.
func Default() Mux {
	if address := os.Getenv("USBMUXD_SOCKET_ADDRESS"); address != "" {
		return Mux{strings.TrimPrefix(address, "UNIX:")}
	}
	if runtime.GOOS == "windows" {
		return Mux{"127.0.0.1:27015"}
	}
	return Mux{"/var/run/usbmuxd"}
}

func (mux Mux) open(ctx context.Context) (net.Conn, error) {
	network := "tcp"
	if strings.HasPrefix(mux.Address, "/") {
		network = "unix"
	}
	conn, err := (&net.Dialer{Timeout: replyTimeout}).DialContext(ctx, network, mux.Address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w（%v）", ErrNoService, err)
	}
	return conn, nil
}

// request sends one message and returns the reply. The connection stays usable:
// nothing after the reply is read.
func request(ctx context.Context, conn net.Conn, message map[string]any) (map[string]any, error) {
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	_ = conn.SetDeadline(time.Now().Add(replyTimeout))
	message["ClientVersionString"], message["ProgName"], message["kLibUSBMuxVersion"] = "unityperf", "unityperf", 3
	body := EncodePlist(message)
	// Length including the header, version 1, message type 8 (plist), tag.
	packet := binary.LittleEndian.AppendUint32(nil, uint32(16+len(body)))
	packet = binary.LittleEndian.AppendUint32(packet, 1)
	packet = binary.LittleEndian.AppendUint32(packet, 8)
	packet = binary.LittleEndian.AppendUint32(packet, 1)
	if _, err := conn.Write(append(packet, body...)); err != nil {
		return nil, err
	}
	var head [16]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(head[:])
	if size < 16 {
		return nil, errors.New("usbmuxd: invalid reply")
	}
	reply, err := readLimited(conn, size-16)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return DecodePlist(reply)
}

// Devices lists phones on a cable, not those reachable over Wi-Fi sync.
func (mux Mux) Devices(ctx context.Context) ([]Device, error) {
	conn, err := mux.open(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	reply, err := request(ctx, conn, map[string]any{"MessageType": "ListDevices"})
	if err != nil {
		return nil, fmt.Errorf("读取 iPhone 列表失败：%w", err)
	}
	devices := []Device{}
	list, _ := reply["DeviceList"].([]any)
	for _, item := range list {
		entry, _ := item.(map[string]any)
		properties, _ := entry["Properties"].(map[string]any)
		id, ok := entry["DeviceID"].(int)
		serial, _ := properties["SerialNumber"].(string)
		if ok && serial != "" && properties["ConnectionType"] == "USB" {
			devices = append(devices, Device{id, serial})
		}
	}
	return devices, nil
}

// Dial connects to a TCP port on the phone.
func (mux Mux) Dial(ctx context.Context, device, port int) (net.Conn, error) {
	conn, err := mux.open(ctx)
	if err != nil {
		return nil, err
	}
	// The port is in network byte order, inside a little-endian protocol.
	swapped := (port&0xff)<<8 | port>>8
	reply, err := request(ctx, conn, map[string]any{"MessageType": "Connect", "DeviceID": device, "PortNumber": swapped})
	if err == nil {
		switch number, ok := reply["Number"].(int); {
		case ok && number == resultOK:
			return conn, nil
		case ok && number == resultConnRefused:
			err = ErrRefused
		case ok && number == resultBadDevice:
			err = ErrUnplugged
		default:
			err = fmt.Errorf("usbmuxd 返回 %v", reply["Number"])
		}
	}
	conn.Close()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, err
}

// Info asks lockdownd for the phone's name and version.
func (mux Mux) Info(ctx context.Context, device int) (Info, error) {
	conn, err := mux.Dial(ctx, device, lockdownPort)
	if err != nil {
		return Info{}, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	_ = conn.SetDeadline(time.Now().Add(replyTimeout))
	body := EncodePlist(map[string]any{"Label": "unityperf", "Request": "GetValue"})
	if _, err := conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...)); err != nil {
		return Info{}, err
	}
	var size uint32
	if err := binary.Read(conn, binary.BigEndian, &size); err != nil {
		return Info{}, err
	}
	data, err := readLimited(conn, size)
	if err != nil {
		return Info{}, err
	}
	reply, err := DecodePlist(data)
	if err != nil {
		return Info{}, err
	}
	values, ok := reply["Value"].(map[string]any)
	if !ok {
		return Info{}, fmt.Errorf("lockdownd 返回 %v", reply["Error"])
	}
	text := func(key string) string { value, _ := values[key].(string); return value }
	return Info{text("DeviceName"), text("ProductType"), text("ProductVersion")}, nil
}
