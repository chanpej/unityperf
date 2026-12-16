package services

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"unityperf/internal/adbforward"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

func TestPhoneDetailsAndWirelessPort(t *testing.T) {
	data := "Samsung\nSM-G9650\n10\n29\narm64-v8a\n34567\nPhysical size: 1440x2960\nMemTotal: 123 kB\n9: wlan0 inet 10.2.3.4/24 scope global wlan0"
	phone := readPhone(adbforward.Device{Serial: "USB001"}, data)
	if phone.Endpoint != "10.2.3.4:34567" || phone.Screen != "1440x2960" || phone.Android != "10" || phone.Memory != "123 kB" {
		t.Fatal(phone)
	}
	phone = readPhone(adbforward.Device{Serial: "10.2.3.4:44000"}, data)
	if phone.Endpoint != phone.Serial {
		t.Fatal(phone)
	}
}

func TestImportedRecordingPhoneSurvivesExportAndClearsForLegacy(t *testing.T) {
	svc := NewPerfService()
	defer svc.ServiceShutdown()
	dir := t.TempDir()
	phone := &upac.PhoneInfo{Model: "Pixel", Brand: "Google", Android: "13", SDK: "33", ABI: "arm64-v8a", Screen: "1080x2400", Memory: "123 kB", IP: "10.0.0.8", Endpoint: "10.0.0.8:5555", Serial: "abc"}
	for _, want := range []*upac.PhoneInfo{phone, nil} {
		input := upac.File{Phone: want, Handshake: protocol.Handshake{UnityVersion: "2022.3.47f1", DeviceName: "Player"}, Raw: unityprofiler.SampleProfilerCapture()}
		src, dst := filepath.Join(dir, "in.upac"), filepath.Join(dir, "out.upac")
		if err := upac.SaveFile(src, input); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ImportCapture(src); err != nil {
			t.Fatal(err)
		}
		if err := svc.ExportCapture(dst); err != nil {
			t.Fatal(err)
		}
		got, err := upac.LoadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		if got.Handshake != input.Handshake || (got.Phone == nil) != (want == nil) || (want != nil && *got.Phone != *want) {
			t.Fatalf("metadata lost: %+v / %+v", got.Handshake, got.Phone)
		}
	}
}

func TestDualTransportHandset(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		p := newTestService()
		first, second := "ABC", "10.1.2.3:36901"
		if reverse {
			first, second = second, first
		}
		p.adbRun = func(_ context.Context, args ...string) (string, error) {
			if args[0] == "devices" {
				return "List of devices attached\n" + first + " device model:Test\n" + second + " device model:Test\n", nil
			}
			if !strings.Contains(args[len(args)-1], "ro.serialno") {
				t.Fatal(args)
			}
			return "Brand\nTest\n10\n29\narm64\n\n3: wlan0 inet 10.1.2.3/24 scope global\nhardware-id=ABC", nil
		}
		inv := p.ConnectedPhones()
		if len(inv.Devices) != 1 || inv.Devices[0].Serial != "ABC" || inv.Endpoint != "10.1.2.3:36901" {
			t.Fatal(inv)
		}
		p.ServiceShutdown()
	}
}
