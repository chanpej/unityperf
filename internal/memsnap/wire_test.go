package memsnap

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type wire struct{ bytes.Buffer }

func (w *wire) u32(values ...uint32) {
	for _, v := range values {
		w.Write(le.AppendUint32(nil, v))
	}
}
func (w *wire) u64(v uint64)   { w.Write(le.AppendUint64(nil, v)) }
func (w *wire) blob(s string)  { w.u32(uint32(len(s))); w.WriteString(s) }
func (w *wire) sized(s string) { w.u64(uint64(len(s))); w.WriteString(s) }

// playerSnapshot is a small capture with one texture. tail follows the profile
// target sections.
func playerSnapshot(tail func(*wire)) []byte {
	w := new(wire)
	w.u32(0xfabced01, 16)
	w.u64(1)
	w.sized("meta")
	w.u32(3)
	w.u32(0x9111daaa, 1) // Managed heap.
	w.u64(0x1000)
	w.blob("heap")
	w.u32(0x147358aa, 0) // Stacks.
	w.u32(0x4891aefd, 0) // Managed types.
	w.u32(0x3456132c, 0) // GC handles.
	w.u32(0x78514753, 1) // Native types.
	w.u32(0, 0xffffffff)
	w.blob("Texture2D")
	w.u32(0x6173fafe, 1) // Native objects.
	w.blob("Hero")
	w.u32(7)
	w.u64(4096) // Size.
	w.u32(0, 0, 0)
	w.u64(0x2000) // Address.
	w.u64(1)
	w.u32(0xffffffff, 0, 0xffffffff)
	w.u32(0x2913beef, 0) // Scenes.
	w.u32(0x0183efac)
	w.Write(make([]byte, 24))
	w.sized("target")
	w.sized("stats")
	tail(w)
	return w.Bytes()
}

func iphoneTail(w *wire) {
	w.u32(0x22030901, 549)
	for i := range uint64(549) {
		w.u64(0x100000000 + i<<14)
		w.u64(1 << 14)
		w.u64(1 << 13)
		w.u32(1)
		w.blob("MALLOC_TINY")
	}
	w.u32(0x22030902, 12, 34)
	w.u32(0x865eeaaf)
}

func TestSystemRegions(t *testing.T) {
	for name, tail := range map[string]func(*wire){
		"mini game": func(w *wire) { w.u32(0x22030901, 0, 0x22030902, 0x865eeaaf) },
		"iPhone":    iphoneTail,
	} {
		path := filepath.Join(t.TempDir(), "a.snap")
		out, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		err = ConvertPlayerSnapshot(playerSnapshot(tail), out)
		out.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rows, err := NativeTypes(path)
		if err != nil || len(rows) != 1 || rows[0] != (Row{Name: "Texture2D", Bytes: 4096, Count: 1}) {
			t.Fatalf("%s: %+v, %v", name, rows, err)
		}
		if _, err := Inspect(path); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestIncompleteRegionsAreRejected(t *testing.T) {
	whole := playerSnapshot(iphoneTail)
	for name, data := range map[string][]byte{
		"cut in the list": whole[:len(whole)-5000],
		"cut at the end":  whole[:len(whole)-4],
		"no middle":       playerSnapshot(func(w *wire) { w.u32(0x22030901, 5, 1, 2, 3, 0x865eeaaf) }),
		"unexpected end":  playerSnapshot(func(w *wire) { w.u32(0x22030901, 0, 0x22030902, 9, 0x865eeaaf) }),
	} {
		if err := ConvertPlayerSnapshot(data, new(bytes.Buffer)); err == nil || !strings.Contains(err.Error(), "快照") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
