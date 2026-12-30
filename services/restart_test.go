package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
)

// The restarted program is this test binary: it only leaves a mark.
func init() {
	if mark := os.Getenv("UNITYPERF_TEST_RESTART"); mark != "" {
		_ = os.WriteFile(mark, []byte("started"), 0o600)
		os.Exit(0)
	}
}

func TestRestartStartsTheProgramOnce(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(t.TempDir(), "mark")
	t.Setenv("UNITYPERF_TEST_RESTART", mark)
	p := newTestService()
	started := func(wait time.Duration) bool {
		for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if data, err := os.ReadFile(mark); err == nil && len(data) > 0 {
				return true
			}
		}
		return false
	}
	// Quitting normally must not bring the program back.
	if err := FinishRestart(p); err != nil || started(300*time.Millisecond) {
		t.Fatalf("started without a request: %v", err)
	}
	if err := p.prepareRestart(exe, false); err != nil {
		t.Fatal(err)
	}
	if err := FinishRestart(p); err != nil || !started(10*time.Second) {
		t.Fatalf("not restarted: %v", err)
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if err := FinishRestart(p); err != nil || started(300*time.Millisecond) {
		t.Fatalf("restarted twice: %v", err)
	}
}

func TestRestartKeepsUnsavedRecording(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := newTestService()
	p.session.AppendFrame(profileframe.New(protocol.FrameData{FrameIndex: 1}, nil))
	if err := p.prepareRestart(exe, false); err == nil || !strings.Contains(err.Error(), "还没保存") || p.restartPath != "" {
		t.Fatalf("unsaved recording was given up: %v", err)
	}
	if err := p.prepareRestart(exe, true); err != nil || p.restartPath != exe {
		t.Fatalf("explicit choice refused: %v", err)
	}
	p.restartPath = ""
	if err := p.prepareRestart(exe+".missing", true); err == nil || p.restartPath != "" {
		t.Fatalf("missing program accepted: %v", err)
	}
}
