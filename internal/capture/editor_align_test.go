package capture

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestEditorAlignByPlayerClock(t *testing.T) {
	le := binary.LittleEndian
	var source, aligned bytes.Buffer
	for i := range 4 {
		body := make([]byte, 32)
		le.PutUint32(body, uint32(i))
		le.PutUint64(body[8:], uint64(100+i))
		if i != 3 {
			le.PutUint32(body[16:], 15000)
		}
		if i == 2 {
			le.PutUint32(body[20:], 7777)
		}
		le.PutUint32(body[28:], frameEndMarker)
		if i == 0 {
			// A warmup frame with one shared marker and empty auxiliary tables.
			body = make([]byte, 28+51*4+1060+8*4+4+16+4)
			le.PutUint64(body[8:], 100)
			le.PutUint32(body[16:], 11000)
			le.PutUint32(body[28+34*4:], ^uint32(0))
			a := len(body) - 24
			le.PutUint32(body[a:], 1)
			le.PutUint32(body[a+4:], 17)
			copy(body[a+8:], "abc")
			le.PutUint32(body[len(body)-4:], frameEndMarker)
		} else if i == 1 {
			body = append(body[:28], make([]byte, 51*4+1060+8*4+4+4)...)
			le.PutUint32(body[28+34*4:], ^uint32(0))
			le.PutUint32(body[len(body)-4:], frameEndMarker)
		}
		source.Write(testDataHeader(uint32(len(body))))
		source.Write(body)
	}
	binary.Write(&source, le, uint32(fileEndMarker))
	changed, err := alignEditorFrames(bytes.NewReader(source.Bytes()), &aligned, []frameTime{{101, 13001}, {102, 11111}})
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	first := aligned.Bytes()[blockHeaderSize:]
	if le.Uint32(first[20:]) != 13001 || !bytes.Contains(first, []byte("abc")) {
		t.Fatal("missing GPU duration or dictionary")
	}
	second := first[int(le.Uint32(aligned.Bytes()[4:]))+blockHeaderSize:]
	if len(second) != 36 || le.Uint32(second[20:]) != 7777 {
		t.Fatal("extra frame or GPU overwritten")
	}
	if _, err = alignEditorFrames(&source, &aligned, []frameTime{{99, 0}}); err == nil {
		t.Fatal("accepted unrelated frame clock")
	}
}
