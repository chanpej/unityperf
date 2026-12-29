package services

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"unityperf/internal/upac"
)

func TestWebViewOpensLikeTheArchive(t *testing.T) {
	path := saveExample(t, t.TempDir())
	views, err := BuildWebViews(path, false)
	if err != nil || len(views) != 1 || !views[0].Created || views[0].View != path+".view" || views[0].Bytes == 0 {
		t.Fatalf("%+v, %v", views, err)
	}
	direct, parsed := NewPerfService(), NewPerfService()
	direct.replayOnly, parsed.replayOnly = true, true
	want, err := direct.ImportCapture(path)
	if err != nil {
		t.Fatal(err)
	}
	// The browser mounts the view under the name of the recording.
	mounted := filepath.Join(t.TempDir(), "raw.upac")
	if err := os.Rename(views[0].View, mounted); err != nil {
		t.Fatal(err)
	}
	if got, err := parsed.ImportCapture(mounted); err != nil || got != want {
		t.Fatalf("%d frames, %v, want %d", got, err, want)
	}
	a, b := direct.Frames(0, want), parsed.Frames(0, want)
	for i := range a { // Time of decoding.
		a[i].TimestampMs, b[i].TimestampMs = 0, 0
	}
	if len(a) != len(b) || a[want/2].FrameIndex != b[want/2].FrameIndex || a[want/2].Batches != b[want/2].Batches {
		t.Fatal("summaries differ")
	}
	for _, index := range []int{0, want / 2, want - 1} {
		x, errX := direct.FrameHierarchy(index)
		y, errY := parsed.FrameHierarchy(index)
		if errX != nil || errY != nil || len(x) == 0 || !reflect.DeepEqual(x, y) {
			t.Fatalf("frame %d differs: %v %v", index, errX, errY)
		}
	}
}

func TestWebViewsFollowTheirArchives(t *testing.T) {
	dir := t.TempDir()
	first := saveExample(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	saveExample(t, filepath.Join(dir, "sub"))
	created := func(force bool) (n int) {
		t.Helper()
		views, err := BuildWebViews(dir, force)
		if err != nil || len(views) != 2 {
			t.Fatalf("%+v, %v", views, err)
		}
		for _, view := range views {
			if view.Created {
				n++
			}
		}
		return n
	}
	if n := created(false); n != 2 {
		t.Fatalf("first run created %d", n)
	}
	if n := created(false); n != 0 {
		t.Fatalf("second run created %d", n)
	}
	if n := created(true); n != 2 {
		t.Fatalf("forced run created %d", n)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(first, later, later); err != nil {
		t.Fatal(err)
	}
	if n := created(false); n != 1 {
		t.Fatalf("a changed archive created %d", n)
	}
	// A view from another program version is rebuilt.
	source, err := upac.ReadViewSource(first + WebViewSuffix)
	if err != nil {
		t.Fatal(err)
	}
	source.Program = [16]byte{'0'}
	file, err := upac.OpenFile(first+WebViewSuffix, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := upac.SaveView(first+WebViewSuffix, file, source); err != nil {
		t.Fatal(err)
	}
	if n := created(false); n != 1 {
		t.Fatalf("an old view created %d", n)
	}

	if err := os.WriteFile(filepath.Join(dir, "bad.upac"), []byte("not an archive, only text"), 0o600); err != nil {
		t.Fatal(err)
	}
	views, err := BuildWebViews(dir, false)
	if err == nil || len(views) != 3 || views[0].Error == "" || views[1].Error != "" {
		t.Fatalf("%+v, %v", views, err)
	}
	if _, err := BuildWebViews(filepath.Join(dir, "missing.upac"), false); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := BuildWebViews(first+WebViewSuffix, false); err == nil {
		t.Fatal("a view is not an archive")
	}
}
