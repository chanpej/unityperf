package services

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func gpuTestFile(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRenderDocToolsDiscovery(t *testing.T) {
	local, programs := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("ProgramFiles", programs)
	t.Setenv("ProgramFiles(x86)", "")
	t.Setenv("PATH", "")
	meta := gpuTestFile(t, programs, "RenderDocForMetaQuest", renderDocExe)
	want := RenderDocPaths{Meta: meta}
	if got := discoverRenderDoc(); got != want {
		t.Fatalf("Meta is a separate install, got %+v, want %+v", got, want)
	}
	if discoverRenderDoc().Standard != "" {
		t.Fatal("selected the Quest fork automatically")
	}
	if got, err := resolveRenderDoc(meta); err != nil || got != meta {
		t.Fatalf("explicit Quest path: %q %v", got, err)
	}
	want.Standard = gpuTestFile(t, programs, "RenderDoc", renderDocExe)
	if got := discoverRenderDoc(); got != want {
		t.Fatalf("Program Files: got %+v, want %+v", got, want)
	}
	tools := filepath.Join(local, "UnityPerf", "Tools")
	want.Standard = gpuTestFile(t, tools, "RenderDoc_1.31_64", renderDocExe)
	if got := discoverRenderDoc(); got != want {
		t.Fatalf("versioned folder: got %+v, want %+v", got, want)
	}
	want.Standard = gpuTestFile(t, tools, "RenderDoc_1.34_64", renderDocExe)
	if got := discoverRenderDoc().Standard; got != want.Standard {
		t.Fatalf("preferred portable version: %q", got)
	}
}

func TestRenderDocToolsPATH(t *testing.T) {
	for _, key := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(key, "")
	}
	working, quest, desktop := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(working)
	gpuTestFile(t, working, renderDocExe)
	meta := gpuTestFile(t, quest, renderDocExe)
	gpuTestFile(t, quest, "plugins", "android", "com.oculus.renderdoccmd.arm64.apk")
	want := RenderDocPaths{
		Standard: gpuTestFile(t, desktop, renderDocExe),
		Meta:     meta,
	}
	t.Setenv("PATH", strings.Join([]string{".", quest, desktop}, string(os.PathListSeparator)))
	if got := discoverRenderDoc(); got != want {
		t.Fatalf("PATH: got %+v, want %+v", got, want)
	}
}

func TestRenderDocCommand(t *testing.T) {
	dir := t.TempDir()
	renderdoc := gpuTestFile(t, dir, "Render Doc", "QRenderDoc.exe")
	capture := gpuTestFile(t, dir, "测试 frame & (2).RDC")
	for _, tc := range []struct {
		path, capture string
		want          []string
	}{
		{renderdoc, capture, []string{renderdoc, capture}},
		{renderdoc, "", []string{renderdoc}},
	} {
		cmd, err := renderDocCommand(tc.path, tc.capture)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Path != tc.path || cmd.Dir != filepath.Dir(tc.path) || !slices.Equal(cmd.Args, tc.want) {
			t.Fatalf("unexpected command path %s / cwd %s / args %q", cmd.Path, cmd.Dir, cmd.Args)
		}
	}
}

func TestOpenRenderDocRejectsInvalidArguments(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	renderdoc := gpuTestFile(t, dir, renderDocExe)
	capture := gpuTestFile(t, dir, "test.rdc")
	exeDir := filepath.Join(dir, "nested", renderDocExe)
	captureDir := filepath.Join(dir, "folder.rdc")
	for _, path := range []string{exeDir, captureDir} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ path, capture string }{
		{gpuTestFile(t, dir, "other.exe"), capture},
		{renderDocExe, capture},
		{exeDir, ""},
		{filepath.Join(dir, "missing", renderDocExe), ""},
		{renderdoc, "test.rdc"},
		{renderdoc, filepath.Join(dir, "missing.rdc")},
		{renderdoc, captureDir},
		{renderdoc, gpuTestFile(t, dir, "test.rdc.py")},
	} {
		if _, err := renderDocCommand(tc.path, tc.capture); err == nil {
			t.Errorf("accepted invalid arguments %+v", tc)
		}
	}
	if err := (&PerfService{}).OpenRenderDoc(renderdoc, "test.rdc"); err == nil {
		t.Fatal("launch ignored validation error")
	}
}
