package services

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

func TestReturnToLiveFromExample(t *testing.T) {
	for _, listening := range []bool{false, true} {
		s := newTestService()
		t.Cleanup(func() { _ = s.ServiceShutdown() })
		if listening {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.startAutoconnect(listener); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.OpenExample(); err != nil {
			t.Fatal(err)
		}
		s.ReturnToLive()
		st := s.Status()
		if st.SourceFile != "" || st.Retained != 0 || st.TotalFrames != 0 || st.HasRaw || st.Device != (protocol.Handshake{}) ||
			st.Connected || !st.Recording || st.Reconnecting != listening || s.captureRaw != listening {
			t.Fatalf("listening=%t, unexpected status after example: %+v", listening, st)
		}
	}
}

func TestReturnToLiveResumesExistingPlayer(t *testing.T) {
	player := unityprofiler.NewPlayer()
	port, err := player.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer player.Stop()
	s := newTestService()
	defer s.ServiceShutdown()
	if _, err := s.Connect("127.0.0.1", port); err != nil {
		t.Fatal(err)
	}
	const archived = 999999
	path := filepath.Join(t.TempDir(), "saved.upac")
	file := upac.File{
		Frames: []profileframe.Frame{profileframe.New(protocol.FrameData{FrameIndex: archived}, nil)},
		Phone:  &upac.PhoneInfo{Model: "archive phone"},
		Memory: []upac.MemoryEntry{{Source: "pss"}},
	}
	if _, err := s.finishImport(path, file); err != nil {
		t.Fatal(err)
	}
	if err := s.ExportCapture(path); err != nil {
		t.Fatal(err)
	}
	if s.Status().Recording || s.FrameAt(0).FrameIndex != archived {
		t.Fatal("expected a paused replay")
	}
	s.ReturnToLive()
	deadline := time.Now().Add(3 * time.Second)
	for s.FrameCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if st := s.Status(); !st.Connected || !st.Recording || st.SourceFile != "" || st.Retained < 2 || s.FrameAt(0).FrameIndex == archived {
		t.Fatalf("expected fresh frames from the same Player: %+v", st)
	}
	if s.capturePhone != nil || len(s.memoryEntries) != 0 {
		t.Fatal("archive metadata leaked into the live recording")
	}
	first := s.FrameAt(0)
	s.SetRecording(false)
	s.ReturnToLive()
	if s.Status().Recording || s.FrameAt(0).FrameIndex != first.FrameIndex {
		t.Fatal("duplicate return cleared or resumed an unrelated live session")
	}
	if n, err := s.ImportCapture(path); err != nil || n != 1 || s.FrameAt(0).FrameIndex != archived {
		t.Fatalf("original file could not be reopened: %d frames, %v", n, err)
	}
}
