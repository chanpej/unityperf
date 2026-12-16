package memsnap

import (
	"fmt"
	"os"
)

type Object struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Bytes      uint64 `json:"bytes"`
	Address    string `json:"address"`
	InstanceID int32  `json:"instanceId"`
	HideFlags  uint32 `json:"hideFlags"`
}

type HeapSection struct {
	Address string `json:"address"`
	Bytes   uint64 `json:"bytes"`
	Kind    string `json:"kind"`
}

type Details struct {
	NativeBytes        uint64        `json:"nativeBytes"`
	ManagedHeapBytes   uint64        `json:"managedHeapBytes"`
	ManagedStacksBytes uint64        `json:"managedStacksBytes"`
	NativeCaptured     bool          `json:"nativeCaptured"`
	ManagedCaptured    bool          `json:"managedCaptured"`
	Objects            []Object      `json:"objects"`
	Sections           []HeapSection `json:"sections"`
	Warnings           []string      `json:"warnings"`
}

func (r *reader) has(id uint32) bool {
	return int(id)*8+8 <= len(r.entries) && le.Uint64(r.entries[int(id)*8:]) != 0
}

// Dynamic heap columns can be larger than maxColumn. Read only their offsets
// to count reserved bytes; never load whole managed heaps for a summary.
func (r *reader) sectionSizes(id uint32) ([]uint64, error) {
	h, p, err := r.header(id)
	if err != nil {
		return nil, err
	}
	n := le.Uint32(h[6:])
	if le.Uint16(h) != 3 || n > 2_000_000 {
		return nil, invalid
	}
	offsets, err := r.read(p+10, (uint64(n)+1)*8)
	if err != nil {
		return nil, err
	}
	block, err := pointer(r.blocks, le.Uint32(h[2:]))
	if err != nil {
		return nil, err
	}
	b, err := r.read(block, 16)
	if err != nil {
		return nil, err
	}
	total := le.Uint64(b[8:])
	out := make([]uint64, n)
	for i := range out {
		start, end := le.Uint64(offsets[i*8:]), le.Uint64(offsets[(i+1)*8:])
		if end < start || end > total {
			return nil, invalid
		}
		out[i] = end - start
	}
	return out, nil
}

func Inspect(path string) (Details, error) {
	var out Details
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return out, err
	}
	r := reader{file: f, size: uint64(st.Size())}
	if err = r.directory(); err != nil {
		return out, err
	}
	out.Objects = []Object{}
	out.Sections = []HeapSection{}
	out.Warnings = []string{"Graphics、Native Allocations 的完整分布尚未解析。", "托管堆区段表示快照保存的堆容量；托管对象遍历尚未实现，已用对象与空闲空间暂不可计算。"}
	if r.has(7) && r.has(13) && r.has(5) {
		types, err := r.fixed(7, 4)
		if err != nil {
			return out, err
		}
		sizes, err := r.fixed(13, 8)
		if err != nil {
			return out, err
		}
		names, err := r.names()
		if err != nil {
			return out, err
		}
		n := len(types) / 4
		if len(sizes)/8 != n {
			return out, invalid
		}
		var objectNames []string
		if r.has(11) {
			objectNames, err = r.strings(11)
			if err != nil || len(objectNames) != n {
				return out, invalid
			}
		}
		optional := map[uint32][]byte{}
		for id, width := range map[uint32]uint32{10: 4, 12: 8, 9: 4} {
			if r.has(id) {
				b, e := r.fixed(id, width)
				if e != nil || len(b)/int(width) != n {
					return out, invalid
				}
				optional[id] = b
			}
		}
		out.NativeCaptured = true
		for i := 0; i < n; i++ {
			t := le.Uint32(types[i*4:])
			if uint64(t) >= uint64(len(names)) {
				return out, invalid
			}
			o := Object{Index: i, Type: names[t], Bytes: le.Uint64(sizes[i*8:])}
			if len(objectNames) > 0 {
				o.Name = objectNames[i]
			}
			if b := optional[12]; b != nil {
				o.Address = fmt.Sprintf("0x%x", le.Uint64(b[i*8:]))
			}
			if b := optional[10]; b != nil {
				o.InstanceID = int32(le.Uint32(b[i*4:]))
			}
			if b := optional[9]; b != nil {
				o.HideFlags = le.Uint32(b[i*4:])
			}
			if ^uint64(0)-out.NativeBytes < o.Bytes {
				return out, invalid
			}
			out.NativeBytes += o.Bytes
			out.Objects = append(out.Objects, o)
		}
	}
	for _, id := range []uint32{18, 20} {
		if !r.has(id) && !r.has(id+1) {
			continue
		}
		addresses, e := r.fixed(id, 8)
		if e != nil {
			return out, e
		}
		sizes, e := r.sectionSizes(id + 1)
		if e != nil || len(addresses)/8 != len(sizes) {
			return out, invalid
		}
		kind := "Managed Heap"
		if id == 20 {
			kind = "Managed Stacks"
		} else {
			out.ManagedCaptured = true
		}
		for i, size := range sizes {
			if id == 18 {
				if ^uint64(0)-out.ManagedHeapBytes < size {
					return out, invalid
				}
				out.ManagedHeapBytes += size
			} else {
				if ^uint64(0)-out.ManagedStacksBytes < size {
					return out, invalid
				}
				out.ManagedStacksBytes += size
			}
			out.Sections = append(out.Sections, HeapSection{Address: fmt.Sprintf("0x%x", le.Uint64(addresses[i*8:])), Bytes: size, Kind: kind})
		}
	}
	if !out.NativeCaptured {
		out.Warnings = append(out.Warnings, "快照缺少原生对象表。")
	}
	if !out.ManagedCaptured {
		out.Warnings = append(out.Warnings, "快照缺少托管堆区段。")
	}
	return out, nil
}
