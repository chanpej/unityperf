package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzeRenderDocEventRoutesCommands(t *testing.T) {
	p := &PerfService{}
	dir := t.TempDir()
	session := filepath.Base(dir)
	p.replay.current = &replayWorker{dir: dir, done: make(chan struct{}), stop: make(chan struct{})}
	for _, item := range [][2]string{{"other", "{}"}, {"shader", "null"}, {"pixel", "[]"}, {"counters", "{"}} {
		if _, err := p.AnalyzeRenderDocEvent(session, 123, item[0], item[1]); err == nil {
			t.Fatal(item)
		}
	}
	if _, err := p.AnalyzeRenderDocEvent("other", 123, "shader", "{}"); err == nil {
		t.Fatal("stale session")
	}
	if err := os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"seq":1,"data":{"checked":3}}`), 0600); err != nil {
		t.Fatal(err)
	}
	response, err := p.AnalyzeRenderDocEvent(session, 123, "pixel", `{"seq":4,"tool":"invalid","eventId":33,"textureId":"9900111122223333444","x":11,"y":22}`)
	if err != nil || response != `{"checked":3}` {
		t.Fatal(response, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "query.json"))
	var q map[string]any
	if err != nil || json.Unmarshal(data, &q) != nil || q["seq"] != float64(1) || q["eventId"] != float64(123) || q["tool"] != "pixel" || q["textureId"] != "9900111122223333444" {
		t.Fatalf("%s %v", data, err)
	}
}

// Set UNITYPERF_TEST_GPU_TOOLS to an RDC with a triangle covering the
// center of the last color output. No device or live capture is needed.
func TestAdvancedReplayLocal(t *testing.T) {
	path := os.Getenv("UNITYPERF_TEST_GPU_TOOLS")
	if path == "" {
		t.Skip("requires a local capture")
	}
	p := &PerfService{}
	index, err := p.OpenRenderDocReplay("builtin", path)
	if err != nil {
		t.Fatal(err)
	}
	defer p.CloseRenderDocReplay(index.Session)
	for _, draw := range index.Actions {
		if draw.Kind != "dispatch" {
			continue
		}
		report, err := p.AnalyzeRenderDocEvent(index.Session, draw.EventID, "shader", `{"stage":"compute","trace":true,"groupX":1,"threadX":2}`)
		if err != nil {
			t.Fatal(err)
		}
		var trace struct {
			Supported bool
			Steps     []json.RawMessage
			Reason    string
		}
		if err = json.Unmarshal([]byte(report), &trace); err != nil {
			t.Fatal(err)
		}
		t.Log("compute", index.API, draw.EventID, trace.Supported, len(trace.Steps), trace.Reason)
		if !trace.Supported || len(trace.Steps) < 2 {
			t.Error("no compute steps")
		}
		if len(index.Textures) == 0 {
			if index.DefaultEvent != draw.EventID {
				t.Error("compute capture did not open on dispatch")
			}
			return
		}
		break
	}
	event, err := p.ReadRenderDocEvent(index.Session, index.DefaultEvent, "")
	if err != nil {
		t.Fatal(err)
	}
	var tex RenderDocTexture
	for _, v := range index.Textures {
		if v.ID == event.TextureID {
			tex = v
		}
	}
	if tex.ID == "" {
		t.Fatal("missing output texture")
	}
	t.Log(index.API, index.Frame, index.DefaultEvent, tex)
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		req, _ := json.Marshal(args)
		got, err := p.AnalyzeRenderDocEvent(index.Session, index.DefaultEvent, tool, string(req))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		var result map[string]any
		if err := json.Unmarshal([]byte(got), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	x, y := tex.Width/2, tex.Height/2
	pixel := call("pixel", map[string]any{"textureId": tex.ID, "x": x, "y": y})
	rows := pixel["rows"].([]any)
	t.Log("history", pixel["mode"], pixel["checked"], len(rows))
	if len(rows) > 0 {
		t.Log(rows[0])
	}
	if index.API == "D3D11" && (pixel["mode"] != "native" || len(rows) == 0) {
		t.Error("no native history")
	}
	observed := call("pixel", map[string]any{"textureId": tex.ID, "x": x, "y": y, "observe": true})
	t.Log("observed", observed["checked"], observed["rows"])
	if observed["mode"] != "observed" || len(observed["rows"].([]any)) == 0 {
		t.Error("no observed change")
	}
	for _, stage := range []string{"pixel", "vertex"} {
		shader := call("shader", map[string]any{"stage": stage, "trace": true, "x": x, "y": y, "vertex": 0, "instance": 0})
		steps := shader["steps"].([]any)
		t.Log(stage, "supported", shader["supported"], "steps", len(steps), "reason", shader["reason"])
		if shader["supported"] == true && len(steps) < 2 {
			t.Fatal("no steps")
		}
		if index.API == "D3D11" && shader["supported"] != true {
			t.Error("no D3D11 debug info")
		}
		if index.API == "OpenGLES" && (shader["supported"] != false || shader["reason"] == "") {
			t.Error("invalid GL capability")
		}
	}
	catalog := call("counters", map[string]any{})
	counters := catalog["counters"].([]any)
	t.Log("GPU", catalog["vendor"], "counters", len(counters))
	if len(counters) > 0 {
		ids := []any{}
		for _, counter := range counters[:min(4, len(counters))] {
			ids = append(ids, counter.(map[string]any)["id"])
		}
		result := call("counters", map[string]any{"counterIds": ids})
		samples := result["rows"].([]any)
		t.Log("samples", len(samples))
		if len(samples) > 0 {
			t.Log(samples[0])
		} else {
			t.Error("no measurement returned")
		}
	}
	again, err := p.ReadRenderDocEvent(index.Session, index.DefaultEvent, "")
	if err != nil || again.TextureID != event.TextureID || again.Image != event.Image {
		t.Fatal("event changed", err)
	}
}
