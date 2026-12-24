package screenshots

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"time"
)

const maxAccessUnit = 8 << 20

// h264Decoder turns H.264 pictures into images. It is bound to the goroutine
// that created it. Pictures come out in order, possibly after a later decode,
// so each one carries the time it was submitted with.
type h264Decoder interface {
	decode(unit accessUnit, emit func(at time.Time, picture func() (*image.YCbCr, error)) error) error
	close()
}

// accessUnit is one encoded picture and the time its data reached this PC.
type accessUnit struct {
	data []byte
	at   time.Time
}

// unitSplitter cuts an Annex B byte stream into pictures.
type unitSplitter struct {
	buffer  []byte
	scanned int
	picture bool // buffer already holds picture data, not only headers.
	at      time.Time
}

func (s *unitSplitter) push(data []byte, at time.Time) ([]accessUnit, error) {
	s.buffer = append(s.buffer, data...)
	var units []accessUnit
	for {
		found := bytes.Index(s.buffer[s.scanned:], []byte{0, 0, 1})
		if found < 0 {
			s.scanned = max(s.scanned, len(s.buffer)-2)
			break
		}
		start := s.scanned + found
		if start+4 >= len(s.buffer) {
			s.scanned = start
			break
		}
		kind, first := s.buffer[start+3]&0x1f, s.buffer[start+4]
		slice := kind == 1 || kind == 5
		// Headers, or a slice whose first macroblock is 0, begin a picture.
		if s.picture && ((kind >= 6 && kind <= 9) || (slice && first&0x80 != 0)) {
			cut := start
			if cut > 0 && s.buffer[cut-1] == 0 {
				cut--
			}
			units = append(units, accessUnit{bytes.Clone(s.buffer[:cut]), s.at})
			s.buffer = append(s.buffer[:0], s.buffer[cut:]...)
			start -= cut
			s.picture = false
		}
		if slice && !s.picture {
			s.picture, s.at = true, at
		}
		s.scanned = start + 3
	}
	if len(s.buffer) > maxAccessUnit {
		return nil, errors.New("H.264 picture exceeds size limit")
	}
	return units, nil
}

// flush returns the last picture. A picture normally ends where the next one
// begins, which may be long after it arrived if the screen stops changing.
func (s *unitSplitter) flush() (accessUnit, bool) {
	if !s.picture {
		return accessUnit{}, false
	}
	unit := accessUnit{bytes.Clone(s.buffer), s.at}
	*s = unitSplitter{buffer: s.buffer[:0]}
	return unit, true
}

// nv12Image copies the visible part of an NV12 picture. JPEG uses full-range
// samples while video normally uses 16-235, so limited range is expanded.
func nv12Image(data []byte, stride, rows, width, height int, fullRange bool) (*image.YCbCr, error) {
	if width < 1 || height < 1 || stride < width || rows < height || len(data) < stride*rows+stride*((height+1)/2) {
		return nil, errors.New("decoded picture is smaller than expected")
	}
	luma, chroma := &limitedLuma, &limitedChroma
	if fullRange {
		luma, chroma = &identity, &identity
	}
	picture := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	for y := range height {
		to := picture.Y[y*picture.YStride:][:width]
		for x, value := range data[y*stride:][:width] {
			to[x] = luma[value]
		}
	}
	for y := range (height + 1) / 2 {
		from := data[(rows+y)*stride:][:width/2*2]
		cb, cr := picture.Cb[y*picture.CStride:], picture.Cr[y*picture.CStride:]
		for x := range width / 2 {
			cb[x], cr[x] = chroma[from[2*x]], chroma[from[2*x+1]]
		}
	}
	return picture, nil
}

var identity, limitedLuma, limitedChroma = func() (same, luma, chroma [256]byte) {
	for i := range 256 {
		same[i] = byte(i)
		luma[i] = byte(min(255, max(0, (i-16)*255+109)/219))
		chroma[i] = byte(min(255, max(0, (i-128)*255+128*224+112)/224))
	}
	return
}()

func pictureJPEG(picture *image.YCbCr) ([]byte, error) {
	var out bytes.Buffer
	err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 75})
	return out.Bytes(), err
}
