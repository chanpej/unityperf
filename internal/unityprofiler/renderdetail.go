package unityprofiler

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
)

// Protocol 22 serializes twelve aligned UTF-8 strings, 43 32-bit fields,
// three byte flags, then the output image dimensions and bottom-up RGBA8.
type RenderDetail struct {
	Groups         []RenderGroup `json:"groups"`
	ParameterError string        `json:"parameterError"`
	Limit          int           `json:"limit"`
	Target         string        `json:"target"`
	OriginalShader string        `json:"originalShader"`
	Shader         string        `json:"shader"`
	Pass           string        `json:"pass"`
	LightMode      string        `json:"lightMode"`
	Vertices       int32         `json:"vertices"`
	Indices        int32         `json:"indices"`
	Instances      int32         `json:"instances"`
	Draws          int32         `json:"draws"`
	TargetWidth    int32         `json:"targetWidth"`
	TargetHeight   int32         `json:"targetHeight"`
	Output         string        `json:"output"`
}

func renderPrefix(body []byte) (RenderDetail, []byte, error) {
	var detail RenderDetail
	bad := errors.New("渲染事件详情格式无效")
	if len(body) < 8 || !supportedDebugVersion(binary.LittleEndian.Uint32(body)) || binary.LittleEndian.Uint32(body[4:]) != 6 {
		return detail, nil, bad
	}
	var names [12]string
	pos := 8
	nameCount := len(names)
	if binary.LittleEndian.Uint32(body) == 21 {
		nameCount--
	}
	for i := range nameCount {
		pos = (pos + 3) &^ 3
		if pos+4 > len(body) {
			return detail, nil, bad
		}
		n := int(binary.LittleEndian.Uint32(body[pos:]))
		pos += 4
		if n > len(body)-pos || n > 1<<20 {
			return detail, nil, bad
		}
		names[i] = string(body[pos : pos+n])
		pos += n
	}
	pos = (pos + 3) &^ 3
	fixed := 43*4 + 3
	if binary.LittleEndian.Uint32(body) == 21 {
		// v21 predates shading-rate image and combiner state (six 32-bit fields).
		fixed -= 6 * 4
	}
	if len(body)-pos < fixed+8 {
		return detail, nil, bad
	}
	field := func(i int) int32 { return int32(binary.LittleEndian.Uint32(body[pos+4*i:])) }
	detail = RenderDetail{Limit: int(field(0)) + 1, Target: names[0], OriginalShader: names[1], Shader: names[2], Pass: names[3], LightMode: names[4], Vertices: field(1), Indices: field(2), Instances: field(3), Draws: field(4), TargetWidth: field(20), TargetHeight: field(21)}
	return detail, body[pos+fixed:], nil
}
func (s *Session) RenderDetail(limit int) (*RenderDetail, error) {
	s.mu.Lock()
	body := s.debugDetail
	active := s.conn != nil && s.debugConn == s.conn
	s.mu.Unlock()
	if !active || len(body) == 0 {
		return nil, nil
	}
	detail, pixels, err := renderPrefix(body)
	if err != nil {
		return nil, err
	}
	if detail.Limit != limit {
		return nil, nil
	}
	w, h := uint64(binary.LittleEndian.Uint32(pixels)), uint64(binary.LittleEndian.Uint32(pixels[4:]))
	if (w == 0) != (h == 0) || w > 16384 || h > 16384 || w*h*4 > uint64(len(pixels)-8) {
		return nil, errors.New("渲染输出图像尺寸或数据长度无效")
	}
	offset := len(body) - len(pixels) + 8 + int(w*h*4)
	detail.Groups, err = readRenderGroups(body, offset)
	if err != nil {
		detail.ParameterError = err.Error()
	}
	if w == 0 {
		return &detail, nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	stride := img.Stride
	for y := 0; y < int(h); y++ {
		src := 8 + (int(h)-1-y)*stride
		copy(img.Pix[y*stride:(y+1)*stride], pixels[src:src+stride])
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	detail.Output = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	return &detail, nil
}
