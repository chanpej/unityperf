package upac

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

func TestDecodedFramesRoundTrip(t *testing.T) {
	frame := profileframe.New(protocol.FrameData{FrameIndex: 974, CPUTimeMs: 20}, []protocol.SampleNode{
		{Name: "PlayerLoop", TotalMs: 20, Children: []protocol.SampleNode{{Name: "Update", SelfMs: 3, Callstack: []string{"Game.Update"}}}},
	})
	frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch = 1000000, 21000000, 2
	frame.Timeline = &profileframe.Timeline{}
	frame.Timeline.SetThread(42, "Worker", 2000000, []protocol.SampleNode{{Name: "Job", TotalMs: 2}})
	file := File{Frames: []profileframe.Frame{frame}, Notes: []string{"raw stream unavailable"}, Memory: []MemoryEntry{{Source: "pss", Target: "test"}}}
	var b bytes.Buffer
	if err := Encode(&b, file); err != nil {
		t.Fatal(err)
	}
	if version := binary.LittleEndian.Uint16(b.Bytes()[4:6]); version != framesVersion {
		t.Fatal(version)
	}
	got, err := Decode(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Frames) != 1 || !reflect.DeepEqual(got.Frames[0].Summary, frame.Summary) ||
		!reflect.DeepEqual(got.Frames[0].TimelineThreads(), frame.TimelineThreads()) ||
		!reflect.DeepEqual(got.Notes, file.Notes) || !reflect.DeepEqual(got.Memory, file.Memory) {
		t.Fatal("decoded frame archive lost content")
	}
	for _, data := range [][]byte{b.Bytes()[:b.Len()-1], append(append([]byte(nil), b.Bytes()...), 1)} {
		if _, err := Decode(bytes.NewReader(data)); err == nil {
			t.Fatal("invalid archive accepted")
		}
	}
	corrupt := append([]byte(nil), b.Bytes()...)
	corrupt[len(corrupt)-6] ^= 0xff
	if _, err := Decode(bytes.NewReader(corrupt)); err == nil {
		t.Fatal("corrupt gzip accepted")
	}
}

func TestDecodedFramesRejectInvalidCount(t *testing.T) {
	for _, count := range []uint32{0, maxSavedFrames + 1} {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, count)
		if _, err := readFrames(&b); err == nil {
			t.Fatal("invalid count accepted")
		}
	}
}
