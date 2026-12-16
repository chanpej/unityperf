package rdpack

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string) (*zip.Reader, map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("test-engine")
	if _, err = w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	return z, map[string]string{name: hex.EncodeToString(h[:])}
}

func TestRejectDamagedOrEscapedFiles(t *testing.T) {
	for _, name := range []string{prefix + "../bad.exe", "other/worker.exe", prefix + Worker} {
		dir := t.TempDir()
		z, h := fixture(t, name)
		if name == prefix+Worker {
			h[name] = string(bytes.Repeat([]byte{'0'}, 64))
		}
		if _, err := prepare(dir, z, h); err == nil {
			t.Fatal(name)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) > 0 {
			t.Fatal("published unverified entry", entries)
		}
	}
}

func TestRepairCachedWorker(t *testing.T) {
	dir := t.TempDir()
	z, h := fixture(t, prefix+Worker)
	exe, err := prepare(dir, z, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(exe, []byte("test-damage"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = prepare(dir, z, h); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil || string(data) != "test-engine" {
		t.Fatal(err)
	}
}

func TestCompactWindowsBundle(t *testing.T) {
	if !Available() {
		t.Skip("Windows amd64 only")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("PATH", "")
	exe, err := Executable()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{
		Worker: true, "renderdoc.dll": true, "renderdoccmd.exe": true,
		"LICENSE.md": true, "JSON-LICENSE.txt": true,
		"plugins/android/org.renderdoc.renderdoccmd.arm32.apk": true,
		"plugins/android/org.renderdoc.renderdoccmd.arm64.apk": true,
	}
	base := filepath.Dir(exe)
	// A clean Windows checkout must keep the source notices byte-identical
	// to the files validated and installed by the runtime.
	for _, notice := range []string{"LICENSE.md", "JSON-LICENSE.txt"} {
		want, err := os.ReadFile(filepath.Join("assets", notice))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(base, notice))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("packaged %s differs from its source: %v", notice, err)
		}
	}
	err = filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			rel, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			key := filepath.ToSlash(rel)
			if !names[key] {
				t.Errorf("unexpected artifact %s", key)
			}
			delete(names, key)
		}
		return nil
	})
	if err != nil || len(names) != 0 {
		t.Fatal(err, names)
	}
}
