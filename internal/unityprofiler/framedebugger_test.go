package unityprofiler

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"testing"
	"time"
)

func TestFrameDebuggerCaptureReleasesPlayer(t *testing.T) {
	client, player := net.Pipe()
	defer client.Close()
	defer player.Close()
	s := NewSession()
	s.conn = client
	done := make(chan error, 1)
	go func() {
		first, e := ReadMessage(player)
		if e != nil {
			done <- e
			return
		}
		if first.ID != frameDebugCommandID || len(first.Body) != 8 || binary.LittleEndian.Uint32(first.Body) != 22 || first.Body[4] != 0 {
			t.Error("invalid enable")
		}
		payload := make([]byte, 24)
		payload[0] = 22
		payload[4] = 5
		payload[20] = 1
		payload = append(payload, 4, 0, 0, 0, 'M', 'e', 's', 'h', 9, 0, 0, 0)
		s.receiveRenderEvents(client, Message{ID: frameDebugReplyID, Body: payload})
		last, e := ReadMessage(player)
		if e == nil && (len(last.Body) != 8 || last.Body[4] != 1) {
			t.Error("missing release")
		}
		done <- e
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	events, e := s.CaptureRenderEvents(ctx)
	if e != nil || len(events) != 1 || events[0].Name != "Mesh" || events[0].Kind != 9 {
		t.Fatalf("%v %v", events, e)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
}
func TestFrameDebuggerTruncatedList(t *testing.T) {
	data := make([]byte, 32)
	data[0] = 22
	data[4] = 5
	data[20] = 1
	data[24] = 255
	if _, err := decodeRenderEvents(data); err == nil {
		t.Fatal("accepted truncated event")
	}
}

func TestRenderLimitCommandsAndRelease(t *testing.T) {
	host, player := net.Pipe()
	defer host.Close()
	defer player.Close()
	s := NewSession()
	s.conn = host
	s.debugConn = host
	s.debugCount = 3
	if err := s.SetRenderLimit(4); err == nil {
		t.Fatal("accepted out-of-range limit")
	}
	result := make(chan error, 1)
	go func() {
		if err := s.SetRenderLimit(2); err != nil {
			result <- err
			return
		}
		result <- s.EndRenderDebug()
	}()
	step, err := ReadMessage(player)
	if err != nil || step.ID != frameDebugCommandID || len(step.Body) != 12 || binary.LittleEndian.Uint32(step.Body[4:]) != 2 || binary.LittleEndian.Uint32(step.Body[8:]) != 2 {
		t.Fatalf("step: %+v, %v", step, err)
	}
	release, err := ReadMessage(player)
	if err != nil || len(release.Body) != 8 || release.Body[4] != 1 {
		t.Fatalf("release: %+v, %v", release, err)
	}
	if err = <-result; err != nil {
		t.Fatal(err)
	}
	if s.SetRenderLimit(1) == nil {
		t.Fatal("accepted step after release")
	}
}

func TestDebugVersion21Negotiation(t *testing.T) {
	host, player := net.Pipe()
	defer host.Close()
	defer player.Close()
	_ = player.SetDeadline(time.Now().Add(3 * time.Second))
	s := NewSession()
	s.conn = host
	result := make(chan error, 1)
	go func() {
		_, err := s.BeginRenderDebug(context.Background())
		if err == nil {
			err = s.SetRenderLimit(1)
		}
		if err == nil {
			err = s.EndRenderDebug()
		}
		result <- err
	}()
	check := func(version, op byte) {
		t.Helper()
		m, e := ReadMessage(player)
		if e != nil || len(m.Body) < 8 || m.Body[0] != version || m.Body[4] != op {
			t.Fatalf("command: %+v %v", m, e)
		}
	}
	check(22, 0)
	reason := []byte("Incompatible Frame Debugger versions - player version was 21, editor version was 22")
	refused := make([]byte, 12)
	refused[0] = 22
	refused[4] = 7
	refused[8] = byte(len(reason))
	s.receiveRenderEvents(host, Message{Body: append(refused, reason...)})
	check(21, 0)
	list := make([]byte, 32)
	list[0] = 21
	list[4] = 5
	list[20] = 1
	s.receiveRenderEvents(host, Message{Body: list})
	check(21, 2)
	check(21, 1)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestAndroidPlayerRender(t *testing.T) {
	host := os.Getenv("UNITYPERF_TEST_ANDROID_PLAYER")
	if host == "" {
		t.Skip("requires a running Android development player")
	}
	s := NewSession()
	hs, err := s.Connect(host, 55000, nil, func(e error) { t.Logf("closed: %v", e) })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	events, err := s.BeginRenderDebug(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.EndRenderDebug()
	t.Logf("%s, %d events", hs.UnityVersion, len(events))
	if len(events) < 1 {
		t.Fatal("empty capture")
	}
	limit := max(1, len(events)/2)
	if err = s.SetRenderLimit(limit); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		d, e := s.RenderDetail(limit)
		if e != nil {
			t.Fatal(e)
		}
		if d != nil {
			t.Logf("event %d target %dx%d image bytes %d", d.Limit, d.TargetWidth, d.TargetHeight, len(d.Output))
			if d.Output != "" {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("no preview for %d", limit)
}
