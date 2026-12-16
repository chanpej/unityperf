package services

import (
	"os"
	"path/filepath"
	"testing"

	"unityperf/internal/memsnap"
)

func TestMemoryDetailsRejectsStaleAndSummaryOnlyEntries(t *testing.T) {
	p := newTestService()
	if _, err := p.MemorySnapshotDetails("old-session-0"); err == nil {
		t.Fatal("stale selection accepted")
	}
	_, err := p.rememberMemory(p.memorySession(), "", MemorySample{Source: "snap", Target: "summary", Rows: []memsnap.Row{{Name: "Mesh", Count: 1, Bytes: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	library, err := p.MemorySnapshotLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.MemorySnapshotDetails(library.Records[0].ID); err == nil {
		t.Fatal("summary-only snapshot treated as full data")
	}
}

func TestMemoryDetailsSurvivesUPAC(t *testing.T) {
	path := os.Getenv("UNITYPERF_TEST_SNAP")
	if path == "" {
		t.Skip("external snapshot")
	}
	p := newTestService()
	sample, err := readMemorySnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.rememberMemory(p.memorySession(), path, sample); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "memory.upac")
	if err = p.ExportCapture(dest); err != nil {
		t.Fatal(err)
	}
	replay := newTestService()
	if _, err = replay.ImportCapture(dest); err != nil {
		t.Fatal(err)
	}
	library, err := replay.MemorySnapshotLibrary()
	if err != nil {
		t.Fatal(err)
	}
	details, err := replay.MemorySnapshotDetails(library.Records[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(details.Objects) == 0 || !details.NativeCaptured {
		t.Fatal("import lost snapshot objects")
	}
}
