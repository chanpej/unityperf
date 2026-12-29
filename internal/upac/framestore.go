package upac

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sync"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

const (
	// Opening reads every record once. Workers bound both CPU and the number
	// of records held in memory at the same time.
	indexWorkers = 4
	// The timeline shows a frame with three neighbours on each side, and the
	// hierarchy and timeline views request the same frame separately.
	maxCachedFrames     = 32
	maxCachedFrameBytes = 128 << 20
)

// OpenFile reads an archive but leaves saved frames' sample trees on disk.
// Summaries are available at once, and Frame.Load reads the rest. The file
// stays open until no frame refers to it, so it may be renamed or deleted.
func OpenFile(path string, progress func(done, total int)) (File, error) {
	return OpenStream(path, progress, nil)
}

// OpenStream is OpenFile, but passes each chunk of the raw stream to raw as it
// is read and leaves File.Raw empty. Tracks after the stream are read later, so
// the caller learns whether the archive is intact only at the end.
// A view made by SaveView opens the same way.
func OpenStream(path string, progress func(done, total int), raw func(index, total int, body []byte)) (File, error) {
	in, err := openShared(path)
	if err != nil {
		return File{}, err
	}
	if isView(in) {
		file, err := openView(in)
		if err != nil {
			in.Close()
		} else if progress != nil {
			progress(len(file.Frames), len(file.Frames))
		}
		return file, err
	}
	store := &frameStore{file: in, cache: new(frameCache)}
	file, err := decode(&offsetReader{r: bufio.NewReaderSize(in, 1<<20)}, func(r io.Reader) ([]profileframe.Frame, error) {
		return store.index(r.(*offsetReader), progress)
	}, raw)
	if err != nil || len(file.Frames) == 0 {
		in.Close()
	}
	return file, err
}

type offsetReader struct {
	r      io.Reader
	offset int64
}

func (r *offsetReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.offset += int64(n)
	return n, err
}

// frameStore serves the frames of one open archive. There is no Close: frames
// are copied into sessions and exports, and os.File closes its handle once the
// last of them is collected.
type frameStore struct {
	file  *os.File
	cache *frameCache
}

// frameCache keeps recently viewed frames decoded.
type frameCache struct {
	mu     sync.Mutex
	frames []cachedFrame // Most recently used last.
	bytes  int
}

type cachedFrame struct {
	ref   *frameRef
	frame profileframe.Frame
	bytes int
}

// frameRef locates one compressed record.
type frameRef struct {
	store  *frameStore
	offset int64
	size   uint32
	crc    uint32
}

func newFrameRef(store *frameStore, offset int64, compressed []byte) *frameRef {
	return &frameRef{store: store, offset: offset, size: uint32(len(compressed)), crc: crc32.ChecksumIEEE(compressed)}
}

func (ref *frameRef) read() ([]byte, error) {
	compressed := make([]byte, ref.size)
	if _, err := ref.store.file.ReadAt(compressed, ref.offset); err != nil {
		return nil, err
	}
	if crc32.ChecksumIEEE(compressed) != ref.crc {
		return nil, errors.New("存档文件在打开后被修改，请重新打开")
	}
	return compressed, nil
}

// Load implements profileframe.Detail.
func (ref *frameRef) Load() (profileframe.Frame, error) {
	if frame, ok := ref.store.cache.get(ref); ok {
		return frame, nil
	}
	compressed, err := ref.read()
	if err != nil {
		return profileframe.Frame{}, err
	}
	frame, size, err := decodeFrame(compressed)
	if err != nil {
		return profileframe.Frame{}, err
	}
	ref.store.cache.add(cachedFrame{ref, frame, size})
	return frame, nil
}

func (cache *frameCache) get(ref *frameRef) (profileframe.Frame, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for i, entry := range cache.frames {
		if entry.ref == ref {
			copy(cache.frames[i:], cache.frames[i+1:])
			cache.frames[len(cache.frames)-1] = entry
			return entry.frame, true
		}
	}
	return profileframe.Frame{}, false
}

func (cache *frameCache) add(entry cachedFrame) {
	if entry.bytes > maxCachedFrameBytes {
		return
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, old := range cache.frames {
		if old.ref == entry.ref {
			return // A concurrent Load finished first.
		}
	}
	cache.frames = append(cache.frames, entry)
	cache.bytes += entry.bytes
	for len(cache.frames) > maxCachedFrames || cache.bytes > maxCachedFrameBytes {
		cache.bytes -= cache.frames[0].bytes
		copy(cache.frames, cache.frames[1:])
		cache.frames[len(cache.frames)-1] = cachedFrame{}
		cache.frames = cache.frames[:len(cache.frames)-1]
	}
}

// index records where each frame is and decodes only its summary. Every record
// is still decompressed and checked, so a damaged archive fails to open.
func (store *frameStore) index(r *offsetReader, progress func(done, total int)) ([]profileframe.Frame, error) {
	count, err := readFrameCount(r)
	if err != nil {
		return nil, err
	}
	type job struct {
		index      int
		compressed []byte
	}
	frames := make([]profileframe.Frame, count)
	jobs := make(chan job)
	failed := make(chan error, indexWorkers)
	var workers sync.WaitGroup
	for range indexWorkers {
		workers.Go(func() {
			var data bytes.Buffer
			for next := range jobs {
				data.Reset()
				if err := decodeSummary(next.compressed, &data, &frames[next.index]); err != nil {
					failed <- fmt.Errorf("decoded frame %d: %w", next.index, err)
					return
				}
			}
		})
	}
	err = func() error {
		defer workers.Wait()
		defer close(jobs)
		for i := range frames {
			compressed, err := readRecord(r)
			if err != nil {
				return err
			}
			frames[i].Detail = newFrameRef(store, r.offset-int64(len(compressed)), compressed)
			select {
			case jobs <- job{i, compressed}:
			case err := <-failed:
				return err
			}
			if progress != nil {
				progress(i+1, count)
			}
		}
		return nil
	}()
	if err != nil {
		return nil, err
	}
	select {
	case err := <-failed:
		return nil, err
	default:
		return frames, nil
	}
}

func decodeSummary(compressed []byte, data *bytes.Buffer, frame *profileframe.Frame) error {
	if err := inflate(compressed, data); err != nil {
		return err
	}
	var record struct {
		Summary       protocol.FrameData
		PlayerStartNS int64
		PlayerEndNS   int64
		ClockEpoch    int
	}
	if err := json.Unmarshal(data.Bytes(), &record); err != nil {
		return err
	}
	frame.Summary = record.Summary
	frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch = record.PlayerStartNS, record.PlayerEndNS, record.ClockEpoch
	return nil
}
