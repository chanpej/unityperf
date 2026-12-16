package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStudioScopeAndCommands(t *testing.T) {
	p := &PerfService{}
	job := &studioJob{dir: t.TempDir(), state: RenderDocStudioStatus{Session: "example", Phase: "ready"}, done: make(chan struct{})}
	p.studio.job = job
	if _, err := p.RenderDocStudioUpdate("wrong", 0, "mesh"); err == nil {
		t.Fatal("accepted stale client")
	}
	for _, key := range []string{"../outside", "foo", "mesh/../texture"} {
		if _, err := p.RenderDocStudioUpdate("example", 0, key); err == nil {
			t.Fatal(key)
		}
	}
	if _, err := p.RenderDocStudioUpdate("example", 1, "texture"); err == nil {
		t.Fatal("invalid placement")
	}
	if _, err := p.RenderDocStudioUpdate("example", 0.12, "texture"); err != nil {
		t.Fatal(err)
	}
	if !gpuRegularFile(filepath.Join(job.dir, "show-texture")) {
		t.Fatal("panel command missing")
	}
	if err := os.WriteFile(filepath.Join(job.dir, "status.json"), []byte(`{"session":"other","eventId":91,"phase":"ready","modified":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := p.RenderDocStudioUpdate("example", 0, "")
	if err != nil || state.Session != "example" || state.EventID != 91 || !state.Modified {
		t.Fatal(state, err)
	}
	p.CloseRenderDocStudio("other")
	p.CloseRenderDocStudio("")
	if p.studio.job == nil {
		t.Fatal("closed wrong session")
	}
	p.CloseRenderDocStudio("example")
	if p.studio.job != nil || !gpuRegularFile(filepath.Join(job.dir, "close")) {
		t.Fatal("expected close")
	}
}
