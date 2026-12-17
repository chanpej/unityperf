package upac

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
)

func TestLogOnlyArchiveAndInvalidRecords(t *testing.T) {
	logs := LogTrack{Dropped: 3, Entries: []UnityLog{
		{ID: 5, ReceivedAt: 1000, DeviceAt: 650, History: true, Level: "Warning", Text: "早期记录"},
		{ID: 7, ReceivedAt: 1001, Level: "Exception", Text: "场景切换\n" + strings.Repeat("Game.Load()\n", 500), ClockEpoch: 2, LastFrameIndex: "0"},
	}}
	var buf bytes.Buffer
	if err := Encode(&buf, File{Logs: logs}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if v := binary.LittleEndian.Uint16(data[4:]); v != 6 {
		t.Fatal(v)
	}
	got, err := Decode(bytes.NewReader(data))
	if err != nil || !reflect.DeepEqual(got.Logs, logs) {
		t.Fatalf("decode failed: %v", err)
	}
	metaEnd := 20 + int(binary.LittleEndian.Uint32(data[16:]))
	for _, offset := range []int{4, 6, metaEnd, metaEnd + 12} {
		bad := bytes.Clone(data)
		binary.LittleEndian.PutUint32(bad[offset:], 0xffffffff)
		if _, err = Decode(bytes.NewReader(bad)); err == nil {
			t.Fatalf("accepted invalid header at %d", offset)
		}
	}
	for _, bad := range [][]byte{data[:len(data)-1], append(bytes.Clone(data), 42)} {
		if _, err = Decode(bytes.NewReader(bad)); err == nil {
			t.Fatal("accepted damaged log track")
		}
	}
	logs.Entries[1].ID = 5
	if err = Encode(&buf, File{Logs: logs}); err == nil {
		t.Fatal("accepted duplicate cursor")
	}
}
