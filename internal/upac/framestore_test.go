package upac

import (
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

func testFrame(i int) profileframe.Frame {
	frame := profileframe.New(protocol.FrameData{FrameIndex: uint64(i)}, []protocol.SampleNode{{Name: "PlayerLoop", Calls: uint32(i)}})
	frame.Timeline = &profileframe.Timeline{}
	frame.Timeline.SetThread(1, "Worker", 0, []protocol.SampleNode{{Name: "Job", Calls: uint32(i)}})
	return frame
}

func TestOpenFileLoadsFramesConcurrently(t *testing.T) {
	const count = 200
	var file File
	for i := range count {
		file.Frames = append(file.Frames, testFrame(i))
	}
	file.Logs = LogTrack{Entries: []UnityLog{{ID: 1, ReceivedAt: 1, Level: "Log", Text: "after frames"}}}
	path := filepath.Join(t.TempDir(), "a.upac")
	if err := SaveFile(path, file); err != nil {
		t.Fatal(err)
	}
	done := 0
	opened, err := OpenFile(path, func(n, total int) {
		if n != done+1 || total != count {
			t.Errorf("progress %d/%d after %d", n, total, done)
		}
		done = n
	})
	if err != nil || len(opened.Frames) != count || done != count || len(opened.Logs.Entries) != 1 {
		t.Fatal(len(opened.Frames), done, err)
	}
	var group sync.WaitGroup
	for worker := range 8 {
		group.Go(func() {
			random := rand.New(rand.NewSource(int64(worker)))
			for range 300 {
				i := random.Intn(count)
				got, err := opened.Frames[i].Load()
				if err != nil || opened.Frames[i].Summary.FrameIndex != uint64(i) || got.Summary != file.Frames[i].Summary ||
					!reflect.DeepEqual(got.TimelineThreads(), file.Frames[i].TimelineThreads()) {
					t.Errorf("frame %d changed: %v", i, err)
					return
				}
			}
		})
	}
	group.Wait()
	store := opened.Frames[0].Detail.(*frameRef).store
	total := 0
	for _, entry := range store.cache {
		total += entry.bytes
	}
	if len(store.cache) > maxCachedFrames || total != store.cachedBytes {
		t.Fatalf("cache holds %d frames, %d bytes recorded as %d", len(store.cache), total, store.cachedBytes)
	}
}

func TestOpenFileRejectsDamagedArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.upac")
	var frames []profileframe.Frame
	for i := range 20 {
		frames = append(frames, testFrame(i))
	}
	if err := SaveFile(path, File{Frames: frames}); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	flipped := append([]byte(nil), good...)
	flipped[len(flipped)-6] ^= 0xff
	for name, data := range map[string][]byte{"truncated": good[:len(good)-1], "trailing": append(append([]byte(nil), good...), 1), "corrupt": flipped} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenFile(path, nil); err == nil {
			t.Errorf("%s archive accepted", name)
		}
	}
}

// Set UPAC_LARGE_TEST=1 to write, reopen and copy more than 2 GiB of frame
// data, the size at which older versions refused to save.
func TestOpenFileBeyond2GiB(t *testing.T) {
	if os.Getenv("UPAC_LARGE_TEST") == "" {
		t.Skip("UPAC_LARGE_TEST is not set")
	}
	const count = 15000
	names := []string{"PlayerLoop", "Update.ScriptRunBehaviourUpdate", "BehaviourUpdate", "Camera.Render", "Drawing", "Gfx.WaitForPresentOnGfxThread"}
	samples := make([]protocol.SampleNode, 1150)
	for i := range samples {
		samples[i] = protocol.SampleNode{Name: names[i%len(names)], Category: "Scripts", TotalMs: float32(i) * 1.37, SelfMs: float32(i) / 7, Calls: uint32(i), StartMs: float32(i) / 3}
	}
	// Frames share one tree so that only the reader's memory use is measured.
	frames := make([]profileframe.Frame, count)
	for i := range frames {
		frames[i] = profileframe.New(protocol.FrameData{FrameIndex: uint64(i)}, samples)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "large.upac")
	start := time.Now()
	if err := SaveFile(path, File{Frames: frames}); err != nil {
		t.Fatal(err)
	}
	_, frameBytes, err := func() (profileframe.Frame, int, error) {
		data, err := encodeFrame(frames[count-1])
		if err != nil {
			return profileframe.Frame{}, 0, err
		}
		return decodeFrame(data)
	}()
	if err != nil || int64(frameBytes)*count < 2<<30 {
		t.Fatalf("test data is too small: %d MiB (%v)", int64(frameBytes)*count>>20, err)
	}
	info, _ := os.Stat(path)
	t.Logf("saved %d MiB of frame data as %d MiB in %v", int64(frameBytes)*count>>20, info.Size()>>20, time.Since(start))

	heap := func() uint64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	before := heap()
	start = time.Now()
	opened, err := OpenFile(path, nil)
	if err != nil || len(opened.Frames) != count {
		t.Fatal(len(opened.Frames), err)
	}
	held := int64(heap()) - int64(before)
	t.Logf("opened in %v holding %d MiB", time.Since(start), held>>20)
	if held > 256<<20 {
		t.Fatalf("open archive holds %d MiB", held>>20)
	}
	start = time.Now()
	for _, i := range []int{0, count / 2, count - 1} {
		frame, err := opened.Frames[i].Load()
		if err != nil || frame.Summary.FrameIndex != uint64(i) || !reflect.DeepEqual(frame.MainThread, samples) {
			t.Fatalf("frame %d changed: %v", i, err)
		}
	}
	t.Logf("three random frames in %v", time.Since(start))
	start = time.Now()
	copied := filepath.Join(dir, "copy.upac")
	if err := SaveFile(copied, File{Frames: opened.Frames}); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(copied); again.Size() != info.Size() {
		t.Fatal("copy has a different size")
	}
	t.Logf("saved a copy in %v", time.Since(start))
}
