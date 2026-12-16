package unityprofiler

import (
	"strings"
	"testing"
)

func TestClippedStartRecoveryOnlyAppliesToReplayMainThread(t *testing.T) {
	raw := SampleProfilerCapture()
	clipped := EncodeChunk(20, fakeMainThreadID, []byte{0, 0, 3})
	d := NewDecoder(nil)
	for _, body := range [][]byte{raw[0], raw[1], clipped} {
		if err := d.Feed(body); err != nil {
			t.Fatal(err)
		}
	}
	if !d.Stats().Desynced {
		t.Fatal("live parser accepted invalid event stream")
	}
	badMeta := EncodeChunk(20, metaThreadID, []byte{0xff})
	if _, err := ReplayFrames([][]byte{raw[0], badMeta, raw[2]}); err == nil {
		t.Fatal("metadata error was hidden")
	}
}

func TestReplayNonzeroStartPreservesSplitRecords(t *testing.T) {
	raw := SampleProfilerCapture()
	chunk, err := ParseChunk(raw[2])
	if err != nil {
		t.Fatal(err)
	}
	// A nonzero first sequence is not enough evidence to discard any data.
	parts := [][]byte{raw[0], raw[1], EncodeChunk(70, fakeMainThreadID, chunk.Payload[:4]),
		EncodeChunk(71, fakeMainThreadID, chunk.Payload[4:])}
	got, err := ReplayFrames(parts)
	if err != nil || len(got) != 1 || got[0].Summary.FrameIndex != 1 || !hierarchyHas(got[0].MainThread, "PlayerController.Update") {
		t.Fatalf("valid split record lost: frames=%d, err=%v", len(got), err)
	}
}

func TestReplaySkipsInitialPartialMainRecord(t *testing.T) {
	sample := SampleProfilerCapture()
	var frames RecordWriter
	frames.FrameBoundary(11890, 1000)
	frames.Begin(mkMainThread, 1100)
	frames.End(mkMainThread, 1900)
	frames.FrameBoundary(11891, 2000)
	raw := append(sample[:2:2],
		EncodeChunk(112928, fakeMainThreadID, []byte{0, 0, 3, 0, 0, 0}),
		EncodeChunk(112929, fakeMainThreadID, []byte{0x25, 0, 0, 0}),
		EncodeChunk(112930, fakeMainThreadID, frames.Bytes()))
	got, err := ReplayFrames(raw)
	if err != nil || len(got) != 1 || got[0].Summary.FrameIndex != 11890 || got[0].PlayerStartNS != 1000 || got[0].PlayerEndNS != 2000 || !hierarchyHas(got[0].MainThread, "Main Thread") {
		t.Fatalf("replay after clipped start: %v, frames=%d", err, len(got))
	}
	if _, err := ReplayFrames(raw[:4]); err == nil {
		t.Fatal("missing boundary was accepted")
	}
	broken := append(raw, EncodeChunk(112931, fakeMainThreadID, []byte{0, 0, 0}))
	if _, err := ReplayFrames(broken); err == nil || !strings.Contains(err.Error(), "112931") {
		t.Fatal("corruption after first boundary was hidden", err)
	}
}

func TestReplayRejectsCorruptInitialRecordAtSequenceZero(t *testing.T) {
	raw := SampleProfilerCapture()
	raw = append(raw[:2:2], EncodeChunk(0, fakeMainThreadID, []byte{0, 0, 3}), EncodeChunk(1, fakeMainThreadID, raw[2][chunkHeaderSize:len(raw[2])-chunkFooterSize]))
	if _, err := ReplayFrames(raw); err == nil || !strings.Contains(err.Error(), "0x00") {
		t.Fatal(err)
	}
}
