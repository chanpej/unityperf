//go:build windows

package services

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

// Ask the Windows shell to parse the DROPFILES buffer independently.
func checkLogFileDrop(t *testing.T, drop w32.HDROP, want []string) {
	t.Helper()
	if drop == 0 {
		t.Fatal("missing CF_HDROP data")
	}
	if _, count := w32.DragQueryFile(drop, 0xffffffff); int(count) != len(want) {
		t.Fatalf("file count = %d, want %d", count, len(want))
	}
	for i, path := range want {
		if got, _ := w32.DragQueryFile(drop, uint(i)); got != path {
			t.Fatalf("file %d = %q, want %q", i, got, path)
		}
	}
}

func TestLogClipboardFileDrop(t *testing.T) {
	for _, paths := range [][]string{
		{"C:/Logs/Player.log"},
		{"D:\\用户日志\\启动 📱.log", "D:\\build 22\\Player-prev.log"},
	} {
		drop, err := newFileDrop(paths)
		if err != nil {
			t.Fatal(err)
		}
		defer logGlobalFree.Call(drop)
		checkLogFileDrop(t, drop, paths)
	}
}

func TestLogClipboardRejectInvalidPaths(t *testing.T) {
	for _, paths := range [][]string{nil, {""}, {"Player.log"}, {"C:/Player.log", "C:/bad\x00name.log"}} {
		if drop, err := newFileDrop(paths); err == nil || drop != 0 {
			t.Fatalf("paths %q returned handle %v, error %v", paths, drop, err)
		}
	}
}

func TestLogClipboardWindowsRoundTrip(t *testing.T) {
	if os.Getenv("UNITYPERF_TEST_LOG_CLIPBOARD") != "1" {
		t.Skip("set UNITYPERF_TEST_LOG_CLIPBOARD=1 to replace the Windows clipboard with temporary files")
	}
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "运行 日志.log"), filepath.Join(dir, "Player-prev.log")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("log entry"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyFilesToClipboard(paths); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openFileClipboard(0); err != nil {
		t.Fatal(err)
	}
	defer w32.CloseClipboard()
	checkLogFileDrop(t, w32.GetClipboardData(w32.CF_HDROP), paths)
}
