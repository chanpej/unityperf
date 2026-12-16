package services

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func renderDocTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	root, err := renderDocRoot()
	if err != nil || root != filepath.Join(home, "Documents", "UnityPerf", "RenderDoc") {
		t.Fatalf("unexpected history path %q (%v)", root, err)
	}
	return root
}

func writeTestRDC(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("RDOC"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRenderDocHistory(t *testing.T) {
	root := renderDocTestHome(t)
	svc := &PerfService{}
	if got, err := svc.RenderDocHistory(); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing directory should give an empty list: %+v %v", got, err)
	}
	oldDir := filepath.Join(root, "com.example.old-20261215-200620-2512108080")
	newDir := filepath.Join(root, "com.example.new-20261215-201209-4267564644")
	old := writeTestRDC(t, oldDir, "frame-120-1.rdc")
	newest := writeTestRDC(t, newDir, "frame-11018-1.RDC")
	older := time.UnixMilli(1797336370123)
	newer := older.Add(time.Second)
	for path, at := range map[string]time.Time{old: older, newest: newer} {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	writeTestRDC(t, newDir, "copy.rdc.part")
	writeTestRDC(t, newDir, "frame-120-2.rdc.part")
	writeTestRDC(t, newDir, "frame-18446744073709551616-3.rdc")
	writeTestRDC(t, filepath.Join(newDir, "nested"), "frame-120-4.rdc")
	writeTestRDC(t, root, "frame-120-5.rdc")
	writeTestRDC(t, filepath.Join(root, "other"), "frame-120-6.rdc")
	if err := os.WriteFile(filepath.Join(oldDir, "frame-0-1.rdc"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(oldDir, "frame-3-1.rdc"), 0700); err != nil {
		t.Fatal(err)
	}
	want := []RenderDocCapture{
		{Name: filepath.Base(newest), Path: newest, Frame: 11018, PackageID: "com.example.new", Size: 4, SavedAt: newer.UnixMilli()},
		{Name: filepath.Base(old), Path: old, Frame: 120, PackageID: "com.example.old", Size: 4, SavedAt: older.UnixMilli()},
	}
	if got, err := svc.RenderDocHistory(); err != nil || !slices.Equal(got, want) {
		t.Fatalf("history = %+v (%v), want %+v", got, err, want)
	}
}

func TestRenderDocFilesSkipLinks(t *testing.T) {
	root := renderDocTestHome(t)
	dir := filepath.Join(root, "com.example.game-20261215-200620-1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	file := writeTestRDC(t, other, "frame-111-1.rdc")
	link := filepath.Join(dir, "frame-112-2.rdc")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(other, filepath.Join(root, "com.example.game-20261215-200621-2")); err != nil {
		t.Fatal(err)
	}
	if got, err := (&PerfService{}).RenderDocHistory(); err != nil || len(got) != 0 {
		t.Fatalf("followed symlinks: %+v %v", got, err)
	}
	if _, err := validateRenderDocFile(link); err == nil {
		t.Fatal("accepted a linked capture")
	}
}

func TestCopyRenderDocFiles(t *testing.T) {
	dir := t.TempDir()
	first := writeTestRDC(t, dir, "外部 抓帧 & 1.RDC")
	second := writeTestRDC(t, dir, "second.rdc")
	paths := []string{first, second, first, dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + "second.rdc"}
	if runtime.GOOS == "windows" {
		paths = append(paths, strings.ToUpper(second))
	}
	calls := 0
	busy := errors.New("clipboard busy")
	err := copyRenderDocFiles(paths, func(files []string) error {
		calls++
		if !slices.Equal(files, []string{first, second}) {
			t.Errorf("unexpected drop list %q", files)
		}
		return busy
	})
	if !errors.Is(err, busy) || calls != 1 {
		t.Fatalf("clipboard writes = %d, error = %v", calls, err)
	}
}

func TestCopyRenderDocFilesValidateAllBeforeClipboard(t *testing.T) {
	dir := t.TempDir()
	good := writeTestRDC(t, dir, "ok.rdc")
	empty := filepath.Join(dir, "empty.rdc")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder.rdc")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	never := func([]string) error {
		t.Fatal("changed clipboard with an incomplete selection")
		return nil
	}
	if err := copyRenderDocFiles(nil, never); err == nil {
		t.Fatal("accepted empty selection")
	}
	t.Chdir(dir)
	for _, invalid := range []string{"", "ok.rdc", empty, folder, filepath.Join(dir, "missing.rdc"),
		writeTestRDC(t, dir, "bad.rdc.part"), good + "\x00.rdc", good + "\n.rdc",
		`\\host\share\foo.rdc`, "//host/share/foo.rdc", `\\?\C:\foo.rdc`, good + ":stream.rdc"} {
		if err := copyRenderDocFiles([]string{good, invalid}, never); err == nil {
			t.Errorf("accepted invalid selection %q", invalid)
		}
	}
}
