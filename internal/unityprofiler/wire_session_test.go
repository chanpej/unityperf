package unityprofiler

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestWirelessSessionKeepsPartialHeaderAndPayload(t *testing.T) {
	reader, writer := net.Pipe()
	defer reader.Close()
	defer writer.Close()
	var data bytes.Buffer
	pixel := []byte{0xff, 0xd5, 0xa0, 0x66}
	body := bytes.Repeat(pixel, 524288)
	if err := WriteMessage(&data, frameDebugReplyID, body); err != nil {
		t.Fatal(err)
	}
	if err := WriteMessage(&data, MsgIDProfilerData, []byte("next")); err != nil {
		t.Fatal(err)
	}
	const idle = 15 * time.Millisecond
	go func() {
		// A gap longer than the idle timeout before byte 1 and during both
		// header and payload must not cause the next pixel to become a header.
		for _, part := range [][]byte{data.Next(7), data.Next(1024), data.Bytes()} {
			time.Sleep(3 * idle)
			if _, err := writer.Write(part); err != nil {
				return
			}
		}
	}()
	br := bufio.NewReaderSize(reader, 512)
	first, err := readSessionMessage(context.Background(), reader, br, idle, 3*time.Second)
	if err != nil || first.ID != frameDebugReplyID || !bytes.Equal(first.Body, body) {
		t.Fatalf("preview size %d error %v", len(first.Body), err)
	}
	next, err := readSessionMessage(context.Background(), reader, br, idle, 3*time.Second)
	if err != nil || next.ID != MsgIDProfilerData || string(next.Body) != "next" {
		t.Fatalf("next message: %+v %v", next, err)
	}
}

func TestWirelessSessionBoundsIncompleteMessage(t *testing.T) {
	for _, cut := range []int{8, ConnHeaderSize + 3} {
		reader, writer := net.Pipe()
		var data bytes.Buffer
		if err := WriteMessage(&data, frameDebugReplyID, make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = writer.Write(data.Next(cut)) }()
		_, err := readSessionMessage(context.Background(), reader, bufio.NewReader(reader), time.Second, 80*time.Millisecond)
		reader.Close()
		writer.Close()
		if !isTimeout(err) || errors.Is(err, ErrBadMagic) {
			t.Fatalf("cut %d: %v", cut, err)
		}
	}
}

func TestWirelessSessionCloseInterruptsPartialMessage(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	s := NewSession()
	s.conn = reader
	s.cancel = cancel
	s.done = done
	go s.readLoop(ctx, reader, bufio.NewReader(reader), nil, nil, nil, nil, done)
	var data bytes.Buffer
	if err := WriteMessage(&data, frameDebugReplyID, make([]byte, 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(data.Next(ConnHeaderSize + 4)); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = bytes.NewBuffer(nil).ReadFrom(writer) }()
	ended := make(chan struct{})
	go func() { s.Close(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("close blocked on partial preview")
	}
}
