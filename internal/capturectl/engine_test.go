package capturectl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"unityperf/services"
)

func TestSchemaRejectsInvalidParameters(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Catalog {
		if seen[c.Name] || c.Description == "" || c.Effect == "" {
			t.Fatal(c.Name)
		}
		seen[c.Name] = true
	}
	for _, input := range []Request{
		{Command: "clear"}, {Command: "clear", Args: Args{"confirm": false}},
		{Command: "frame", Args: Args{"index": -1}},
		{Command: "hotspots", Args: Args{"limit": "1.5"}},
		{Command: "view", Args: Args{"page": "bad"}},
		{Command: "open", Args: Args{"path": false}},
		{Command: "rdc-shader", Args: Args{"stage": "text"}},
		{Command: "rdc-counters", Args: Args{"ids": "a,3"}},
		{Command: "status", Args: Args{"typo": 1}},
		{Command: "gpu-restart", Args: Args{"serial": "invalid", "package": "com.example", "confirm": false}},
		{Command: "export", Args: Args{"path": "  "}},
	} {
		c, ok := Find(input.Command)
		if !ok {
			t.Fatal(input.Command)
		}
		if _, err := Normalize(c, input.Args); err == nil {
			t.Fatal(input)
		}
	}
	for _, s := range []string{`{}`, `{"command":"clear","args":{},"flag":"bad"}`, `{"command":"clear"}{}`, `null`} {
		if _, bad := Decode([]byte(s)); bad == nil {
			t.Fatal(s)
		}
	}
}

func TestDesktopCommands(t *testing.T) {
	p := services.NewPerfService()
	defer p.ServiceShutdown()
	updates := make(chan Args, 20)
	l, err := ListenDesktop(p, t.TempDir(), func(a Args) { updates <- a })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	request := func(cmd string, args Args) Result {
		t.Helper()
		r := Call(os.Getpid(), Request{Command: cmd, ID: json.RawMessage(`"job"`), Args: args}, 5*time.Second)
		if string(r.ID) != `"job"` {
			t.Fatal(r)
		}
		return r
	}
	success := func(cmd string, args Args) any {
		t.Helper()
		r := request(cmd, args)
		if !r.OK {
			t.Fatal(cmd, r.Error)
		}
		return r.Data
	}
	success("example", nil)
	if v := <-updates; !v.flag("reset") {
		t.Fatal(v)
	}
	if p.FrameCount() != 240 {
		t.Fatal(p.Status())
	}
	if r := request("analyze", nil); r.OK || r.Error == nil || r.Error.Code != "unknown_command" {
		t.Fatalf("removed command was not rejected: %+v", r)
	}
	if got := success("stats", nil).(map[string]any)["frameCount"].(json.Number).String(); got != "240" {
		t.Fatalf("stats returned %s frames, want 240", got)
	}
	rows := success("slowest", Args{"limit": 1}).([]any)
	peak := rows[0].(map[string]any)
	if peak["index"].(json.Number).String() != "150" || peak["frameIndex"].(json.Number).String() != "151" {
		t.Fatal(peak)
	}
	for _, name := range []string{"frame", "timeline", "hierarchy"} {
		success(name, Args{"index": 150})
	}
	success("view", Args{"page": "tracks", "index": 150, "tab": "timeline"})
	if v := <-updates; v.num("index", 0) != 150 || v.str("page") != "tracks" {
		t.Fatal(v)
	}
	if request("frame", Args{"index": 240}).OK || request("view", Args{"page": "tracks", "follow": true, "index": 1}).OK {
		t.Fatal("invalid range")
	}
	path := filepath.Join(t.TempDir(), "测试 用例.upac")
	split := success("export", Args{"path": filepath.Dir(path), "split": true, "include": "frames"}).(map[string]any)
	names := split["paths"].([]any)
	if split["sessionId"] == "" || len(names) != 1 || filepath.Dir(names[0].(string)) != filepath.Dir(path) {
		t.Fatalf("bad split export: %v", split)
	}
	success("export", Args{"path": path, "include": "frames"})
	if r := request("export", Args{"path": path}); r.OK || r.Error.Code != "exists" {
		t.Fatal(r)
	}
	if r := request("open", Args{"path": path}); r.OK || r.Error.Code != "confirmation_required" {
		t.Fatal(r)
	}
	if request("clear", nil).OK || p.FrameCount() != 240 {
		t.Fatal("data loss")
	}
	success("clear", Args{"confirm": true})
	success("open", Args{"path": path})
	if p.FrameCount() != 240 {
		t.Fatal(p.Status())
	}
	success("live", nil)
	if p.FrameCount() != 0 {
		t.Fatal(p.Status())
	}
}

func TestWaitDoesNotBlockStatus(t *testing.T) {
	p := services.NewPerfService()
	defer p.ServiceShutdown()
	e := NewEngine(p, nil)
	defer e.Close()
	done := make(chan Result, 1)
	go func() { done <- e.Execute(Request{Command: "wait", Args: Args{"frames": 240, "seconds": 2}}) }()
	time.Sleep(20 * time.Millisecond)
	if !e.Execute(Request{Command: "example"}).OK {
		t.Fatal("failed")
	}
	if r := <-done; !r.OK {
		t.Fatal(r)
	}
}
