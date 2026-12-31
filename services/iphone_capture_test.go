package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unityperf/internal/iosdevice"
	"unityperf/internal/iosusb/iosusbtest"
	"unityperf/internal/screenshots"
	"unityperf/internal/unityprofiler"
)

// connectedIPhone profiles a simulated game with an Android phone also plugged
// in, which must never be the one that is measured.
func connectedIPhone(t *testing.T, capture iphoneCapture) *PerfService {
	t.Helper()
	p, server := iphoneService(t)
	p.iphones.capture = &capture
	p.adbRun = func(context.Context, ...string) (string, error) {
		t.Error("asked ADB")
		return "", errors.New("no")
	}
	_, address := startPlayer(t)
	server.Forward(unityprofiler.PlayerPortMin, address)
	if _, err := p.ConnectIPhone(""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "no frames arrived", func() bool { return p.Status().Retained > 5 })
	return p
}

func TestIPhoneScreen(t *testing.T) {
	calls := 0
	p := connectedIPhone(t, iphoneCapture{screen: func(ctx context.Context, serial string, consume func(screenshots.Shot) bool) error {
		if calls++; serial != iosusbtest.Serial {
			t.Errorf("serial %q", serial)
		}
		for {
			if !consume(screenshots.Shot{TimeNS: time.Now().UnixNano(), JPEG: []byte("jpeg")}) {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}})
	if err := p.StartWirelessScreenCapture("192.168.1.9"); !errors.Is(err, errIPhoneWireless) {
		t.Fatal(err)
	}
	if err := p.SetScreenCapture(true); err != nil {
		t.Fatal(err)
	}
	strip := func() ScreenFilmstrip { n := p.FrameCount(); return p.ScreenFilmstrip(0, n, n-1) }
	eventually(t, "no aligned pictures", func() bool {
		s := strip()
		return len(s.Thumbnails) > 0 && s.Selected != nil && s.Mode == screenModeIPhone
	})
	p.SetRecording(false)
	time.Sleep(50 * time.Millisecond)
	count := p.recordedData().screens
	time.Sleep(100 * time.Millisecond)
	if p.recordedData().screens != count {
		t.Fatal("pictures arrive while paused")
	}
	p.SetRecording(true)
	eventually(t, "not resumed", func() bool { return p.recordedData().screens > count })
	if err := p.SetScreenCapture(false); err != nil || strip().Enabled {
		t.Fatal("not stopped")
	}
}

func TestIPhoneScreenProblemIsShown(t *testing.T) {
	p := connectedIPhone(t, iphoneCapture{screen: func(context.Context, string, func(screenshots.Shot) bool) error {
		return errors.New("请打开开发者模式")
	}})
	if err := p.SetScreenCapture(true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "problem not shown", func() bool {
		s := p.ScreenFilmstrip(0, 1, 0)
		return !s.Enabled && strings.Contains(s.Error, "开发者模式")
	})
}

func TestIPhoneGPU(t *testing.T) {
	p := connectedIPhone(t, iphoneCapture{gpu: func(ctx context.Context, serial string, consume func([]string, []float64) bool) error {
		for ctx.Err() == nil {
			consume([]string{"GPU % Utilization"}, []float64{42})
			time.Sleep(10 * time.Millisecond)
		}
		return ctx.Err()
	}})
	devices, err := p.GPUCounterDevices()
	if err != nil || len(devices) != 1 || devices[0].Serial != iosusbtest.Serial || len(p.GPUCounterPresets()) != 1 {
		t.Fatalf("%+v, %v", devices, err)
	}
	// The interface may still remember a preset of another phone.
	if err := p.SetGPUCounterCapture(true, devices[0].Serial, "shader"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "no samples on the frames", func() bool {
		view := p.GPUCounterWindow(0, p.FrameCount(), -1, []string{"GPU % Utilization"})
		if view.SampleAxis || len(view.Series) != 1 || view.GPU != "Apple A15 GPU" || view.Status != "采集中" {
			return false
		}
		for _, value := range view.Series[0].Values {
			if value != nil && *value == 42 {
				return true
			}
		}
		return false
	})
}

func TestIPhoneMemory(t *testing.T) {
	var failure error
	p := connectedIPhone(t, iphoneCapture{memory: func(_ context.Context, serial, name string) (iosdevice.Footprint, error) {
		if serial != iosusbtest.Serial || name != "unityperfSim" {
			t.Errorf("asked for %q on %q", name, serial)
		}
		return iosdevice.Footprint{PID: 41, Name: "Sim", Bundle: "com.example.sim", Bytes: 700 << 20}, failure
	}})
	sample, err := p.CaptureAndroidMemory()
	if err != nil || sample.Target != "iPhone · com.example.sim PID 41" || len(sample.Rows) != 1 || sample.Rows[0].Bytes != 700<<20 {
		t.Fatalf("%+v, %v", sample, err)
	}
	if library, err := p.MemorySnapshotLibrary(); err != nil || len(library.Records) != 1 {
		t.Fatalf("%+v, %v", library, err)
	}
	failure = errors.New("无法确定游戏进程")
	if _, err := p.CaptureAndroidMemory(); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestIPhoneModel(t *testing.T) {
	for identifier, want := range map[string][2]string{"iPhone12,1": {"iPhone 11", "Apple A13"}, "iPhone99,1": {"iPhone99,1", ""}, "": {"", ""}} {
		if name, chip := iphoneModel(identifier); name != want[0] || chip != want[1] {
			t.Errorf("%s: %q %q", identifier, name, chip)
		}
	}
}

func TestFailedSnapshotIsKept(t *testing.T) {
	p := newTestService()
	p.spoolDir = t.TempDir()
	note := p.keepFailedSnapshot([]byte("raw"))
	data, err := os.ReadFile(filepath.Join(p.spoolDir, "unityperf-failed-snapshot.bin"))
	if err != nil || string(data) != "raw" || !strings.Contains(note, p.spoolDir) {
		t.Fatalf("%q, %v", note, err)
	}
}
