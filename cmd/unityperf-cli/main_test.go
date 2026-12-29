package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	ctl "unityperf/internal/capturectl"
)

func TestAgentStream(t *testing.T) {
	stream := strings.NewReader(`{"id":"s","command":"example"}
{"id":2,"command":"frame","args":{"index":150}}
nonsense
{"id":4,"command":"clear"}
{"id":5,"command":"stats"}
{"id":6,"command":"hotspots","args":{"start":150,"end":150,"limit":3}}
{"id":7,"command":"timeline","args":{"index":150,"context":true}}
`)
	var out bytes.Buffer
	if n := run([]string{"stdio"}, stream, &out); n != 0 {
		t.Fatal(n, out.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 {
		t.Fatal(len(lines))
	}
	for i, s := range lines {
		var r ctl.Result
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			t.Fatal(err)
		}
		if r.OK != (i != 2 && i != 3) {
			t.Fatal(i, r.Error)
		}
		if i == 1 && !strings.Contains(s, `"frameIndex":151`) {
			t.Fatal(s)
		}
		if i == 4 && !strings.Contains(s, `"frameCount":240`) {
			t.Fatal(s)
		}
		if i == 6 && len(r.Data.([]any)) != 7 {
			t.Fatal("timeline")
		}
	}
}

func TestOneShotAndExitCodes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.upac")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"schema"}, 0, `"indexBase":0`},
		{[]string{"--read-only", "--example", "stats"}, 0, `"frameCount":240`},
		{[]string{"--read-only", "clear", "--confirm"}, 2, "read_only"},
		{[]string{"--read-only", "log-copy", "--remote", "x"}, 2, "read_only"},
		{[]string{"--pid", "auto", "--example", "status"}, 2, "invalid_arguments"},
		{[]string{"help", "connect"}, 0, `"required":true`},
		{[]string{"--example", "export", "--path", file}, 0, `"bytes"`},
		{[]string{"--file", file, "slowest", "--limit=1"}, 0, `"index":150`},
		{[]string{"--example", "export", "--path", file}, 1, "exists"},
		{[]string{"--file", file, "--pid", "1", "clear"}, 2, "invalid_arguments"},
		{[]string{"connect", "--package", "com.example", "--serial", "abc"}, 2, "stdio"},
		{[]string{"--example", "frame", "--index", "bad"}, 2, "invalid_arguments"},
		{[]string{"--example", "stats", "--limit", "1"}, 2, "invalid_arguments"},
		{[]string{"--pid", "0", "status"}, 2, "invalid_arguments"},
		{[]string{"--example", "frames", "--limit", "2", "--limit", "3"}, 2, "invalid_arguments"},
		{[]string{"unknown"}, 2, "unknown_command"},
	} {
		var out bytes.Buffer
		n := run(tc.args, strings.NewReader(""), &out)
		if n != tc.code || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v: %d %s", tc.args, n, out.String())
		}
	}
}

func TestWebViewCommand(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.upac")
	call := func(want int, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code := run(args, strings.NewReader(""), &out); code != want {
			t.Fatalf("%v = %d: %s", args, code, out.String())
		}
		return out.String()
	}
	call(1, "web-view", "--path", file)
	call(2, "web-view")
	call(2, "web-view", "--path", file, "--other", "1")
	call(2, "--example", "web-view", "--path", file)
	call(2, "--read-only", "web-view", "--path", file)
	call(0, "--example", "export", "--path", file)
	for _, step := range []struct {
		args []string
		want string
	}{{nil, `"created":true`}, {nil, `"created":false`}, {[]string{"--force"}, `"created":true`}} {
		if out := call(0, append([]string{"web-view", "--path", file}, step.args...)...); !strings.Contains(out, step.want) {
			t.Fatal(out)
		}
	}
}
