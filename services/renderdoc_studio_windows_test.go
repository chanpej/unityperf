//go:build windows

package services

import (
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"os"
	"runtime"
	"testing"
	"time"
)

// Only run when an operator supplies a local GPU capture. Use a separate
// invisible window with its own message loop, never a user's open workspace.
func TestStudioEmbeddedReplay(t *testing.T) {
	path := os.Getenv("UNITYPERF_TEST_STUDIO")
	if path == "" {
		t.Skip("requires RenderDoc and an RDC")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	host := w32.CreateWindowEx(0, class, nil, w32.WS_POPUP, 0, 0, 1440, 900, 0, 0, 0, nil)
	if host == 0 {
		t.Fatal("missing test host")
	}
	defer w32.DestroyWindow(host)
	p := &PerfService{}
	state, err := p.studio.open(discoverRenderDoc().Standard, path, 202, 0.1, uintptr(host))
	if err != nil {
		t.Fatal(err)
	}
	defer p.CloseRenderDocStudio(state.Session)
	poll := func(phase, panel string, timeout time.Duration) {
		t.Helper()
		end := time.Now().Add(timeout)
		for time.Now().Before(end) {
			var msg w32.MSG
			for w32.PeekMessage(&msg, 0, 0, 0, w32.PM_REMOVE) {
				w32.TranslateMessage(&msg)
				w32.DispatchMessage(&msg)
			}
			state, err = p.RenderDocStudioUpdate(state.Session, 0, "")
			if err != nil || state.Phase == "error" || state.Message != "" {
				t.Fatal(state, err)
			}
			if state.Phase == phase && (panel == "" || state.Panel == panel) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("timeout", phase, panel, state)
	}
	poll("ready", "", 35*time.Second)
	t.Log(state)
	if state.EventID != 202 || w32.GetWindow(host, w32.GW_CHILD) == 0 {
		t.Fatal("missing selected event or embedded Qt window")
	}
	for _, panel := range []string{"mesh", "pipeline", "api", "resources", "stats", "counters", "events", "timeline", "comments", "messages", "diagnostics", "python", "texture"} {
		if _, err := p.RenderDocStudioUpdate(state.Session, 0.12, panel); err != nil {
			t.Fatal(err)
		}
		poll("ready", panel, 6*time.Second)
		t.Log("displayed", panel)
	}
	p.studio.job.signal("close")
	poll("closed", "", 6*time.Second)
	// Keep processing synchronous Win32 parent messages during Qt teardown.
	end := time.Now().Add(8 * time.Second)
	for time.Now().Before(end) {
		select {
		case <-p.studio.job.done:
			return
		default:
		}
		var msg w32.MSG
		for w32.PeekMessage(&msg, 0, 0, 0, w32.PM_REMOVE) {
			w32.TranslateMessage(&msg)
			w32.DispatchMessage(&msg)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("embedded process did not exit")
}
