package services

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"unityperf/internal/iosusb"
	"unityperf/internal/iosusb/iosusbtest"
	"unityperf/internal/unityprofiler"
)

func iphoneService(t *testing.T) (*PerfService, *iosusbtest.Server) {
	t.Helper()
	server, err := iosusbtest.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	p := newTestService()
	p.iphones.mux = &iosusb.Mux{Address: server.Address()}
	p.iphones.present = func() bool { return false }
	p.adbRun = func(context.Context, ...string) (string, error) {
		return "List of devices attached\nANDROID device model:Other", nil
	}
	t.Cleanup(p.Disconnect)
	return p, server
}

func startPlayer(t *testing.T) (*unityprofiler.Player, string) {
	t.Helper()
	player := unityprofiler.NewPlayer()
	port, err := player.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(player.Stop)
	return player, net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatal(what)
}

func TestIPhoneOverUSB(t *testing.T) {
	p, server := iphoneService(t)
	want := IPhone{iosusbtest.Serial, "测试 <iPhone> & 1", "iPhone 13 Pro", "17.2"}
	if list := p.IPhones(); !list.Service || list.Error != "" || len(list.Devices) != 1 || list.Devices[0] != want {
		t.Fatalf("%+v", list)
	}

	// No game yet: the message says what to do, and nothing stays behind.
	if _, err := p.ConnectIPhone(want.Serial); err == nil || !strings.Contains(err.Error(), "Development Build") {
		t.Fatal(err)
	}
	if st := p.Status(); st.Connected || st.Connecting || st.Reconnecting || st.Transport != "" {
		t.Fatalf("%+v", st)
	}

	// The first port may be taken by an earlier run of the game.
	_, address := startPlayer(t)
	server.Forward(unityprofiler.PlayerPortMin+2, address)
	hs, err := p.ConnectIPhone("")
	if err != nil || hs.UnityVersion != "2022.3.47f1" || hs.OS != "iOS 17.2" {
		t.Fatalf("%+v, %v", hs, err)
	}
	eventually(t, "no frames arrived", func() bool { return p.Status().Retained > 5 })
	if st := p.Status(); !st.Connected || st.Transport != iphoneTransport || !st.UnitySupported {
		t.Fatalf("%+v", st)
	}

	if phone := p.Status().Phone; phone == nil || phone.Brand != "Apple" || phone.Model != "iPhone 13 Pro" || phone.SoC != "Apple A15" || phone.Serial != "" {
		t.Errorf("phone = %+v", phone)
	}
	p.Disconnect()
	if st := p.Status(); st.Connected || st.Transport != "" || p.iphoneSerial != "" {
		t.Fatalf("%+v", st)
	}
}

func TestIPhoneReconnectsAfterReplugging(t *testing.T) {
	p, server := iphoneService(t)
	old := reconnectInterval
	reconnectInterval = 20 * time.Millisecond
	t.Cleanup(func() { p.Disconnect(); reconnectInterval = old })
	player, address := startPlayer(t)
	server.Forward(unityprofiler.PlayerPortMin, address)
	if _, err := p.ConnectIPhone(iosusbtest.Serial); err != nil {
		t.Fatal(err)
	}
	eventually(t, "no frames arrived", func() bool { return p.Status().Retained > 5 })
	server.Plug(false)
	player.DropClients()
	eventually(t, "loss was not noticed", func() bool { st := p.Status(); return !st.Connected && st.Reconnecting })
	kept := p.Status().Retained
	server.Plug(true) // With another device ID.
	eventually(t, "not reconnected", func() bool { return p.Status().Connected })
	eventually(t, "recording did not continue", func() bool { return p.Status().Retained > kept+5 })
}

// Apple's service sometimes misses a phone that Windows has recognized.
func TestIPhoneMissedByService(t *testing.T) {
	p, server := iphoneService(t)
	p.iphones.present = func() bool { return true }
	if list := p.IPhones(); list.Detected || len(list.Devices) != 1 {
		t.Fatalf("listed phone: %+v", list)
	}
	server.Plug(false)
	if list := p.IPhones(); !list.Detected || !list.Service {
		t.Fatalf("missed phone: %+v", list)
	}
	server.Close()
	if list := p.IPhones(); !list.Detected || list.Service {
		t.Fatalf("no service: %+v", list)
	}
}

func TestIPhoneErrors(t *testing.T) {
	p, server := iphoneService(t)
	if _, err := p.ConnectIPhone("OTHER"); err == nil || !strings.Contains(err.Error(), "没有找到 iPhone") {
		t.Fatal(err)
	}
	silent, accepted := silentPlayer(t)
	server.Forward(unityprofiler.PlayerPortMin, net.JoinHostPort("127.0.0.1", strconv.Itoa(silent)))
	result := make(chan error, 1)
	go func() { _, err := p.ConnectIPhone(""); result <- err }()
	<-accepted
	within(t, 2*time.Second, "disconnect", p.Disconnect)
	if err := <-result; !errors.Is(err, unityprofiler.ErrConnectCanceled) {
		t.Fatal(err)
	}
	server.Close()
	if list := p.IPhones(); list.Service || list.Error != "" || len(list.Devices) != 0 {
		t.Fatalf("%+v", list)
	}
	if _, err := p.ConnectIPhone(""); !errors.Is(err, iosusb.ErrNoService) {
		t.Fatal(err)
	}
}
