package upac

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

const framesVersion uint16 = 4
const framesFlag uint16 = 4
const maxSavedFrames = 108000
const maxSavedFrameBytes = 128 << 20
const maxSavedFramesBytes = 2 << 30

// Frame records preserve already decoded samples when the original stream is
// unavailable. They cannot be replayed with a different raw stream decoder.
type savedFrame struct {
	Summary       protocol.FrameData
	MainThread    []protocol.SampleNode
	Workers       []protocol.TimelineThread `json:",omitempty"`
	PlayerStartNS int64
	PlayerEndNS   int64
	ClockEpoch    int
}

func writeFrames(w io.Writer, frames []profileframe.Frame, progress func(int, int)) error {
	if len(frames) == 0 || len(frames) > maxSavedFrames {
		return errors.New("invalid decoded frame count")
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(len(frames))); err != nil {
		return err
	}
	remaining := int64(maxSavedFramesBytes)
	for i, frame := range frames {
		record := savedFrame{Summary: frame.Summary, MainThread: frame.MainThread,
			PlayerStartNS: frame.PlayerStartNS, PlayerEndNS: frame.PlayerEndNS, ClockEpoch: frame.ClockEpoch}
		for _, thread := range frame.TimelineThreads() {
			if thread.ID != "main" {
				record.Workers = append(record.Workers, thread)
			}
		}
		data, err := json.Marshal(record)
		if err != nil {
			return err
		}
		if len(data) > maxSavedFrameBytes || int64(len(data)) > remaining {
			return errors.New("decoded frame data exceeds size limit")
		}
		remaining -= int64(len(data))
		var compressed bytes.Buffer
		gz, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
		if _, err := gz.Write(data); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		if compressed.Len() > maxSavedFrameBytes {
			return errors.New("compressed frame exceeds size limit")
		}
		if err := binary.Write(w, binary.LittleEndian, uint32(compressed.Len())); err != nil {
			return err
		}
		if err := writeAll(w, compressed.Bytes()); err != nil {
			return err
		}
		if progress != nil {
			progress(i+1, len(frames))
		}
	}
	return nil
}

func readFrames(r io.Reader) ([]profileframe.Frame, error) {
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, err
	}
	if count == 0 || count > maxSavedFrames {
		return nil, errors.New("invalid decoded frame count")
	}
	frames := make([]profileframe.Frame, 0, count)
	remaining := int64(maxSavedFramesBytes)
	for i := uint32(0); i < count; i++ {
		var size uint32
		if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
			return nil, err
		}
		if size == 0 || size > maxSavedFrameBytes {
			return nil, errors.New("invalid compressed frame size")
		}
		compressed := make([]byte, size)
		if _, err := io.ReadFull(r, compressed); err != nil {
			return nil, err
		}
		gz, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(gz, min(int64(maxSavedFrameBytes), remaining)+1))
		gz.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > maxSavedFrameBytes || int64(len(data)) > remaining {
			return nil, errors.New("decoded frame data exceeds size limit")
		}
		remaining -= int64(len(data))
		var record savedFrame
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, fmt.Errorf("decoded frame %d: %w", i, err)
		}
		frame := profileframe.New(record.Summary, record.MainThread)
		frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch = record.PlayerStartNS, record.PlayerEndNS, record.ClockEpoch
		if len(record.Workers) > 0 {
			frame.Timeline = &profileframe.Timeline{}
			for _, thread := range record.Workers {
				id, err := strconv.ParseInt(thread.ID, 10, 64)
				if err != nil {
					return nil, fmt.Errorf("invalid worker thread ID: %w", err)
				}
				frame.Timeline.SetThread(id, thread.Name, frame.PlayerStartNS+int64(thread.OffsetMs*1e6), thread.Samples)
			}
		}
		frames = append(frames, frame)
	}
	return frames, nil
}
