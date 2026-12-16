package services

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

func TestEnergyCaptureReplayAndClear(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	value := 0.08137
	f := profileframe.New(protocol.FrameData{FrameIndex: 42}, nil)
	f.ClockEpoch = 1
	f.PlayerStartNS = 100
	f.PlayerEndNS = 100000100
	p.session.AppendFrame(f)
	p.energy.track = iosenergy.Track{Offsets: map[int]int64{1: 100}, Samples: []iosenergy.Sample{{TimeNS: 200, PID: 7, Name: "WeChat", Values: [5]*float64{&value}}, {TimeNS: 100000200, PID: 7, Name: "WeChat", Values: [5]*float64{&value}}}}
	before := p.EnergyWindow(0, 1)
	path := filepath.Join(t.TempDir(), "energy.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	p.Clear()
	if p.EnergyWindow(0, 1).Samples != 0 {
		t.Fatal("clear retained samples")
	}
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	after := p.EnergyWindow(0, 1)
	if !reflect.DeepEqual(before.Bins, after.Bins) || after.Bins[0].CoveredMs != 100 || *after.Bins[0].Values[0] != value {
		t.Fatalf("incorrect replay %+v", after)
	}
}
func TestLiveIPhoneEnergy(t *testing.T) {
	if os.Getenv("UNITYPERF_TEST_IPHONE") == "" {
		t.Skip("needs a trusted USB iPhone with WeChat running")
	}
	p := NewPerfService()
	defer p.ServiceShutdown()
	processes, err := p.IPhoneProcesses()
	if err != nil {
		t.Fatal(err)
	}
	target := ""
	for _, proc := range processes {
		if proc.Bundle == "com.tencent.xin" {
			target = strconv.Itoa(proc.PID)
			break
		}
	}
	if target == "" {
		t.Fatal("WeChat missing from process list")
	}
	t.Logf("listed %d processes; selected PID %s", len(processes), target)
	if err := p.SetEnergyCapture(true, target); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(25 * time.Second)
	for p.EnergyWindow(0, 0).Samples < 8 && time.Now().Before(end) {
		time.Sleep(150 * time.Millisecond)
	}
	p.SetRecording(false)
	v := p.EnergyWindow(0, 0)
	if !v.SampleAxis || len(v.Bins) != 300 || v.Bins[299].Values[0] == nil {
		t.Fatal("missing standalone curve")
	}
	if v.Samples < 8 {
		t.Fatalf("samples=%d", v.Samples)
	}
	path := filepath.Join(t.TempDir(), "live.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	replay := p.EnergyWindow(0, 0)
	if replay.Samples != v.Samples || !reflect.DeepEqual(replay.Latest, v.Latest) {
		t.Fatal("live sample round trip failed")
	}
	t.Logf("%s PID %d: %d real samples round-tripped", v.Latest.Name, v.Latest.PID, v.Samples)
}

func TestStandaloneEnergyHistory(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	early, late := 4., 9.
	p.energy.track.Samples = []iosenergy.Sample{{TimeNS: 1, Values: [5]*float64{&early}}, {TimeNS: int64(time.Minute) + 1, Values: [5]*float64{&late}}}
	first := p.EnergyHistoryWindow(0, 0, 0)
	live := p.EnergyWindow(0, 0)
	if first.WindowStartMS != 0 || first.Bins[0].Values[0] == nil || *first.Bins[0].Values[0] != early || live.Bins[299].Values[0] == nil || *live.Bins[299].Values[0] != late {
		t.Fatal("history navigation lost first or latest sample")
	}
	middle := p.EnergyHistoryWindow(0, 0, 15000)
	for _, bin := range middle.Bins {
		if bin.Values[0] != nil {
			t.Fatal("gap filled with sample")
		}
	}
}

func TestAndroidEnergyReplay(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	watts, current, volts := 0.554226, 142., 3.903
	p.energy.track.Samples = []iosenergy.Sample{{Source: "android-battery", TimeNS: 1000000000, Name: "整机电池", Device: "test-android", Values: [5]*float64{&watts, &current, &volts}}}
	path := filepath.Join(t.TempDir(), "android.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	p.Clear()
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	v := p.EnergyWindow(0, 0)
	if v.Source != "android-battery" || v.Latest.PID != 0 || *v.Latest.Values[0] != watts || *v.Latest.Values[1] != current || *v.Latest.Values[2] != volts {
		t.Fatalf("source or units lost: %+v", v)
	}
}
func TestLiveAndroidEnergyService(t *testing.T) {
	serial := os.Getenv("UNITYPERF_TEST_ANDROID_POWER")
	if serial == "" {
		t.Skip("requires trusted Android device")
	}
	p := NewPerfService()
	defer p.ServiceShutdown()
	if err := p.SetEnergyCapture(true, "android:"+serial); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(35 * time.Second)
	for p.EnergyWindow(0, 0).Samples < 4 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	p.SetRecording(false)
	v := p.EnergyWindow(0, 0)
	if v.Samples < 4 {
		t.Fatalf("no samples: %s", v.Status)
	}
	path := filepath.Join(t.TempDir(), "android-live.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	loaded := p.EnergyWindow(0, 0)
	if !reflect.DeepEqual(loaded.Latest, v.Latest) || loaded.Source != "android-battery" {
		t.Fatal("live Android archive mismatch")
	}
	t.Logf("%d Android samples, %.4f W %.1f mA %.3f V round-tripped", v.Samples, *v.Latest.Values[0], *v.Latest.Values[1], *v.Latest.Values[2])
}
