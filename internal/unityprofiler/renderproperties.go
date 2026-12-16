package unityprofiler

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type RenderProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type RenderGroup struct {
	Name string           `json:"name"`
	Rows []RenderProperty `json:"rows"`
}

type renderReader struct {
	buf []byte
	pos int
	err error
}

func (r *renderReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.buf)-r.pos {
		r.err = errors.New("渲染状态或 Shader 参数截断")
		return nil
	}
	p := r.buf[r.pos : r.pos+n]
	r.pos += n
	return p
}
func (r *renderReader) align() { r.take((-r.pos) & 3) }
func (r *renderReader) u8() int {
	p := r.take(1)
	if p == nil {
		return 0
	}
	return int(p[0])
}
func (r *renderReader) word() uint32 {
	p := r.take(4)
	if p == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(p)
}
func (r *renderReader) text() string {
	r.align()
	n := r.word()
	if n > 1<<20 {
		r.err = errors.New("Shader 参数名过长")
		return ""
	}
	return string(r.take(int(n)))
}
func (r *renderReader) floats(n int) string {
	values := make([]string, n)
	for i := range values {
		values[i] = strconv.FormatFloat(float64(math.Float32frombits(r.word())), 'g', 7, 32)
	}
	return strings.Join(values, ", ")
}
func renderEnum(v int, names ...string) string {
	if v >= 0 && v < len(names) {
		return names[v]
	}
	return strconv.Itoa(v)
}
func (r *renderReader) renderStates() RenderGroup {
	g := RenderGroup{Name: "Render State"}
	add := func(name string, value any) { g.Rows = append(g.Rows, RenderProperty{name, fmt.Sprint(value)}) }
	r.align()
	r.take(2)
	r.align()
	add("Color Write Mask", fmt.Sprintf("0x%X", r.u8()))
	blend := []string{"Zero", "One", "DstColor", "SrcColor", "OneMinusDstColor", "SrcAlpha", "OneMinusSrcColor", "DstAlpha", "OneMinusDstAlpha", "SrcAlphaSaturate", "OneMinusSrcAlpha"}
	for _, name := range []string{"Src Blend", "Dst Blend", "Src Blend Alpha", "Dst Blend Alpha"} {
		add(name, renderEnum(r.u8(), blend...))
	}
	for _, name := range []string{"Blend Op", "Blend Op Alpha"} {
		add(name, renderEnum(r.u8(), "Add", "Subtract", "ReverseSubtract", "Min", "Max"))
	}
	r.align()
	add("Cull", renderEnum(int(r.word()), "Off", "Front", "Back"))
	add("Depth Bias", int32(r.word()))
	add("Slope Depth Bias", r.floats(1))
	add("Depth Clip", r.u8() != 0)
	add("Conservative Raster", r.u8() != 0)
	add("Depth Write", r.u8() != 0)
	cmp := []string{"Disabled", "Never", "Less", "Equal", "LessEqual", "Greater", "NotEqual", "GreaterEqual", "Always"}
	add("Depth Test", renderEnum(r.u8(), cmp...))
	r.align()
	add("Stencil Enabled", r.u8() != 0)
	add("Stencil Read Mask", fmt.Sprintf("0x%02X", r.u8()))
	add("Stencil Write Mask", fmt.Sprintf("0x%02X", r.u8()))
	r.u8()
	ops := []string{"Keep", "Zero", "Replace", "IncrementSaturate", "DecrementSaturate", "Invert", "IncrementWrap", "DecrementWrap"}
	for _, face := range []string{"Front", "Back"} {
		add(face+" Stencil Test", renderEnum(r.u8(), cmp...))
		for _, op := range []string{"Pass", "Fail", "ZFail"} {
			add(face+" Stencil "+op, renderEnum(r.u8(), ops...))
		}
	}
	add("Stencil Ref", int32(r.word()))
	add("Clear Color", r.floats(4))
	add("Clear Depth", r.floats(1))
	add("Clear Stencil", int32(r.word()))
	add("Batch Break Cause ID", int32(r.word()))
	return g
}
func readRenderGroups(body []byte, pos int) ([]RenderGroup, error) {
	r := renderReader{buf: body, pos: pos}
	groups := []RenderGroup{r.renderStates()}
	kinds := []string{"Keywords", "Floats", "Ints", "Vectors", "Matrices", "Textures"}
	counts := make([]int, len(kinds))
	total := 0
	for i := range counts {
		counts[i] = int(r.word())
		if counts[i] > 65536-total {
			return nil, errors.New("Shader 参数数量越界")
		}
		total += counts[i]
	}
	for i, kind := range kinds {
		g := RenderGroup{Name: kind}
		for j := 0; j < counts[i] && r.err == nil; j++ {
			name := r.text()
			r.align()
			r.word() // shader stage / array flags
			var value string
			switch kind {
			case "Keywords":
				global, dynamic := r.u8() != 0, r.u8() != 0
				value = "Local"
				if global {
					value = "Global"
				}
				if dynamic {
					value += " · Dynamic"
				}
			case "Floats":
				value = r.floats(1)
			case "Ints":
				value = strconv.FormatInt(int64(int32(r.word())), 10)
			case "Vectors":
				value = r.floats(4)
			case "Matrices":
				rows := make([]string, 4)
				for k := range rows {
					rows[k] = r.floats(4)
				}
				value = strings.Join(rows, "\n")
			case "Textures":
				value = r.text()
			}
			g.Rows = append(g.Rows, RenderProperty{name, value})
		}
		if len(g.Rows) > 0 {
			groups = append(groups, g)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return groups, nil
}
