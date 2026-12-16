package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderDocReadRepliesAndCleanup(t *testing.T) {
	p := &PerfService{}
	w := &replayWorker{dir: t.TempDir(), done: make(chan struct{}), stop: make(chan struct{})}
	p.replay.current = w
	session := filepath.Base(w.dir)
	p.CloseRenderDocReplay("another-session")
	if _, err := p.ReadRenderDocEvent("another-session", 1, ""); err == nil {
		t.Fatal("stale session")
	}
	const id = "18446744073709551611"
	for i := 1; i <= 2; i++ {
		reply := map[string]any{"seq": i, "eventId": 33, "textureId": id, "groups": []any{}}
		if i == 1 {
			reply["error"] = "no such event"
		}
		data, _ := json.Marshal(reply)
		if err := os.WriteFile(filepath.Join(w.dir, "reply.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		event, err := p.ReadRenderDocEvent(session, 33, id)
		if i == 1 && (err == nil || !strings.Contains(err.Error(), "no such event")) {
			t.Fatal(err)
		}
		if i == 2 && (err != nil || event.TextureID != id || event.EventID != 33) {
			t.Fatal(event, err)
		}
		query, err := os.ReadFile(filepath.Join(w.dir, "query.json"))
		if err != nil || !strings.Contains(string(query), id) {
			t.Fatal(string(query), err)
		}
		if err = os.Remove(filepath.Join(w.dir, "query.json")); err != nil {
			t.Fatal(err)
		}
	}
	close(w.done)
	p.CloseRenderDocReplay(session)
	if _, err := os.Stat(w.dir); !os.IsNotExist(err) {
		t.Fatal("job files not removed")
	}
	if _, err := p.ReadRenderDocEvent(session, 33, id); err == nil {
		t.Fatal("closed session")
	}
}

func TestReplayWaitStops(t *testing.T) {
	w := &replayWorker{dir: t.TempDir(), done: make(chan struct{}), stop: make(chan struct{})}
	if err := w.wait("index.json", nil, 5*time.Millisecond); err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal(err)
	}
	close(w.stop)
	if err := w.wait("index.json", nil, time.Minute); err == nil || !strings.Contains(err.Error(), "关闭") {
		t.Fatal(err)
	}
}

func TestRenderDocReplayLocal(t *testing.T) {
	path := os.Getenv("UNITYPERF_TEST_RDC_FILE")
	if path == "" {
		t.Skip("requires a locally replayable capture")
	}
	p := &PerfService{}
	index, err := p.OpenRenderDocReplay("", path)
	if err != nil {
		t.Fatal(err)
	}
	defer p.CloseRenderDocReplay(index.Session)
	if len(index.Actions) == 0 || len(index.Textures) == 0 {
		t.Fatal("empty capture")
	}
	event, err := p.ReadRenderDocEvent(index.Session, index.DefaultEvent, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(event.Groups) == 0 || !strings.HasPrefix(event.Image, "data:image/") {
		t.Fatalf("no output: %s", event.Message)
	}
	t.Log(index.API, index.Frame, len(index.Actions), len(index.Textures), event.EventID, len(event.Groups), len(event.Image))
	if os.Getenv("UNITYPERF_EXPECT_NATIVE") == "1" {
		if len(event.APIEvents) == 0 || len(event.Shaders) == 0 || len(event.Mesh) < 3 || event.MeshTopology == "" {
			t.Fatal("missing native draw data")
		}
		t.Logf("native mesh %d, topology %s, calls %d, shaders %d", len(event.Mesh), event.MeshTopology, len(event.APIEvents), len(event.Shaders))
	}
	if _, err = p.ReadRenderDocEvent(index.Session, index.DefaultEvent, "invalid"); err == nil {
		t.Fatal("accepted invalid texture")
	}
	next, err := p.ReadRenderDocEvent(index.Session, index.Actions[0].EventID, event.TextureID)
	if err != nil || next.EventID != index.Actions[0].EventID || next.TextureID != event.TextureID {
		t.Fatal("could not switch draw", err)
	}
}
