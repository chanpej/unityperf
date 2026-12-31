package iosusb_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"reflect"
	"testing"
	"time"

	"unityperf/internal/iosusb"
	"unityperf/internal/iosusb/iosusbtest"
)

func start(t *testing.T) (*iosusbtest.Server, iosusb.Mux) {
	t.Helper()
	server, err := iosusbtest.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	return server, iosusb.Mux{Address: server.Address()}
}

func TestDevicesAndInfo(t *testing.T) {
	server, mux := start(t)
	devices, err := mux.Devices(t.Context())
	if err != nil || len(devices) != 1 || devices[0].Serial != iosusbtest.Serial {
		t.Fatalf("%+v, %v", devices, err)
	}
	info, err := mux.Info(t.Context(), devices[0].ID)
	if err != nil || info != (iosusb.Info{Name: "测试 <iPhone> & 1", Model: "iPhone14,2", Version: "17.2"}) {
		t.Fatalf("%+v, %v", info, err)
	}
	server.Plug(false)
	if devices, err := mux.Devices(t.Context()); err != nil || len(devices) != 0 {
		t.Fatalf("%+v, %v", devices, err)
	}
	if _, err := mux.Info(t.Context(), 3); !errors.Is(err, iosusb.ErrUnplugged) {
		t.Fatal(err)
	}
}

func TestDialCarriesData(t *testing.T) {
	server, mux := start(t)
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		conn, err := echo.Accept()
		if err != nil {
			return
		}
		// Speaking first must not get lost behind usbmuxd's own reply.
		_, _ = conn.Write([]byte("hello"))
		_, _ = io.Copy(conn, conn)
	}()
	if _, err := mux.Dial(t.Context(), 3, 55000); !errors.Is(err, iosusb.ErrRefused) {
		t.Fatal(err)
	}
	server.Forward(55000, echo.Addr().String())
	conn, err := mux.Dial(t.Context(), 3, 55000)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	data := bytes.Repeat([]byte("0123456789"), 100_000)
	go func() { _, _ = conn.Write(data) }()
	got := make([]byte, 5+len(data))
	if _, err := io.ReadFull(conn, got); err != nil || string(got[:5]) != "hello" || !bytes.Equal(got[5:], data) {
		t.Fatalf("data differs: %v", err)
	}
}

func TestMissingOrSilentService(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := iosusb.Mux{Address: listener.Addr().String()}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()
	if _, err := mux.Dial(ctx, 3, 55000); !errors.Is(err, context.Canceled) || time.Since(started) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(started))
	}
	listener.Close()
	if _, err := mux.Devices(t.Context()); !errors.Is(err, iosusb.ErrNoService) {
		t.Fatal(err)
	}
}

func TestPlist(t *testing.T) {
	want := map[string]any{"a": "x<&>y", "n": 7, "yes": true, "no": false, "list": []any{1, "two", map[string]any{"k": "v"}}, "empty": map[string]any{}}
	got, err := iosusb.DecodePlist(iosusb.EncodePlist(want))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%#v, %v", got, err)
	}
	apple := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>Number</key><integer>3</integer>
	<key>Big</key><integer>18446744073709551615</integer>
	<key>Key</key><data>AAEC</data><key>On</key><true/>
</dict></plist>`
	if got, err := iosusb.DecodePlist([]byte(apple)); err != nil || got["Number"] != 3 || got["On"] != true {
		t.Fatalf("%#v, %v", got, err)
	}
	for _, bad := range []string{"", "<plist><dict><key>a</key>", "<plist><string>x</string></plist>", "bad"} {
		if _, err := iosusb.DecodePlist([]byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
