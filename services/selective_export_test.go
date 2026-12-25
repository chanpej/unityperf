package services

import (
	"fmt"
	"path/filepath"
	"testing"
	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/upac"
)

func TestSelectiveUPACRoundTrip(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	p.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: 10}, nil))
	p.appendLogLocked("Warning", "测试\nPlayer.Update()", 0, false)
	p.screen.track.Shots = []screenshots.Shot{{TimeNS: 1, Epoch: 1, JPEG: []byte("shot")}}
	p.memoryEntries = []upac.MemoryEntry{{Source: "snap", Data: []byte("snapshot"), Thumbnail: []byte("thumb")}, {Source: "pss"}}
	value := 1.
	p.energy.track.Samples = []iosenergy.Sample{{PID: 1, TimeNS: 1, Values: [5]*float64{&value}}}
	p.gpu.track.Append(1, 1, []string{"Clocks / Second"}, []float64{5})
	replay := NewPerfService()
	defer replay.ServiceShutdown()
	dir := t.TempDir()
	for mask := 0; mask < 128; mask++ {
		want := ExportSelection{Frames: mask&1 != 0, Screens: mask&2 != 0, Snapshots: mask&4 != 0, PSS: mask&8 != 0, Energy: mask&16 != 0, Logs: mask&32 != 0, GPU: mask&64 != 0}
		path := filepath.Join(dir, fmt.Sprintf("%d.upac", mask))
		err := p.ExportCaptureSelected(path, want)
		if mask == 0 {
			if err == nil {
				t.Fatal("accepted empty selection")
			}
			continue
		}
		if err != nil {
			t.Fatal(mask, err)
		}
		if _, err = replay.ImportCapture(path); err != nil {
			t.Fatal(mask, err)
		}
		if got := replay.AvailableExportData(); got != want {
			t.Fatalf("%d: got %+v want %+v", mask, got, want)
		}
		logs := replay.PlayerLogs(0)
		if want.Logs && (len(logs) != 1 || logs[0] != p.PlayerLogs(0)[0]) || !want.Logs && len(logs) != 0 {
			t.Fatalf("%d: incorrect Unity logs: %v", mask, logs)
		}
		if want.Snapshots && (len(replay.memoryEntries[0].Thumbnail) > 0) != want.Screens {
			t.Fatalf("%d: snapshot thumbnail", mask)
		}
		if want.Screens && !want.Frames {
			strip := replay.ScreenFilmstrip(0, 0, 0)
			if strip.StandaloneCount != 1 || strip.Selected == nil {
				t.Fatal(mask, "missing screenshot preview")
			}
		}
	}
}
