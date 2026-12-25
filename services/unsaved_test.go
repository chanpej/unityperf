package services

import (
	"path/filepath"
	"testing"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/upac"
)

func TestUnsavedFollowsRecordingAndExports(t *testing.T) {
	p := newTestService()
	expect := func(want bool, when string) {
		t.Helper()
		if got := p.Status().Unsaved; got != want {
			t.Fatalf("%s: unsaved = %v", when, got)
		}
	}
	record := func() {
		p.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: p.session.Total() + 1}, nil))
	}
	path := filepath.Join(t.TempDir(), "a.upac")
	all := ExportSelection{Frames: true, Screens: true, Snapshots: true, PSS: true, Energy: true, GPU: true, Logs: true}

	expect(false, "new session")
	record()
	expect(true, "after recording")
	if err := p.ExportCapture(filepath.Join(path, "missing", "a.upac")); err == nil {
		t.Fatal("export into a missing folder succeeded")
	}
	expect(true, "after a failed export")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	expect(false, "after exporting")
	record()
	expect(true, "after recording more")

	p.mu.Lock()
	p.screen.track.Shots = []screenshots.Shot{{Epoch: 1, TimeNS: 1, JPEG: []byte("x")}}
	p.memoryEntries = []upac.MemoryEntry{{Source: "pss"}}
	p.mu.Unlock()
	if err := p.ExportCaptureSelected(path, ExportSelection{Frames: true}); err != nil {
		t.Fatal(err)
	}
	expect(true, "after exporting only the frames")
	all.Snapshots = false // The dialog leaves out tracks without data.
	if _, err := p.ExportUPAC(path, all, false, "", ""); err != nil {
		t.Fatal(err)
	}
	expect(false, "after exporting everything")

	record()
	p.Clear()
	expect(false, "after clearing")
	if _, err := p.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	expect(false, "while replaying a file")
}
