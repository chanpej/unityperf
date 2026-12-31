package iosdevice

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unityperf/internal/screenshots"
)

// fake runs the real worker against testdata/fake instead of pymobiledevice3.
func fake(t *testing.T, behaviour string) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil || exec.Command(python, "-c", "import sys; aiter; sys.exit(sys.version_info < (3, 10))").Run() != nil {
		t.Skip("needs Python 3.10")
	}
	path, err := filepath.Abs("testdata/fake")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PYTHONPATH", path)
	t.Setenv("PYTHONDONTWRITEBYTECODE", "1")
	t.Setenv("UNITYPERF_IOS_PYTHON", python)
	t.Setenv("FAKE_IOS", behaviour)
}

func TestScreen(t *testing.T) {
	for _, version := range []string{"26.0.1", "16.7"} {
		fake(t, "")
		t.Setenv("FAKE_IOS_VERSION", version)
		var shots []screenshots.Shot
		started := time.Now()
		if err := Screen(t.Context(), "UDID", func(shot screenshots.Shot) bool {
			shots = append(shots, shot)
			return len(shots) < 3
		}); err != nil {
			t.Fatal(err)
		}
		if len(shots) != 3 || shots[1].TimeNS <= shots[0].TimeNS || shots[0].TimeNS < started.UnixNano() || shots[2].TimeNS > time.Now().UnixNano() {
			t.Fatalf("%d shots with wrong times", len(shots))
		}
		if gap := time.Duration(shots[2].TimeNS - shots[1].TimeNS); gap < 400*time.Millisecond {
			t.Errorf("only %v between shots", gap)
		}
		picture, err := jpeg.DecodeConfig(bytes.NewReader(shots[0].JPEG))
		if err != nil || picture.Height != 640 || picture.Width != 295 {
			t.Fatalf("%+v, %v", picture, err)
		}
	}
}

func TestGPU(t *testing.T) {
	fake(t, "")
	var loads []float64
	err := GPU(t.Context(), "UDID", func(names []string, values []float64) bool {
		if strings.Join(names, "|") != "GPU % Utilization|% Renderer active|% Tiler active|GPU Memory (Bytes)|Display Frames / Second" || values[3] != 123456789 {
			t.Errorf("%v %v", names, values)
		}
		loads = append(loads, values[0])
		return len(loads) < 2
	})
	// The first sample is incomplete and must be left out.
	if err != nil || len(loads) != 2 || loads[0] != 40 || loads[1] != 80 {
		t.Fatalf("%v, %v", loads, err)
	}
}

func TestMemory(t *testing.T) {
	fake(t, "")
	want := Footprint{41, "My Game", "com.example.game", 734003200}
	if got, err := Memory(t.Context(), "UDID", "mygame"); err != nil || got != want {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := Memory(t.Context(), "UDID", "unknown"); err == nil || !strings.Contains(err.Error(), "2 个") {
		t.Fatalf("ambiguous process: %v", err)
	}
	t.Setenv("FAKE_IOS", "background")
	if got, err := Memory(t.Context(), "UDID", "My Game"); err != nil || got != want {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestProblemsAreExplained(t *testing.T) {
	never := func(screenshots.Shot) bool { t.Error("got a picture"); return false }
	for behaviour, want := range map[string]string{"locked": "信任", "no-image": "mounter auto-mount"} {
		fake(t, behaviour)
		if err := Screen(t.Context(), "UDID", never); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", behaviour, err)
		}
	}
	fake(t, "")
	t.Setenv("FAKE_IOS_VERSION", "17.2")
	if err := Screen(t.Context(), "UDID", never); err == nil || !strings.Contains(err.Error(), "升级 iOS") {
		t.Error(err)
	}
	t.Setenv("PYTHONPATH", t.TempDir())
	if err := Screen(t.Context(), "UDID", never); err == nil || !strings.Contains(err.Error(), "pymobiledevice3==") {
		t.Error(err)
	}
}

func TestCancelEndsTheWorker(t *testing.T) {
	fake(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Screen(ctx, "UDID", func(screenshots.Shot) bool { cancel(); return true }) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
	}
}
