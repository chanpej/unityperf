package memsnap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectObjectsAndHeapSections(t *testing.T) {
	a := new(columns)
	a.add(5, 3, []byte("Texture2D"))
	for i := 0; i < 2; i++ {
		a.number(7, 0)
		a.add(13, 2, le.AppendUint64(nil, 1024))
		a.add(11, 3, []byte("atlas"))
		a.number(10, uint32(i+10))
		a.add(12, 2, le.AppendUint64(nil, uint64(4096+i*8)))
		a.number(9, 1)
	}
	a.add(18, 2, le.AppendUint64(nil, 8192))
	a.add(19, 3, make([]byte, 512))
	path := filepath.Join(t.TempDir(), "details.snap")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	d, err := Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if !d.NativeCaptured || !d.ManagedCaptured || d.NativeBytes != 2048 || d.ManagedHeapBytes != 512 || len(d.Objects) != 2 || len(d.Sections) != 1 {
		t.Fatalf("%+v", d)
	}
	if d.Objects[1].Name != "atlas" || d.Objects[1].Address != "0x1008" || d.Objects[1].InstanceID != 11 {
		t.Fatal(d.Objects)
	}
	// Missing columns must not be represented as captured zero-byte allocations.
	b := new(columns)
	f, err = os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	d, err = Inspect(path)
	if err != nil || d.NativeCaptured || d.ManagedCaptured {
		t.Fatal(d, err)
	}
}

func TestInspectRealSnapshot(t *testing.T) {
	path := os.Getenv("UNITYPERF_TEST_SNAP")
	if path == "" {
		t.Skip("external snapshot")
	}
	d, err := Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := NativeTypes(path)
	if err != nil {
		t.Fatal(err)
	}
	var total uint64
	var count int
	for _, r := range rows {
		total += r.Bytes
		count += r.Count
	}
	if d.NativeBytes != total || len(d.Objects) != count {
		t.Fatal("native details differ from existing summary")
	}
	t.Logf("objects=%d native=%d managedHeap=%d sections=%d", len(d.Objects), d.NativeBytes, d.ManagedHeapBytes, len(d.Sections))
}
