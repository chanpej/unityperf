package unityprofiler

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net"
	"os"
	"strings"
	"testing"
)

func TestDeviceRenderDetail(t *testing.T) {
	path := os.Getenv("UNITYPERF_RENDER_REPLY")
	if path == "" {
		t.Skip("requires a recorded v22 event detail")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession()
	s.conn, _ = net.Pipe()
	defer s.conn.Close()
	s.debugConn = s.conn
	s.receiveRenderEvents(s.conn, Message{Body: body, ID: frameDebugReplyID})
	prefix, _, err := renderPrefix(body)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.RenderDetail(prefix.Limit)
	if err != nil || d == nil {
		t.Fatalf("%v %v", d, err)
	}
	if d.ParameterError != "" || len(d.Groups) < 1 {
		t.Fatalf("invalid parameters %q", d.ParameterError)
	}
	for _, g := range d.Groups {
		t.Logf("%s: %d", g.Name, len(g.Rows))
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(d.Output, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if absent, _ := s.RenderDetail(prefix.Limit + 1); absent != nil {
		t.Fatal("wrong event displayed")
	}
	t.Logf("event %d, %v, %s, vertices=%d indices=%d", d.Limit, img.Bounds(), d.Shader, d.Vertices, d.Indices)
}
func TestTruncatedRenderDetail(t *testing.T) {
	if _, _, err := renderPrefix(make([]byte, 8)); err == nil {
		t.Fatal("invalid header accepted")
	}
	data := make([]byte, 100)
	data[0] = 22
	data[4] = 6
	data[8] = 255
	if _, _, err := renderPrefix(data); err == nil {
		t.Fatal("invalid string accepted")
	}
}

func TestRenderPropertyGroupsRejectTruncation(t *testing.T) {
	for _, size := range []int{0, 20, 60} {
		if _, err := readRenderGroups(make([]byte, size), 0); err == nil {
			t.Fatalf("accepted %d bytes", size)
		}
	}
}
