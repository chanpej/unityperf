package services

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unityperf/internal/screenshots"
	"unityperf/internal/upac"
)

func TestMemoryThumbnailCapturesWithoutScreenRecording(t *testing.T) {
	p := newTestService()
	p.usbSerial = "test-phone"
	called := false
	image := p.captureMemoryThumbnail("", func(ctx context.Context, serial string) (screenshots.Shot, error) {
		called = true
		if serial != "test-phone" {
			t.Fatal(serial)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing timeout")
		}
		return screenshots.Shot{JPEG: []byte("fresh")}, nil
	})
	if !called || !bytes.Equal(image, []byte("fresh")) {
		t.Fatal("did not capture image")
	}
	if p.screen.cancel != nil || len(p.screen.track.Shots) != 0 {
		t.Fatal("one-shot capture changed screen recording")
	}
	if image = p.captureMemoryThumbnail("", func(context.Context, string) (screenshots.Shot, error) {
		return screenshots.Shot{}, errors.New("offline")
	}); image != nil {
		t.Fatal("failed capture returned image")
	}
}

func TestMemoryThumbnailPersistsAndRejectsStaleImages(t *testing.T) {
	p := newTestService()
	now := time.Now().UnixMilli()
	p.screen.track.Shots = []screenshots.Shot{{TimeNS: (now - 1000) * int64(time.Millisecond), JPEG: []byte("image")}}
	image := p.captureMemoryThumbnail("", func(context.Context, string) (screenshots.Shot, error) {
		t.Fatal("recent image was not reused")
		return screenshots.Shot{}, nil
	})
	if !bytes.Equal(image, []byte("image")) {
		t.Fatal("missing recent thumbnail")
	}
	if p.memoryThumbnailLocked(now+4000) != nil {
		t.Fatal("stale screenshot selected")
	}
	_, err := p.rememberMemory(p.memorySession(), "", MemorySample{Source: "pss", Target: "test", Thumbnail: image})
	if err != nil {
		t.Fatal(err)
	}
	p.screen.track = screenshots.Track{}
	library, err := p.MemorySnapshotLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(library.Records[0].Thumbnail, image) {
		t.Fatal("thumbnail depends on live screen track")
	}
	path := filepath.Join(t.TempDir(), "thumbnail.upac")
	if err = p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	f, err := upac.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.Memory[0].Thumbnail, image) {
		t.Fatal("archive lost thumbnail")
	}
}

func TestMemoryThumbnailUsesSnapshotTransport(t *testing.T) {
	const wifi = "192.168.2.40:42233"
	const both = wifi + " device\nUSB-A device"
	for _, tc := range []struct {
		name, devices, usb, playerSerial, host, want string
	}{
		{name: "USB and Wi-Fi without Player", devices: both, usb: "USB-A", want: "USB-A"},
		{name: "wireless only", devices: wifi + " device", want: wifi},
		{name: "single USB", devices: "USB-A device", want: "USB-A"},
		{name: "explicit Player beats other USB", playerSerial: "USB-B", want: "USB-B"},
		{name: "wireless Player with unrelated USB", devices: both, host: "192.168.2.40", want: wifi},
		{name: "multiple USB phones", devices: "USB-A device\nUSB-B device"},
		{name: "multiple wireless phones", devices: wifi + " device\n192.168.2.41:5555 device"},
		{name: "device changed during selection", devices: both, usb: "USB-C"},
		{name: "different Player IP", devices: "USB-A device", host: "192.168.2.99"},
		{name: "offline", devices: "USB-A offline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestService()
			defer p.ServiceShutdown()
			p.usbSerial, p.liveHost = tc.playerSerial, tc.host
			if tc.playerSerial == "" && tc.host == "" {
				p.screen.track.Shots = []screenshots.Shot{{TimeNS: time.Now().UnixNano(), JPEG: []byte("old phone")}}
			}
			var lists, shots, activity, memory int
			p.adbRun = func(_ context.Context, args ...string) (string, error) {
				switch strings.Join(args, " ") {
				case "devices -l":
					lists++
					return tc.devices, nil
				case "-d get-serialno":
					if tc.usb == "" {
						return "", errors.New("no unique USB")
					}
					return tc.usb + "\r\n", nil
				}
				if len(args) == 4 && args[3] == phoneProbe {
					return strings.Repeat("\n", 6) + "9: wlan0 inet 192.168.2.40/24", nil
				}
				if tc.want == "" || args[0] != "-s" || args[1] != tc.want {
					t.Fatalf("unexpected device for %v", args)
				}
				switch strings.Join(args[2:], " ") {
				case "shell dumpsys activity top":
					activity++
					return "ACTIVITY com.example.game/.Activity a1 pid=42", nil
				case "shell dumpsys meminfo 42":
					memory++
					return "App Summary\n  Native Heap: 42\nTOTAL PSS: 42", nil
				}
				t.Fatalf("unexpected command %v", args)
				return "", nil
			}
			sample, err := p.captureAndroidMemory(func(_ context.Context, serial string) (screenshots.Shot, error) {
				shots++
				if activity != 1 || serial != tc.want {
					t.Fatalf("screenshot before selecting target or wrong device %q", serial)
				}
				return screenshots.Shot{JPEG: []byte("shot-" + serial)}, nil
			})
			if tc.want == "" {
				if err == nil || shots != 0 || activity != 0 || memory != 0 {
					t.Fatalf("ambiguous target was used: %d screenshots, err %v", shots, err)
				}
				return
			}
			if err != nil || shots != 1 || activity != 1 || memory != 1 || lists > 1 ||
				string(sample.Thumbnail) != "shot-"+tc.want {
				t.Fatalf("sample %+v, error %v, lists %d, shots %d", sample, err, lists, shots)
			}
			library, err := p.MemorySnapshotLibrary()
			if err != nil || len(library.Records) != 1 || !bytes.Equal(library.Records[0].Thumbnail, sample.Thumbnail) {
				t.Fatalf("snapshot lost selected image: %+v %v", library, err)
			}
		})
	}
}

func TestStandaloneMemoryThumbnailFailureDoesNotUsePreviousPhone(t *testing.T) {
	p := newTestService()
	defer p.ServiceShutdown()
	p.screen.track.Shots = []screenshots.Shot{{TimeNS: time.Now().UnixNano(), JPEG: []byte("old phone")}}
	image := p.captureMemoryThumbnail("new-phone", func(context.Context, string) (screenshots.Shot, error) {
		return screenshots.Shot{}, errors.New("screen unavailable")
	})
	if _, err := p.rememberMemory(p.memorySession(), "", MemorySample{Source: "pss", Thumbnail: image}); err != nil {
		t.Fatal(err)
	}
	library, err := p.MemorySnapshotLibrary()
	if err != nil || len(library.Records) != 1 || library.Records[0].Thumbnail != nil {
		t.Fatalf("failed capture showed a different phone's image: %+v %v", library, err)
	}
}
