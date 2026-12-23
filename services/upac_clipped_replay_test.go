package services

import (
	"os"
	"testing"
)

// Optional end-to-end test for large raw archives saved mid-record.
func TestClippedUPACArchive(t *testing.T) {
	file := os.Getenv("UNITYPERF_CLIPPED_UPAC")
	if file == "" {
		t.Skip("requires a clipped UPAC archive")
	}
	p := NewPerfService()
	defer p.ServiceShutdown()
	n, err := p.ImportCapture(file)
	if err != nil || n == 0 {
		t.Fatalf("import: frames=%d, error=%v", n, err)
	}
	first, last := p.FrameAt(0), p.FrameAt(n-1)
	t.Logf("frames=%d range=%d..%d raw=%d memory=%d", n, first.FrameIndex, last.FrameIndex, p.session.RawLen(), len(p.memoryEntries))
	if !p.Status().HasRaw || len(must(p.FrameHierarchy(0))) == 0 || len(must(p.FrameTimeline(n-1, last.FrameIndex))) == 0 {
		t.Fatal("raw data or frame detail missing")
	}
	for i, row := range p.Frames(0, n) {
		if row.FrameIndex != first.FrameIndex+uint64(i) {
			t.Fatalf("non-contiguous frame #%d at %d", row.FrameIndex, i)
		}
	}
}
