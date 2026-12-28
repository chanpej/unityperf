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
	"sync"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

const framesVersion uint16 = 4
const framesFlag uint16 = 4
const maxSavedFrames = 108000

// Records are compressed and read one at a time, so only a single frame needs
// a size limit. The archive as a whole has none.
const maxSavedFrameBytes = 128 << 20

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
	for i, frame := range frames {
		compressed, err := encodeFrame(frame)
		if err != nil {
			return fmt.Errorf("第 %d 帧：%w", frame.Summary.FrameIndex, err)
		}
		if err := binary.Write(w, binary.LittleEndian, uint32(len(compressed))); err != nil {
			return err
		}
		if err := writeAll(w, compressed); err != nil {
			return err
		}
		if progress != nil {
			progress(i+1, len(frames))
		}
	}
	return nil
}

// A compressor is about 1 MiB, far more than most frames.
var compressors = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return gz
}}

func encodeFrame(frame profileframe.Frame) ([]byte, error) {
	// A frame opened from another archive is copied without decoding it.
	if saved, ok := frame.Detail.(*frameRef); ok {
		return saved.read()
	}
	frame, err := frame.Load()
	if err != nil {
		return nil, err
	}
	record := savedFrame{Summary: frame.Summary, MainThread: frame.MainThread,
		PlayerStartNS: frame.PlayerStartNS, PlayerEndNS: frame.PlayerEndNS, ClockEpoch: frame.ClockEpoch}
	for _, thread := range frame.TimelineThreads() {
		if thread.ID != "main" {
			record.Workers = append(record.Workers, thread)
		}
	}
	data, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	if len(data) > maxSavedFrameBytes {
		return nil, fmt.Errorf("单帧数据 %d MiB，超过上限 %d MiB", len(data)>>20, maxSavedFrameBytes>>20)
	}
	var compressed bytes.Buffer
	gz := compressors.Get().(*gzip.Writer)
	defer compressors.Put(gz)
	gz.Reset(&compressed)
	if _, err := gz.Write(data); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	if compressed.Len() > maxSavedFrameBytes {
		return nil, errors.New("compressed frame exceeds size limit")
	}
	return compressed.Bytes(), nil
}

func readFrameCount(r io.Reader) (int, error) {
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return 0, err
	}
	if count == 0 || count > maxSavedFrames {
		return 0, errors.New("invalid decoded frame count")
	}
	return int(count), nil
}

func readRecord(r io.Reader) ([]byte, error) {
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > maxSavedFrameBytes {
		return nil, errors.New("invalid compressed frame size")
	}
	compressed := make([]byte, size)
	_, err := io.ReadFull(r, compressed)
	return compressed, err
}

// inflate appends the decompressed record to buf, which callers may reuse.
func inflate(compressed []byte, buf *bytes.Buffer) error {
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return err
	}
	defer gz.Close()
	if _, err := buf.ReadFrom(io.LimitReader(gz, maxSavedFrameBytes+1)); err != nil {
		return err
	}
	if buf.Len() > maxSavedFrameBytes {
		return errors.New("decoded frame exceeds size limit")
	}
	return nil
}

// decodeFrame also returns the decompressed size.
func decodeFrame(compressed []byte) (profileframe.Frame, int, error) {
	var data bytes.Buffer
	if err := inflate(compressed, &data); err != nil {
		return profileframe.Frame{}, 0, err
	}
	var record savedFrame
	if err := json.Unmarshal(data.Bytes(), &record); err != nil {
		return profileframe.Frame{}, 0, err
	}
	frame := profileframe.New(record.Summary, record.MainThread)
	frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch = record.PlayerStartNS, record.PlayerEndNS, record.ClockEpoch
	if len(record.Workers) > 0 {
		frame.Timeline = &profileframe.Timeline{}
		for _, thread := range record.Workers {
			id, err := strconv.ParseInt(thread.ID, 10, 64)
			if err != nil {
				return profileframe.Frame{}, 0, fmt.Errorf("invalid worker thread ID: %w", err)
			}
			frame.Timeline.SetThread(id, thread.Name, frame.PlayerStartNS+int64(thread.OffsetMs*1e6), thread.Samples)
		}
	}
	return frame, data.Len(), nil
}

// readFrames keeps every sample tree in memory. Use OpenFile for archives of
// unknown size.
func readFrames(r io.Reader) ([]profileframe.Frame, error) {
	count, err := readFrameCount(r)
	if err != nil {
		return nil, err
	}
	frames := make([]profileframe.Frame, count)
	for i := range frames {
		compressed, err := readRecord(r)
		if err != nil {
			return nil, err
		}
		if frames[i], _, err = decodeFrame(compressed); err != nil {
			return nil, fmt.Errorf("decoded frame %d: %w", i, err)
		}
	}
	return frames, nil
}
