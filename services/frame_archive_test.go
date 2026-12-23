package services

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/upac"
)

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func saveTestFrames(t *testing.T, path string, count int) *PerfService {
	t.Helper()
	p := newTestService()
	for i := range count {
		frame := profileframe.New(protocol.FrameData{FrameIndex: uint64(100 + i), CPUTimeMs: 10}, []protocol.SampleNode{
			{Name: "PlayerLoop", TotalMs: 10, Calls: 1, Children: []protocol.SampleNode{{Name: "Update", TotalMs: float32(i), Calls: 1}}},
		})
		frame.PlayerStartNS, frame.PlayerEndNS = int64(i)*10e6, int64(i+1)*10e6
		frame.Timeline = &profileframe.Timeline{}
		frame.Timeline.SetThread(7, "Worker", frame.PlayerStartNS+1e6, []protocol.SampleNode{{Name: "Job", TotalMs: 2, Calls: 3}})
		p.session.AppendFrame(frame)
	}
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	return p
}

// Every view must be identical whether frames are in memory or read on demand.
func TestReplayFromDiskMatchesMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decoded.upac")
	live := saveTestFrames(t, path, 80)
	replay := newTestService()
	if n, err := replay.ImportCapture(path); err != nil || n != 80 {
		t.Fatal(n, err)
	}
	if frame, _ := replay.session.FrameAt(3); frame.Detail == nil || frame.MainThread != nil || frame.Timeline != nil {
		t.Fatal("sample trees were kept in memory")
	}
	if !reflect.DeepEqual(replay.Frames(0, 80), live.Frames(0, 80)) || replay.Stats() != live.Stats() {
		t.Fatal("summaries changed")
	}
	for i := range 80 {
		id := uint64(100 + i)
		if !reflect.DeepEqual(must(replay.FrameHierarchy(i)), must(live.FrameHierarchy(i))) ||
			!reflect.DeepEqual(must(replay.FrameTimeline(i, id)), must(live.FrameTimeline(i, id))) ||
			!reflect.DeepEqual(must(replay.FrameTimelineContext(i, id)), must(live.FrameTimelineContext(i, id))) {
			t.Fatalf("frame %d changed", i)
		}
	}
	if !reflect.DeepEqual(must(replay.FrameHeavyProfile(0, 79)), must(live.FrameHeavyProfile(0, 79))) {
		t.Fatal("hotspots changed")
	}
}

// The source file may disappear or be replaced by an export while it is open.
func TestReplaySurvivesReplacedSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "decoded.upac")
	live := saveTestFrames(t, path, 40)
	replay := newTestService()
	if _, err := replay.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	if err := replay.ExportCapture(path); err != nil {
		t.Fatal("cannot export over the open source:", err)
	}
	if !reflect.DeepEqual(must(replay.FrameHierarchy(1)), must(live.FrameHierarchy(1))) {
		t.Fatal("frame changed after replacing the source")
	}
	if _, err := replay.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal("open archive cannot be deleted:", err)
	}
	copied := filepath.Join(dir, "copy.upac")
	if err := replay.ExportCapture(copied); err != nil {
		t.Fatal(err)
	}
	saved, err := upac.LoadFile(copied)
	if err != nil || len(saved.Frames) != 40 {
		t.Fatal(len(saved.Frames), err)
	}
	if !reflect.DeepEqual(saved.Frames[39].MainThread, must(live.FrameHierarchy(39))) {
		t.Fatal("copied frame changed")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".upac-*")); len(left) != 0 {
		t.Fatal("temporary files left behind:", left)
	}
}

func TestReplayReportsModifiedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decoded.upac")
	saveTestFrames(t, path, 5)
	replay := newTestService()
	if _, err := replay.ImportCapture(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := replay.FrameHierarchy(4); err == nil || !strings.Contains(err.Error(), "第 104 帧") {
		t.Fatal(err)
	}
	if _, err := replay.FrameTimelineContext(4, 104); err == nil {
		t.Fatal("timeline ignored a missing frame")
	}
	if _, err := replay.FrameHeavyProfile(0, 4); err == nil {
		t.Fatal("hotspots ignored a missing frame")
	}
	if err := replay.ExportCapture(filepath.Join(filepath.Dir(path), "copy.upac")); err == nil {
		t.Fatal("export ignored a missing frame")
	}
}
