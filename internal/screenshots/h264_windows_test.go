package screenshots

import (
	"bytes"
	"errors"
	"image"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// encodeTestStream uses the Windows encoder to produce one access unit per
// picture. Picture n is flat gray except for a bright square at column n*16.
func encodeTestStream(t testing.TB, width, height, count int) [][]byte {
	t.Helper()
	fail := func(err error) {
		if err != nil {
			t.Helper()
			t.Fatal(err)
		}
	}
	stop, err := startMedia()
	fail(err)
	defer stop()
	encoder, err := newTransform(guid("{6ca50344-051a-4ded-9779-a43305165e35}"))
	fail(err)
	defer encoder.release()
	var attributes *comObject
	if encoder.call(transformAttributes, uintptr(unsafe.Pointer(&attributes))) == nil {
		_ = attributes.setUint32(attrLowLatency, 1)
		attributes.release()
	}
	for _, step := range []struct {
		slot   int
		format int
	}{{transformSetOutputType, 0}, {transformSetInputType, 1}} {
		format := formatH264
		if step.format == 1 {
			format = formatNV12
		}
		media, err := newVideoType(format, width, height)
		fail(err)
		fail(media.setPair(guid("{c459a2e8-3d2c-4e44-b132-fee5156c7bb0}"), 60, 1))       // Frame rate.
		fail(media.setUint32(guid("{e2724bb8-e676-4806-b4b2-a8d6efb44ccd}"), 2))         // Progressive.
		fail(media.setUint32(guid("{20332624-fb0d-4d9e-bd0d-cbf6786c102e}"), 1_500_000)) // Bit rate.
		fail(encoder.call(step.slot, 0, uintptr(unsafe.Pointer(media)), 0))
		media.release()
	}
	fail(encoder.call(transformMessage, messageBeginStream, 0))
	var units [][]byte
	pull := func() {
		for {
			sample, err := pullSample(encoder)
			var code hresult
			if errors.As(err, &code) && code == errNeedMoreInput {
				return
			}
			fail(err)
			fail(withSampleData(sample, func(data []byte) error { units = append(units, bytes.Clone(data)); return nil }))
			sample.release()
		}
	}
	for n := range count {
		picture := bytes.Repeat([]byte{60}, width*height)
		for y := range 32 {
			copy(picture[(y+16)*width+n*16%(width-32):], bytes.Repeat([]byte{220}, 32))
		}
		picture = append(picture, bytes.Repeat([]byte{100, 160}, width*height/4)...)
		sample, err := newSample(0, picture, int64(n)*166_667)
		fail(err)
		fail(sample.call(37+1, 166_667)) // SetSampleDuration.
		fail(encoder.call(transformInput, 0, uintptr(unsafe.Pointer(sample)), 0))
		sample.release()
		pull()
	}
	fail(encoder.call(transformMessage, messageDrain, 0))
	pull()
	if len(units) != count {
		t.Fatalf("encoded %d of %d pictures", len(units), count)
	}
	return units
}

func checkTestPicture(t testing.TB, picture *image.YCbCr, n int) {
	t.Helper()
	width := picture.Rect.Dx()
	near := func(what string, got byte, want int) {
		if delta := int(got) - want; delta < -8 || delta > 8 {
			t.Fatalf("picture %d: %s = %d, want about %d", n, what, got, want)
		}
	}
	x := n * 16 % (width - 32)
	near("square", picture.Y[picture.YOffset(x+16, 32)], 238)
	near("background", picture.Y[picture.YOffset((x+width/2)%width, picture.Rect.Dy()-20)], 51)
	near("cb", picture.Cb[picture.COffset(width/2, picture.Rect.Dy()-20)], 96)
	near("cr", picture.Cr[picture.COffset(width/2, picture.Rect.Dy()-20)], 164)
}

func TestH264DecoderReturnsEachPictureImmediately(t *testing.T) {
	for _, size := range [][2]int{{640, 288}, {288, 640}, {320, 320}} {
		units := encodeTestStream(t, size[0], size[1], 90)
		decoder, err := newH264Decoder(size[0], size[1])
		if err != nil {
			t.Fatal(err)
		}
		start := time.Unix(1_790_000_000, 0)
		for n, data := range units {
			at := start.Add(time.Duration(n) * 16 * time.Millisecond)
			decoded := 0
			err := decoder.decode(accessUnit{data, at}, func(got time.Time, picture func() (*image.YCbCr, error)) error {
				decoded++
				if !got.Equal(at) {
					t.Fatalf("picture %d has time %v, want %v", n, got, at)
				}
				image, err := picture()
				if err == nil {
					checkTestPicture(t, image, n)
				}
				return err
			})
			if err != nil || decoded != 1 {
				t.Fatalf("%v picture %d gave %d outputs: %v", size, n, decoded, err)
			}
		}
		decoder.close()
	}
}

func TestSplitterRestoresPictures(t *testing.T) {
	units := encodeTestStream(t, 320, 320, 40)
	stream := bytes.Join(units, nil)
	for _, size := range []int{1, 7, 1000, len(stream)} {
		var splitter unitSplitter
		var got [][]byte
		for offset := 0; offset < len(stream); offset += size {
			parts, err := splitter.push(stream[offset:min(len(stream), offset+size)], time.Unix(int64(offset), 0))
			if err != nil {
				t.Fatal(err)
			}
			for _, unit := range parts {
				got = append(got, unit.data)
			}
		}
		last, ok := splitter.flush()
		if !ok || len(got)+1 != len(units) {
			t.Fatalf("chunks of %d gave %d pictures, want %d", size, len(got)+1, len(units))
		}
		got = append(got, last.data)
		if !bytes.Equal(bytes.Join(got, nil), stream) {
			t.Fatalf("chunks of %d changed the stream", size)
		}
		for n := range got {
			if !bytes.Equal(got[n], units[n]) {
				t.Fatalf("chunks of %d: picture %d differs", size, n)
			}
		}
	}
}

func TestH264DecoderSurvivesDamagedInput(t *testing.T) {
	units := encodeTestStream(t, 320, 320, 10)
	decoder, err := newH264Decoder(320, 320)
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.close()
	ignore := func(_ time.Time, picture func() (*image.YCbCr, error)) error { _, _ = picture(); return nil }
	for n, data := range units {
		if n == 3 {
			data = data[:len(data)/2]
		}
		_ = decoder.decode(accessUnit{data, time.Now()}, ignore)
	}
	_ = decoder.decode(accessUnit{bytes.Repeat([]byte{0, 0, 1, 0x65, 0xff}, 200), time.Now()}, ignore)
}

func BenchmarkH264Decode(b *testing.B) {
	units := encodeTestStream(b, 640, 288, 120)
	decoder, err := newH264Decoder(640, 288)
	if err != nil {
		b.Fatal(err)
	}
	defer decoder.close()
	size, n := 0, 0
	for b.Loop() {
		size += len(units[n%len(units)])
		if err := decoder.decode(accessUnit{units[n%len(units)], time.Now()}, func(time.Time, func() (*image.YCbCr, error)) error { return nil }); err != nil {
			b.Fatal(err)
		}
		n++
	}
	runtime.KeepAlive(units)
}

func BenchmarkH264Shot(b *testing.B) {
	picture := image.NewYCbCr(image.Rect(0, 0, 640, 288), image.YCbCrSubsampleRatio420)
	data := make([]byte, 640*288*3/2)
	for i := range data {
		data[i] = byte(i * 7 % 251)
	}
	for b.Loop() {
		picture, _ = nv12Image(data, 640, 288, 640, 288, false)
		if _, err := pictureJPEG(picture); err != nil {
			b.Fatal(err)
		}
	}
}
