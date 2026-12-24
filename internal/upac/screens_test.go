package upac

import (
	"bytes"
	"testing"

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
