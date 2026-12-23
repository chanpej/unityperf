package services

import (
	"bytes"
	"path/filepath"
	"testing"

	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

// These tests use the same raw and decoded callbacks as a live Unity 2022 session.
func TestRecordingIntervals(t *testing.T) {
	raw := unityprofiler.SampleProfilerCapture()
	roundTrip := func(t *testing.T, s *PerfService) *PerfService {
		t.Helper()
		path := filepath.Join(t.TempDir(), "recording.upac")
		selection := s.AvailableExportData()

		if err := s.ExportCaptureSelected(path, selection); err != nil {
			t.Fatal(err)
		}
		replay := NewPerfService()
		t.Cleanup(func() { _ = replay.ServiceShutdown() })
		if _, err := replay.ImportCapture(path); err != nil {
			t.Fatalf("saved successfully but failed to reopen: %v", err)
		}
		return replay
	}

	t.Run("Pause", func(t *testing.T) {
		s := NewPerfService()
		defer s.ServiceShutdown()
		s.captureRaw = true
		decoded := 0
		decoder := unityprofiler.NewDecoder(func(snap unityprofiler.FrameSnapshot) {
			decoded++
			s.onFrame(unityprofiler.ToMemoryFrame(snap))
		})
		feed := func(body []byte) {
			t.Helper()
			s.onRaw(body)
			if err := decoder.Feed(body); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range raw {
			feed(c)
		}
		if s.FrameCount() != 1 {
			t.Fatal("expected one initial frame")
		}
		s.SetRecording(false)
		// Continue the same main thread and sequence after the 10 ms boundary.
		first, err := unityprofiler.ParseChunk(raw[2])
		if err != nil {
			t.Fatal(err)
		}
		var w unityprofiler.RecordWriter
		const mainMarker = 100
		w.Begin(mainMarker, 10000000)
		w.End(mainMarker, 20000000)
		w.FrameBoundary(3, 20000000)
		feed(unityprofiler.EncodeChunk(first.Seq+1, first.ThreadID, w.Bytes()))
		if decoded != 2 || s.FrameCount() != 1 {
			t.Fatalf("decoded %d, displayed %d", decoded, s.FrameCount())
		}
		replay := roundTrip(t, s)
		if n := replay.FrameCount(); n != s.FrameCount() || !replay.Status().HasRaw {
			t.Fatalf("paused snapshot: displayed %d reloaded %d raw %v", s.FrameCount(), n, replay.Status().HasRaw)
		}
		s.SetRecording(true)
		w.Reset()
		w.Begin(mainMarker, 20000000)
		w.End(mainMarker, 30000000)
		w.FrameBoundary(4, 30000000)
		feed(unityprofiler.EncodeChunk(first.Seq+2, first.ThreadID, w.Bytes()))
		resumed := roundTrip(t, s)
		if resumed.FrameCount() != 2 || resumed.FrameAt(1).FrameIndex != 3 || resumed.Status().HasRaw {
			t.Fatalf("resume mixed in paused data: count=%d last=%d", resumed.FrameCount(), resumed.FrameAt(1).FrameIndex)
		}
	})

	t.Run("ClearMidChunk", func(t *testing.T) {
		s := NewPerfService()
		defer s.ServiceShutdown()
		decoder := unityprofiler.NewDecoder(func(f unityprofiler.FrameSnapshot) { s.onFrame(unityprofiler.ToMemoryFrame(f)) })
		feed := func(b []byte) {
			s.onRaw(b)
			if err := decoder.Feed(b); err != nil {
				t.Fatal(err)
			}
		}
		feed(raw[0])
		feed(raw[1])
		c, err := unityprofiler.ParseChunk(raw[2])
		if err != nil {
			t.Fatal(err)
		}
		feed(unityprofiler.EncodeChunk(c.Seq, c.ThreadID, c.Payload[:17]))
		s.mu.Lock()
		s.wantLive = true
		s.clearLocked()
		s.rawGap = true // A connected Player has a live decoder and a partial record.
		s.screen.epoch = 1
		s.mu.Unlock()
		feed(unityprofiler.EncodeChunk(c.Seq+1, c.ThreadID, c.Payload[17:]))
		r := roundTrip(t, s)
		if r.FrameCount() != 1 || len(must(r.FrameHierarchy(0))) == 0 || r.Status().HasRaw {
			t.Fatal("unreplayable cut")
		}
	})

	t.Run("HeaderOnly", func(t *testing.T) {
		s := NewPerfService()
		defer s.ServiceShutdown()
		s.captureRaw = true
		for _, c := range raw[:2] {
			s.onRaw(c)
		}
		s.memoryEntries = []upac.MemoryEntry{{Source: "pss", Target: "sample"}}
		replay := roundTrip(t, s)
		if !replay.AvailableExportData().PSS || replay.FrameCount() != 0 {
			t.Error("expected PSS with zero frames")
		}
	})

	t.Run("Thumbnail", func(t *testing.T) {
		s := NewPerfService()
		defer s.ServiceShutdown()
		image := []byte("preview")
		// Only archive transport is tested. Snapshot/thumbnail bytes are opaque.
		s.memoryEntries = []upac.MemoryEntry{{Source: "snap", Data: []byte("sample"), Thumbnail: image}}
		replay := roundTrip(t, s)
		if len(replay.memoryEntries) != 1 || !bytes.Equal(replay.memoryEntries[0].Thumbnail, image) {
			t.Error("missing thumbnail with all available options selected")
		}
	})
}
