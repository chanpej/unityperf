package services

import (
	"path/filepath"
	"reflect"
	"testing"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/upac"
)

func TestExportDecodedFramesWithoutRawStream(t *testing.T) {
	p := newTestService()
	frame := profileframe.New(protocol.FrameData{FrameIndex: 100, CPUTimeMs: 17}, []protocol.SampleNode{{Name: "PlayerLoop", TotalMs: 17}})
	p.session.AppendFrame(frame)
	path := filepath.Join(t.TempDir(), "decoded.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	replay := newTestService()
	if n, err := replay.ImportCapture(path); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if replay.FrameAt(0) != frame.Summary || !reflect.DeepEqual(must(replay.FrameHierarchy(0)), frame.MainThread) {
		t.Fatal("frame content changed")
	}
	if err := replay.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	saved, err := upac.LoadFile(path)
	if err != nil || len(saved.Frames) != 1 || len(saved.Notes) == 0 || len(saved.Raw) != 0 {
		t.Fatal(saved.Notes, err)
	}
}
