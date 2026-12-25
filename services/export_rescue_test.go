package services

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"unityperf/internal/collector"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

var everything = ExportSelection{Frames: true, Screens: true, Snapshots: true, PSS: true, Energy: true, GPU: true, Logs: true}

func TestExportLeavesOutOnlyWhatCannotBeSaved(t *testing.T) {
	p := newTestService()
	for i := range 5 {
		p.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: uint64(i + 1)}, []protocol.SampleNode{{Name: "Update"}}))
	}
	p.screen.track.Shots = []screenshots.Shot{{Epoch: 1, TimeNS: 1, JPEG: []byte("x")}}
	p.memoryEntries = []upac.MemoryEntry{{Source: "pss", Target: "good"}, {Source: "pss", Target: "bad" + strings.Repeat("x", 64<<20)}}
	p.playerLogs.track.Entries = []upac.UnityLog{{ID: 1, ReceivedAt: 1, Level: "Log", Text: "good"}, {Text: "no cursor"}}
	path := filepath.Join(t.TempDir(), "a.upac")
	result, err := p.ExportUPAC(path, everything, false, "", "")
	if err != nil || len(result.Paths) != 1 || result.Paths[0] != path || len(result.Warnings) != 2 {
		t.Fatalf("%d warnings, %v", len(result.Warnings), err)
	}
	if text := strings.Join(result.Warnings, "\n"); !strings.Contains(text, "内存记录") || !strings.Contains(text, "1 条 Unity 日志") {
		t.Fatalf("%.300s", text)
	}
	saved, err := upac.LoadFile(path)
	if err != nil || len(saved.Frames) != 5 || len(saved.Screen.Shots) != 1 || len(saved.Memory) != 1 || len(saved.Logs.Entries) != 1 {
		t.Fatalf("%+v, %v", saved, err)
	}
	if err := p.ExportCapture(filepath.Join(filepath.Dir(path), "b.upac")); err == nil || !strings.Contains(err.Error(), "已保存到") {
		t.Fatal("the explicit-path export hides missing data:", err)
	}
}

func TestExportFallsBackToDecodedFrames(t *testing.T) {
	raw := unityprofiler.ExampleRecording()
	frames, err := unityprofiler.ReplayFrames(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := newTestService()
	p.session.ReplaceFrames(frames)
	// A repeated metadata chunk still decodes but breaks the archive's rules.
	p.session.SetRaw(slices.Insert(slices.Clone(raw), 2, raw[1]))
	path := filepath.Join(t.TempDir(), "a.upac")
	result, err := p.ExportUPAC(path, everything, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := upac.LoadFile(path)
	if err != nil || len(saved.Raw) != 0 || len(saved.Frames) != len(frames) || len(saved.Notes) == 0 {
		t.Fatalf("%d raw, %d frames, %v, %v", len(saved.Raw), len(saved.Frames), result.Warnings, err)
	}
}

func TestExportMovesToRescueFolder(t *testing.T) {
	p := newTestService()
	p.rescueDir = filepath.Join(t.TempDir(), "rescue")
	p.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: 1}, nil))
	missing := filepath.Join(t.TempDir(), "unplugged", "a.upac")
	for i, want := range []string{"a.upac", "a (1).upac"} {
		result, err := p.ExportUPAC(missing, everything, false, "", "")
		if err != nil || len(result.Paths) != 1 || filepath.Base(result.Paths[0]) != want || filepath.Dir(result.Paths[0]) != p.rescueDir || len(result.Warnings) != 1 {
			t.Fatalf("%d: %+v, %v", i, result, err)
		}
		if saved, err := upac.LoadFile(result.Paths[0]); err != nil || len(saved.Frames) != 1 {
			t.Fatal(err)
		}
	}
	p.rescueDir = filepath.Join(os.DevNull, "none")
	if _, err := p.ExportUPAC(missing, everything, false, "", ""); err == nil || !strings.Contains(err.Error(), "录制仍保留") {
		t.Fatal(err)
	}
	if !p.Status().Unsaved {
		t.Fatal("a failed export counts as saved")
	}
}

func recordFrames(p *PerfService, count int) {
	for i := range count {
		frame := profileframe.New(protocol.FrameData{FrameIndex: uint64(i)}, []protocol.SampleNode{{Name: "PlayerLoop", Calls: uint32(i)}})
		frame.Timeline = &profileframe.Timeline{}
		frame.Timeline.SetThread(7, "Worker", 0, []protocol.SampleNode{{Name: "Job", Calls: uint32(i)}})
		p.session.AppendFrame(frame)
	}
}

func waitSealed(t *testing.T, p *PerfService) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		pending := false
		for _, frame := range p.session.RangeFrames(0, max(0, p.session.Len()-collector.LoadedFrames)) {
			pending = pending || frame.Detail == nil
		}
		if !pending {
			return
		}
	}
	t.Fatal("old frames stay in memory")
}

func TestRecordingMovesOldFramesToDisk(t *testing.T) {
	const count = 1000
	p := newTestService()
	p.spoolDir = t.TempDir()
	p.session.SetSpool(p.newFrameSpool(), p.spoolFailed)
	recordFrames(p, count)
	waitSealed(t, p)
	if frame, _ := p.session.FrameAt(count - collector.LoadedFrames); frame.Detail != nil {
		t.Fatal("recent frames can still change and must stay in memory")
	}
	check := func(p *PerfService, when string) {
		t.Helper()
		for _, i := range []int{0, 1, 500, count - collector.LoadedFrames - 1, count - 1} {
			threads := must(p.FrameTimeline(i, uint64(i)))
			if len(threads) != 2 || threads[0].Samples[0].Calls != uint32(i) || threads[1].Samples[0].Calls != uint32(i) {
				t.Fatalf("%s: frame %d changed: %+v", when, i, threads)
			}
		}
	}
	check(p, "recording")
	if profile := must(p.FrameHeavyProfile(0, count-1)); profile.FrameCount != count || profile.Threads[0].Roots[0].Calls != count*(count-1)/2+1 {
		t.Fatalf("hotspots miss frames: %+v", profile.Threads[0].Roots[0])
	}
	path := filepath.Join(t.TempDir(), "a.upac")
	if err := p.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	replay := newTestService()
	if n, err := replay.ImportCapture(path); err != nil || n != count {
		t.Fatal(n, err)
	}
	check(replay, "reopened archive")

	// Results of the previous recording must not reach the next one.
	for range 5 {
		recordFrames(p, count)
		p.Clear()
		recordFrames(p, 300)
		waitSealed(t, p)
		for i, frame := range p.session.RangeFrames(0, 300) {
			loaded, err := frame.Load()
			if err != nil || frame.Summary.FrameIndex != uint64(i) || loaded.MainThread[0].Calls != uint32(i) {
				t.Fatalf("frame %d belongs to another recording: %v", i, err)
			}
		}
		p.Clear()
	}
}

type brokenSpool struct{}

func (brokenSpool) Store(profileframe.Frame) (profileframe.Detail, error) {
	return nil, errors.New("disk full")
}

func TestRecordingStaysInMemoryWithoutDisk(t *testing.T) {
	p := newTestService()
	failures := make(chan error, 8)
	p.session.SetSpool(brokenSpool{}, func(err error) { failures <- err })
	recordFrames(p, 600)
	if err := <-failures; err.Error() != "disk full" {
		t.Fatal(err)
	}
	for i, frame := range p.session.RangeFrames(0, 600) {
		if frame.Detail != nil || frame.MainThread[0].Calls != uint32(i) {
			t.Fatalf("frame %d was lost", i)
		}
	}
}

func TestReplayMovesOldFramesToDisk(t *testing.T) {
	raw := unityprofiler.ExampleRecording()
	raw = append(slices.Clone(raw), raw...) // Two connections, 480 frames.
	want, err := unityprofiler.ReplayFrames(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{t.TempDir(), filepath.Join(os.DevNull, "none")} {
		p := newTestService()
		p.spoolDir = dir
		got, err := p.replayFrames(raw, nil)
		if err != nil || len(got) != len(want) {
			t.Fatal(len(got), err)
		}
		if usable := dir != filepath.Join(os.DevNull, "none"); (got[0].Detail != nil) != usable {
			t.Fatalf("dir %q: first frame on disk = %v", dir, got[0].Detail != nil)
		}
		for i := range want {
			frame, err := got[i].Load()
			if err != nil || got[i].ClockEpoch != want[i].ClockEpoch || len(frame.MainThread) != len(want[i].MainThread) || len(frame.TimelineThreads()) != len(want[i].TimelineThreads()) {
				t.Fatalf("frame %d changed: %v", i, err)
			}
		}
	}
}
