package upac

import (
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
	in, err := openShared(path)
	if err != nil {
		return File{}, err
	}
	store := &frameStore{file: in}
	file, err := decode(&offsetReader{r: in}, func(r io.Reader) ([]profileframe.Frame, error) {
		return store.index(r.(*offsetReader), progress)
	})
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
	file *os.File

	mu          sync.Mutex
	cache       []cachedFrame // Most recently used last.
	cachedBytes int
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
	if frame, ok := ref.store.cached(ref); ok {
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
	ref.store.remember(cachedFrame{ref, frame, size})
	return frame, nil
}

func (store *frameStore) cached(ref *frameRef) (profileframe.Frame, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for i, entry := range store.cache {
		if entry.ref == ref {
			copy(store.cache[i:], store.cache[i+1:])
			store.cache[len(store.cache)-1] = entry
			return entry.frame, true
		}
	}
	return profileframe.Frame{}, false
}

func (store *frameStore) remember(entry cachedFrame) {
	if entry.bytes > maxCachedFrameBytes {
		return
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, old := range store.cache {
		if old.ref == entry.ref {
			return // A concurrent Load finished first.
		}
	}
	store.cache = append(store.cache, entry)
	store.cachedBytes += entry.bytes
	for len(store.cache) > maxCachedFrames || store.cachedBytes > maxCachedFrameBytes {
		store.cachedBytes -= store.cache[0].bytes
		copy(store.cache, store.cache[1:])
		store.cache[len(store.cache)-1] = cachedFrame{}
		store.cache = store.cache[:len(store.cache)-1]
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
			size := uint32(len(compressed))
			frames[i].Detail = &frameRef{store: store, offset: r.offset - int64(size), size: size, crc: crc32.ChecksumIEEE(compressed)}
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
