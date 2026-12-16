package unityprofiler

import (
	"bytes"
	"net"
	"testing"
	"time"
)

// Editor 2022.3.62f3c1 emitted these messages for the two independent switches.
func TestDeepProfileCommand(t *testing.T) {
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	peer.SetDeadline(time.Now().Add(4 * time.Second))
	s := NewSession()
	s.conn = conn
	if err := s.SetProfilerOptions(true, false); err == nil {
		t.Fatal("unsupported player accepted")
	}
	s.handshake.DeepProfilerSupported = true
	for _, tc := range []struct {
		deep, stacks bool
		id           string
		mode         uint32
	}{
		{true, false, "fbc055c02dd494c8bb8283a0487626d2", 1},
		{true, true, MsgIDProfilerSetup.String(), CallstackFlagsDefault},
		{false, true, "fbc055c02dd494c8bb8283a0487626d2", 0},
	} {
		done := make(chan error, 1)
		go func() { done <- s.SetProfilerOptions(tc.deep, tc.stacks) }()
		msg, err := ReadMessage(peer)
		if err != nil || msg.ID.String() != tc.id || !bytes.Equal(msg.Body, EncodeCallstackFlags(tc.mode)) {
			t.Fatalf("message %+v err %v", msg, err)
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		if deep, stacks := s.ProfilerOptions(); deep != tc.deep || stacks != tc.stacks {
			t.Fatal("actual switches differ")
		}
	}
	peer.Close()
	if s.SetProfilerOptions(true, true) == nil {
		t.Fatal("write on closed pipe succeeded")
	}
	if deep, _ := s.ProfilerOptions(); deep {
		t.Fatal("failed switch persisted")
	}
}
