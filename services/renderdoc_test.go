package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderDocGuards(t *testing.T) {
	p := NewPerfService()
	defer p.ServiceShutdown()
	if p.RenderDocStatus().Phase != "idle" || p.TriggerRenderDoc() == nil {
		t.Fatal("unexpected idle state")
	}
	p.wantLive = true
	if err := p.StartRenderDoc("", "USB1", "com.example.game", false); err == nil || !strings.Contains(err.Error(), "Unity") {
		t.Fatal(err)
	}
	p.wantLive = false
	if err := p.StartRenderDoc("", "USB1", "", false); err == nil || !strings.Contains(err.Error(), "包名") {
		t.Fatal(err)
	}
	p.renderDoc.launching = true
	if _, err := p.ConnectUSB("USB1", "com.example.game"); err == nil || !strings.Contains(err.Error(), "RenderDoc") {
		t.Fatal(err)
	}
	if _, err := p.Connect("127.0.0.1", 30001); err == nil || !strings.Contains(err.Error(), "RenderDoc") {
		t.Fatal(err)
	}
	if err := p.StartAutoconnect(37100); err == nil || !strings.Contains(err.Error(), "RenderDoc") {
		t.Fatal(err)
	}
	p.renderDoc.launching = false
	exe := gpuTestFile(t, t.TempDir(), renderDocExe)
	if err := p.StartRenderDoc(exe, "USB1", "com.example.game", true); err == nil || !strings.Contains(err.Error(), "通用版") {
		t.Fatal(err)
	}
}

func TestRenderDocRequirements(t *testing.T) {
	app := GPUTarget{APILevel: 29, Running: true}
	if renderDocRequirements(app, false) == nil || renderDocRequirements(app, true) != nil {
		t.Fatal("attach and restart have different prerequisites")
	}
	app.Running = false
	app.Debuggable = true
	if renderDocRequirements(app, true) == nil || renderDocRequirements(app, false) == nil {
		t.Fatal("not running or missing launcher")
	}
	app.Activity = "com.example.Main"
	if err := renderDocRequirements(app, false); err != nil {
		t.Fatal(err)
	}
	app.APILevel = 22
	if renderDocRequirements(app, false) == nil {
		t.Fatal("Android 5")
	}
}

func TestRenderDocSessionCommandsAndCaptures(t *testing.T) {
	p := &PerfService{}
	r := &p.renderDoc
	r.dir, r.output = t.TempDir(), t.TempDir()
	r.state = RenderDocState{Active: true, Phase: "connecting", Serial: "USB1", PackageID: "com.example.game"}
	r.launching = true
	if p.StartRenderDoc("", "USB1", "com.example.game", true) == nil {
		t.Fatal("allowed concurrent session")
	}
	read := func(json string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.dir, "state.json"), []byte(json), 0600); err != nil {
			t.Fatal(err)
		}
		r.readLocked()
	}
	ready := `{"phase":"ready","api":"OpenGLES","version":"1.34"}`
	read(ready)
	if r.launching || r.state.Serial != "USB1" || r.state.PackageID != "com.example.game" {
		t.Fatal(r.state)
	}
	if err := p.TriggerRenderDoc(); err != nil {
		t.Fatal(err)
	}
	read(ready)
	if p.TriggerRenderDoc() == nil || r.state.Phase != "capturing" {
		t.Fatal("trigger must wait for acknowledgement")
	}
	if err := os.Remove(filepath.Join(r.dir, "trigger")); err != nil {
		t.Fatal(err)
	}
	read(`{"phase":"copying"}`)
	read(`{"phase":"ready","captures":[{"name":"../unexpected.rdc"}]}`)
	if r.state.Phase != "copying" || p.TriggerRenderDoc() == nil {
		t.Fatal("accepted out-of-directory capture")
	}
	saved := `{"phase":"ready","captures":[{"name":"frame-4-1.rdc","frame":4,"size":512,"api":"OpenGLES"}]}`
	read(saved)
	if len(r.state.Captures) != 1 || r.state.Captures[0].Path != filepath.Join(r.output, "frame-4-1.rdc") {
		t.Fatal(r.state)
	}
	if err := p.StopRenderDoc(); err != nil {
		t.Fatal(err)
	}
	read(saved)
	if !gpuRegularFile(filepath.Join(r.dir, "stop")) || r.state.Phase != "stopping" || p.TriggerRenderDoc() == nil {
		t.Fatal(r.state)
	}
}

// Explicit opt-in only. The restart mode stops the selected Android application.
func TestRenderDocAndroid(t *testing.T) {
	mode := os.Getenv("UNITYPERF_TEST_RENDERDOC")
	if mode != "restart" && mode != "attach" {
		t.Skip("requires an authorised Android game and RenderDoc")
	}
	serial, pkg := os.Getenv("UNITYPERF_TEST_GPU_SERIAL"), os.Getenv("UNITYPERF_TEST_GPU_PACKAGE")
	p := NewPerfService()
	defer p.ServiceShutdown()
	if err := p.StartRenderDoc("", serial, pkg, mode == "attach"); err != nil {
		t.Fatal(err)
	}
	wait := func(n int) {
		t.Helper()
		end := time.Now().Add(160 * time.Second)
		phase := ""
		for time.Now().Before(end) {
			state := p.RenderDocStatus()
			if state.Phase != phase {
				t.Log(state)
				phase = state.Phase
			}
			if !state.Active || state.Phase == "error" {
				t.Fatal(state)
			}
			if phase == "ready" && len(state.Captures) == n {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatal("timed out", p.RenderDocStatus())
	}
	wait(0)
	// A local replay must not restart ADB and drop this Android capture.
	if path := os.Getenv("UNITYPERF_TEST_RDC_FILE"); path != "" {
		index, err := p.OpenRenderDocReplay("", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.ReadRenderDocEvent(index.Session, index.DefaultEvent, "")
		p.CloseRenderDocReplay(index.Session)
		if err != nil {
			t.Fatal(err)
		}
		t.Log("replayed frame", index.Frame, "while connected")
	}
	time.Sleep(4 * time.Second)
	if err := p.TriggerRenderDoc(); err != nil {
		t.Fatal(err)
	}
	wait(1)
	p.shutdownRenderDoc()
	saved := p.RenderDocStatus()
	if saved.Active || saved.Phase != "stopped" || len(saved.Captures) != 1 {
		t.Fatal(saved)
	}
	frame := saved.Captures[0]
	if stat, err := os.Stat(frame.Path); err != nil || stat.Size() != frame.Size || frame.Size < 1 || frame.API == "" {
		t.Fatal(frame, err)
	}
	t.Log(saved)
}
