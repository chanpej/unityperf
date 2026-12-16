package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestReadOnlyMCPHidesAndRejectsMutation(t *testing.T) {
	for _, tool := range toolList(true, true) {
		if tool["name"] == "clear" || tool["name"] == "view" || tool["name"] == "export" {
			t.Fatal(tool)
		}
	}
	var out bytes.Buffer
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"clear","arguments":{"confirm":true}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"stats"}}`)
	if code := run([]string{"--read-only", "--example", "mcp"}, input, &out); code != 0 {
		t.Fatal(code)
	}
	if !strings.Contains(out.String(), "Unknown tool") || !strings.Contains(out.String(), `frameCount\":240`) {
		t.Fatal(out.String())
	}
}

func TestMCPDiscoveryAndSession(t *testing.T) {
	var out bytes.Buffer
	stream := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"example","arguments":{}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"slowest","arguments":{"limit":1}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"clear","arguments":{}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"unknown"}}
{"jsonrpc":"2.0","id":7,"method":"ping"}
`)
	if code := run([]string{"mcp"}, stream, &out); code != 0 {
		t.Fatal(code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 {
		t.Fatal(len(lines))
	}
	for i, line := range lines {
		var msg struct {
			ID     int
			Result struct {
				ProtocolVersion string
				Tools           []struct {
					Name        string
					InputSchema struct {
						Type       string
						Properties map[string]any
						Required   []string
					}
				}
				Content []struct{ Text string }
				IsError bool
			}
			Error *struct{ Code int }
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.ID != i+1 {
			t.Fatal(i, line)
		}
		r := msg.Result
		switch msg.ID {
		case 1:
			if r.ProtocolVersion != "2025-06-18" {
				t.Fatal(line)
			}
		case 2:
			if len(r.Tools) != len(toolList(false, false)) || len(toolList(true, false)) != len(r.Tools)+1 {
				t.Fatal(len(r.Tools))
			}
			for _, tool := range r.Tools {
				if tool.Name == "view" || tool.InputSchema.Type != "object" {
					t.Fatal(tool)
				}
				if tool.Name == "clear" && len(tool.InputSchema.Required) != 1 {
					t.Fatal(tool)
				}
			}
		case 3, 4, 5:
			if r.IsError != (msg.ID == 5) || len(r.Content) != 1 {
				t.Fatal(line)
			}
			if msg.ID == 4 && !strings.Contains(r.Content[0].Text, `"index":150`) {
				t.Fatal(line)
			}
		case 6:
			if msg.Error == nil || msg.Error.Code != -32602 {
				t.Fatal(line)
			}
		}
	}
}
