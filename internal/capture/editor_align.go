package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
)

type frameTime struct {
	start int64
	gpuUS int32
}

func recordingTimes(chunks [][]byte) ([]frameTime, error) {
	var times []frameTime
	err := unityprofiler.VisitFrames(chunks, nil, func(f profileframe.Frame) {
		times = append(times, frameTime{f.PlayerStartNS, int32(math.Round(float64(f.Summary.GPUTimeMs) * 1000))})
	})
	return times, err
}

// A leading Editor-only frame can contain the marker dictionary referenced
// by all subsequent frames. Move its definitions to the first retained frame.
func markerRange(body []byte, tuanjie bool) (int, int, error) {
	r := reader{b: body, pos: 28}
	if err := readStatsAndAuxiliary(&r, &protocol.FrameData{}); err != nil {
		return 0, 0, err
	}
	if tuanjie {
		r.skip(tuanjieAuxiliaryBytes)
	}
	start := r.pos
	if err := readMarkers(&r, make(map[uint32]markerInfo)); err != nil {
		return 0, 0, err
	}
	return start, r.pos, nil
}

// Editor 2022 can emit a warm-up frame and a final open frame. Match by
// Player clock, never by ordinal. Only fill missing GPU durations.
func alignEditorFrames(src io.Reader, dst io.Writer, times []frameTime) (bool, error) {
	le := binary.LittleEndian
	var header [blockHeaderSize]byte
	var definitions []byte
	var markers uint32
	n := 0
	changed := false
	for {
		if _, err := io.ReadFull(src, header[:4]); err != nil {
			return false, err
		}
		if le.Uint32(header[:]) == fileEndMarker {
			break
		}
		if _, err := io.ReadFull(src, header[4:]); err != nil {
			return false, err
		}
		h := readBlockHeader(header[:])
		if h.unityMajor != 2022 || (h.formatVersion != unity2022DataVersion && h.formatVersion != tuanjieDataVersion) || h.bodySize < 32 || h.bodySize > maxFrameBodyBytes {
			return false, ErrUnsupportedFormat
		}
		body := make([]byte, h.bodySize)
		if _, err := io.ReadFull(src, body); err != nil {
			return false, err
		}
		if le.Uint32(body[len(body)-4:]) != frameEndMarker {
			return false, ErrIncompleteFrame
		}
		if n == len(times) {
			changed = true
			continue
		}
		start := int64(le.Uint64(body[8:]))
		if start != times[n].start || le.Uint32(body[16:]) == 0 {
			if start > times[n].start {
				return false, fmt.Errorf("Editor 缺少第 %d 帧，无法对齐录制", n+1)
			}
			a, b, err := markerRange(body, h.formatVersion == tuanjieDataVersion)
			if err != nil {
				return false, err
			}
			if len(definitions)+b-a > maxFrameBodyBytes {
				return false, ErrIncompleteFrame
			}
			definitions = append(definitions, body[a+4:b]...)
			markers += le.Uint32(body[a:])
			if markers > maxMarkerDefs {
				return false, ErrIncompleteFrame
			}
			changed = true
			continue
		}
		if markers > 0 {
			a, _, err := markerRange(body, h.formatVersion == tuanjieDataVersion)
			if err != nil {
				return false, err
			}
			markers += le.Uint32(body[a:])
			if markers > maxMarkerDefs || len(body)+len(definitions) > maxFrameBodyBytes {
				return false, ErrIncompleteFrame
			}
			le.PutUint32(body[a:], markers)
			body = append(body[:a+4:a+4], append(definitions, body[a+4:]...)...)
			definitions = nil
			markers = 0
			le.PutUint32(header[4:], uint32(len(body)))
		}
		if gpu := times[n].gpuUS; gpu > 0 && le.Uint32(body[20:]) == 0 {
			le.PutUint32(body[20:], uint32(gpu))
			changed = true
		}
		if _, err := dst.Write(header[:]); err != nil {
			return false, err
		}
		if _, err := dst.Write(body); err != nil {
			return false, err
		}
		n++
	}
	if n == 0 || n != len(times) {
		return false, fmt.Errorf("Editor 导出不完整，已对齐 %d / %d 帧", n, len(times))
	}
	return changed, binary.Write(dst, le, uint32(fileEndMarker))
}

func alignEditorFile(original, output string, times []frameTime) (bool, error) {
	src, err := os.Open(original)
	if err != nil {
		return false, err
	}
	defer src.Close()
	dst, err := os.Create(output)
	if err != nil {
		return false, err
	}
	changed, err := alignEditorFrames(src, dst, times)
	return changed, errors.Join(err, dst.Close())
}
