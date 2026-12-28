package services

import (
	"os"
	"path/filepath"
	"testing"

	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

func saveExample(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "raw.upac")
	if err := upac.SaveFile(path, upac.File{Raw: unityprofiler.ExampleRecording()}); err != nil {
		t.Fatal(err)
	}
	return path
}

// The web viewer decodes the stream while reading and must not keep it.
func TestReplayOnlyDropsRawStream(t *testing.T) {
	path := saveExample(t, t.TempDir())
	desktop, web := NewPerfService(), NewPerfService()
	web.replayOnly = true
	want, err := desktop.ImportCapture(path)
	if err != nil || want == 0 {
		t.Fatalf("desktop: %d, %v", want, err)
	}
	got, err := web.ImportCapture(path)
	if err != nil || got != want {
		t.Fatalf("web: %d frames, %v, want %d", got, err, want)
	}
	if desktop.session.RawLen() == 0 || web.session.RawLen() != 0 {
		t.Fatalf("raw chunks: desktop %d, web %d", desktop.session.RawLen(), web.session.RawLen())
	}
	for _, index := range []int{0, want / 2, want - 1} {
		a, errA := desktop.FrameHierarchy(index)
		b, errB := web.FrameHierarchy(index)
		if errA != nil || errB != nil || len(a) == 0 || len(a) != len(b) || a[0].Name != b[0].Name || a[0].TotalMs != b[0].TotalMs {
			t.Fatalf("frame %d differs: %v %v", index, errA, errB)
		}
	}
}

func TestFailedImport(t *testing.T) {
	dir := t.TempDir()
	good := saveExample(t, dir)
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	truncated, other := filepath.Join(dir, "cut.upac"), filepath.Join(dir, "other.upac")
	if err := os.WriteFile(truncated, data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("not an archive, only text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, web := range []bool{false, true} {
		p := NewPerfService()
		p.replayOnly = web
		if _, err := p.ImportCapture(good); err != nil {
			t.Fatal(err)
		}
		if _, err := p.ImportCapture(other); err == nil || p.Status().SourceFile != good {
			t.Fatalf("web=%v: a file of another type replaced the recording: %v", web, err)
		}
		if _, err := p.ImportCapture(truncated); err == nil {
			t.Fatal("a truncated archive was accepted")
		}
		// Only the web viewer has already given up the previous recording.
		if kept := p.Status().SourceFile == good && p.FrameCount() > 0; kept == web {
			t.Fatalf("web=%v: previous recording kept = %v", web, kept)
		}
	}
}
