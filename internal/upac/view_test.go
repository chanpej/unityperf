package upac

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"unityperf/internal/gpucounters"
	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
)

func viewSample() File {
	zero, value := 0.0, 2.5
	var file File
	file.SessionID, file.Notes = "session", []string{"note"}
	file.Handshake.DeviceName, file.Phone = "phone", &PhoneInfo{Model: "PXY", GPU: "Mali"}
	for i := range 50 {
		frame := profileframe.New(protocol.FrameData{FrameIndex: uint64(i + 1), CPUTimeMs: float32(i) / 3, MemoryCounterMask: 5},
			[]protocol.SampleNode{{Name: "PlayerLoop", TotalMs: float32(i)}})
		frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch = int64(i)*10+1, int64(i)*10+9, 1
		file.Frames = append(file.Frames, frame)
	}
	file.Screen = screenshots.Track{Offsets: map[int]int64{1: 7}, Shots: []screenshots.Shot{
		{Epoch: 1, TimeNS: 10, CaptureMs: 3, JPEG: []byte("first")}, {Epoch: 1, TimeNS: 20, Streamed: true, JPEG: []byte("second")}}}
	file.Memory = []MemoryEntry{{Time: 1, Source: "snap", Target: "game", Data: bytes.Repeat([]byte("heap"), 1000), Thumbnail: []byte("t")}, {Time: 2, Source: "pss", Target: "game"}}
	file.Energy = iosenergy.Track{Offsets: map[int]int64{1: 3}, Samples: []iosenergy.Sample{{TimeNS: 5, Seconds: 1, PID: 1, Values: [5]*float64{&zero, nil, &value}}}}
	file.GPU = gpucounters.Track{Metrics: []string{"a", "b"}, Samples: []gpucounters.Sample{{TimeNS: 1, Segment: 1, Values: []*float64{&zero, nil}}}}
	file.Logs = LogTrack{Dropped: 2, Entries: []UnityLog{{ID: 1, ReceivedAt: 5, Level: "Error", Text: "boom"}}}
	return file
}

func TestViewKeepsEveryTrack(t *testing.T) {
	dir := t.TempDir()
	// Through an archive first, so both sides have been decoded once.
	archive, view := filepath.Join(dir, "a.upac"), filepath.Join(dir, "a.upac.view")
	if err := SaveFile(archive, viewSample()); err != nil {
		t.Fatal(err)
	}
	want, err := OpenFile(archive, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := ViewSource{Size: 123, ModTime: 456, Program: [16]byte{'1'}}
	for range 2 { // The second time replaces an existing view.
		if err := SaveView(view, want, source); err != nil {
			t.Fatal(err)
		}
	}
	if saved, err := ReadViewSource(view); err != nil || saved != source {
		t.Fatalf("source = %+v, %v", saved, err)
	}
	calls := 0
	got, err := OpenFile(view, func(done, total int) { calls++ })
	if err != nil || calls != 1 {
		t.Fatalf("open: %v, %d progress calls", err, calls)
	}
	if len(got.Frames) != len(want.Frames) {
		t.Fatalf("%d frames, want %d", len(got.Frames), len(want.Frames))
	}
	for i := range want.Frames {
		a, errA := want.Frames[i].Load()
		b, errB := got.Frames[i].Load()
		if errA != nil || errB != nil || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(got.Frames[i].Summary, want.Frames[i].Summary) || got.Frames[i].PlayerEndNS != want.Frames[i].PlayerEndNS {
			t.Fatalf("frame %d differs: %v %v", i, errA, errB)
		}
	}
	for i, shot := range got.Screen.Shots {
		image, err := shot.Image()
		if err != nil || len(shot.JPEG) != 0 || !bytes.Equal(image, want.Screen.Shots[i].JPEG) {
			t.Fatalf("shot %d: %q, %v", i, image, err)
		}
		shot.Load, shot.JPEG = nil, image
		got.Screen.Shots[i] = shot
	}
	for i, entry := range got.Memory {
		data, err := entry.Snapshot()
		if err != nil || len(entry.Data) != 0 || !bytes.Equal(data, want.Memory[i].Data) {
			t.Fatalf("snapshot %d: %d bytes, %v", i, len(data), err)
		}
		if entry.Load, entry.Data = nil, nil; len(data) > 0 {
			entry.Data = data
		}
		got.Memory[i] = entry
	}
	got.Frames, want.Frames, want.Raw = nil, nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Fatal("tracks differ")
	}
}

func TestViewCanBeSavedAsArchive(t *testing.T) {
	dir := t.TempDir()
	view, archive := filepath.Join(dir, "a.view"), filepath.Join(dir, "a.upac")
	if err := SaveView(view, viewSample(), ViewSource{}); err != nil {
		t.Fatal(err)
	}
	opened, err := OpenFile(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveFile(archive, opened); err != nil {
		t.Fatal(err)
	}
	copied, err := LoadFile(archive)
	if err != nil || len(copied.Frames) != 50 || string(copied.Screen.Shots[1].JPEG) != "second" || len(copied.Memory[0].Data) != 4000 {
		t.Fatalf("copy lost data: %v", err)
	}
}

func TestDamagedViewIsRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.view")
	if err := SaveView(path, viewSample(), ViewSource{}); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	flip := func(at int) []byte {
		data := bytes.Clone(good)
		data[at] ^= 0xff
		return data
	}
	for name, data := range map[string][]byte{"truncated": good[:len(good)-1], "header only": good[:20], "version": flip(4), "index": flip(len(good) - 5)} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenFile(path, nil); err == nil {
			t.Errorf("%s view was accepted", name)
		}
	}
	// Damage in a record is found when that record is read.
	if err := os.WriteFile(path, flip(viewHeaderSize+3), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenFile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Frames[0].Load(); err == nil {
		t.Error("a damaged frame was accepted")
	}
	if _, err := file.Frames[1].Load(); err != nil {
		t.Error(err)
	}
	if err := SaveView(path, File{Raw: [][]byte{{1}}}, ViewSource{}); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("raw stream: %v", err)
	}
}
