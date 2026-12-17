package adbforward

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestUnityBinaryLogPreservesStackAndRecordBoundaries(t *testing.T) {
	var stream bytes.Buffer
	write := func(headerSize int, priority byte, tag, text string) {
		payload := append([]byte{priority}, []byte(tag+"\x00"+text+"\x00")...)
		header := make([]byte, headerSize)
		binary.LittleEndian.PutUint32(header[12:], 1700000000)
		binary.LittleEndian.PutUint32(header[16:], 456789000)
		binary.LittleEndian.PutUint16(header, uint16(len(payload)))
		if headerSize != 20 {
			binary.LittleEndian.PutUint16(header[2:], uint16(headerSize))
		}
		stream.Write(header)
		stream.Write(payload)
	}
	text := "error body\n\nGame.Hud:Apply()\nGame.Camera:LateUpdate(Single)\n" + strings.Repeat("x", 5000)
	write(28, 6, "Unity", text)
	write(24, 5, "Other", "ignored")
	write(20, 5, "Unity", "next warning")
	var times []int64
	if err := readTimedUnityLogs(bytes.NewReader(stream.Bytes()), func(_, _ string, ms int64) { times = append(times, ms) }); err != nil || len(times) != 2 || times[0] != 1700000000456 || times[1] != times[0] {
		t.Fatalf("invalid device times %v: %v", times, err)
	}
	var got [][2]string
	err := readUnityLogRecords(bytes.NewReader(stream.Bytes()), func(level, text string) { got = append(got, [2]string{level, text}) })
	if err != nil || len(got) != 2 || got[0] != ([2]string{"Error", text}) || got[1] != ([2]string{"Warning", "next warning"}) {
		t.Fatalf("records=%d err=%v", len(got), err)
	}
	if err = readUnityLogRecords(bytes.NewReader(stream.Bytes()[:stream.Len()-1]), func(string, string) {}); err == nil {
		t.Fatal("truncated record accepted")
	}
}

func TestParseUnityLog(t *testing.T) {
	if level, text, ok := parseUnityLog("W/Unity   ( 1234):  游戏日志"); !ok || level != "Warning" || text != " 游戏日志" {
		t.Fatalf("unexpected log entry: %q %q %t", level, text, ok)
	}
	if _, _, ok := parseUnityLog("E/OtherApp( 1234): noise"); ok {
		t.Fatal("unrelated logs must be ignored")
	}
}
