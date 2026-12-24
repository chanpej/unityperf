package upac

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"time"

	"unityperf/internal/screenshots"
)

// Half an hour of screenshots exceeds the 96 MiB that older versions allowed.
func TestFullScreenTrackRoundTrip(t *testing.T) {
	track := screenshots.Track{Offsets: map[int]int64{1: 5}}
	for i := range screenshots.MaxShots {
		track.Append(screenshots.Shot{Epoch: 1, TimeNS: int64(i + 1), Streamed: true, JPEG: bytes.Repeat([]byte{byte(i)}, 14000)})
	}
	var out bytes.Buffer
	if err := Encode(&out, File{Screen: track}); err != nil {
		t.Fatal(err)
	}
	got, err := Decode(&out)
	if err != nil || len(got.Screen.Shots) != screenshots.MaxShots {
		t.Fatal(len(got.Screen.Shots), err)
	}
	for i, shot := range got.Screen.Shots {
		if shot.TimeNS != int64(i+1) || !bytes.Equal(shot.JPEG, track.Shots[i].JPEG) {
			t.Fatalf("shot %d changed", i)
		}
	}
}

func TestWriteScreensMatchesJSON(t *testing.T) {
	for _, track := range []screenshots.Track{
		{Shots: []screenshots.Shot{{Epoch: 1, TimeNS: 2, JPEG: []byte{0, 255, 62}}}},
		{Offsets: map[int]int64{2: -5, 1: 7}, Shots: []screenshots.Shot{{Epoch: 1, CaptureMs: 3}, {Epoch: 2, TimeNS: 9, Streamed: true, JPEG: []byte("abc")}}},
	} {
		want, err := json.Marshal(track)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := writeScreens(&got, track); err != nil || !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("got  %s\nwant %s\n%v", got.Bytes(), want, err)
		}
	}
}

func TestSpoolFilesDisappear(t *testing.T) {
	dir := t.TempDir()
	spool := NewFrameSpool(dir)
	detail, err := spool.Store(testFrame(3))
	if err != nil {
		t.Fatal(err)
	}
	if frame, err := detail.Load(); err != nil || frame.MainThread[0].Calls != 3 {
		t.Fatal(err)
	}
	spool, detail = nil, nil
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		runtime.GC()
		if left, _ := os.ReadDir(dir); len(left) == 0 {
			return
		}
	}
	t.Fatal("temporary files stay after the recording is gone")
}
