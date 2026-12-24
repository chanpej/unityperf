package upac

import (
	"os"
	"sync"

	"unityperf/internal/profileframe"
)

const (
	// A segment file disappears once no frame refers to it, so a long
	// recording that drops its oldest frames also gives back their disk space.
	spoolSegmentFrames = 4096
	spoolSegmentBytes  = 1 << 30
)

// FrameSpool moves decoded frames from memory to temporary files. A decoded
// frame takes several times the memory of the stream it came from, so half an
// hour of recording would not fit. Records use the archive's own format:
// exporting copies them without decoding or compressing anything again.
type FrameSpool struct {
	dir   string
	cache *frameCache

	mu      sync.Mutex
	segment *frameStore
	frames  int
	size    int64
}

// NewFrameSpool stores frames in dir, or the system's temporary folder if dir
// is empty. Files are removed by the system even if the program crashes.
func NewFrameSpool(dir string) *FrameSpool {
	return &FrameSpool{dir: dir, cache: new(frameCache)}
}

// Store writes a frame that will no longer change. It is safe for concurrent
// use, and only the final write is serialized.
func (spool *FrameSpool) Store(frame profileframe.Frame) (profileframe.Detail, error) {
	compressed, err := encodeFrame(frame)
	if err != nil {
		return nil, err
	}
	spool.mu.Lock()
	defer spool.mu.Unlock()
	if spool.segment == nil || spool.frames >= spoolSegmentFrames || spool.size >= spoolSegmentBytes {
		file, err := createTemporary(spool.dir)
		if err != nil {
			return nil, err
		}
		spool.segment, spool.frames, spool.size = &frameStore{file: file, cache: spool.cache}, 0, 0
	}
	if _, err := spool.segment.file.WriteAt(compressed, spool.size); err != nil {
		return nil, err
	}
	ref := newFrameRef(spool.segment, spool.size, compressed)
	spool.frames++
	spool.size += int64(len(compressed))
	return ref, nil
}

func temporaryName(dir string) (string, error) {
	file, err := os.CreateTemp(dir, "unityperf-frames-*.tmp")
	if err != nil {
		return "", err
	}
	return file.Name(), file.Close()
}
