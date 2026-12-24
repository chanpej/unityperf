package screenshots

import (
	"errors"
	"image"
	"time"
	"unsafe"
)

type mediaDecoder struct {
	transform     *comObject
	stop          func()
	width, height int // Visible size requested from the phone.
	stride, rows  int
	fullRange     bool
}

func newH264Decoder(width, height int) (h264Decoder, error) {
	stop, err := startMedia()
	if err != nil {
		return nil, err
	}
	decoder := &mediaDecoder{stop: stop, width: width, height: height}
	if err := decoder.open(); err != nil {
		decoder.close()
		return nil, err
	}
	return decoder, nil
}

func (decoder *mediaDecoder) open() error {
	var err error
	if decoder.transform, err = newTransform(clsidH264Decoder); err != nil {
		return err
	}
	// Without this the decoder holds back several pictures for reordering.
	var attributes *comObject
	if decoder.transform.call(transformAttributes, uintptr(unsafe.Pointer(&attributes))) == nil {
		_ = attributes.setUint32(attrLowLatency, 1)
		attributes.release()
	}
	input, err := newVideoType(formatH264, decoder.width, decoder.height)
	if err != nil {
		return err
	}
	defer input.release()
	if err := decoder.transform.call(transformSetInputType, 0, uintptr(unsafe.Pointer(input)), 0); err != nil {
		return err
	}
	if err := decoder.selectOutput(); err != nil {
		return err
	}
	if err := decoder.transform.call(transformMessage, messageBeginStream, 0); err != nil {
		return err
	}
	return decoder.transform.call(transformMessage, messageStartOfStream, 0)
}

func (decoder *mediaDecoder) selectOutput() error {
	for index := uintptr(0); ; index++ {
		var media *comObject
		if err := decoder.transform.call(transformOutputAvailable, 0, index, uintptr(unsafe.Pointer(&media))); err != nil {
			return err
		}
		done, err := decoder.tryOutput(media)
		media.release()
		if done || err != nil {
			return err
		}
	}
}

func (decoder *mediaDecoder) tryOutput(media *comObject) (bool, error) {
	format := *mediaVideo
	if err := media.call(attrGetGUID, uintptr(unsafe.Pointer(attrSubtype)), uintptr(unsafe.Pointer(&format))); err != nil {
		return false, err
	}
	if format != *formatNV12 {
		return false, nil
	}
	if err := decoder.transform.call(transformSetOutputType, 0, uintptr(unsafe.Pointer(media)), 0); err != nil {
		return false, err
	}
	decoder.stride, decoder.rows = media.pair(attrFrameSize)
	if stride, ok := media.uint32(attrStride); ok && int32(stride) > 0 {
		decoder.stride = int(stride)
	}
	nominal, _ := media.uint32(attrRange)
	decoder.fullRange = nominal == 1
	return true, nil
}

func (decoder *mediaDecoder) decode(unit accessUnit, emit func(time.Time, func() (*image.YCbCr, error)) error) error {
	sample, err := newSample(0, unit.data, unit.at.UnixNano()/100)
	if err != nil {
		return err
	}
	err = decoder.transform.call(transformInput, 0, uintptr(unsafe.Pointer(sample)), 0)
	sample.release()
	if err != nil {
		return err
	}
	return decoder.drain(emit)
}

func (decoder *mediaDecoder) drain(emit func(time.Time, func() (*image.YCbCr, error)) error) error {
	for {
		sample, err := pullSample(decoder.transform)
		var code hresult
		if errors.As(err, &code) && code == errNeedMoreInput {
			return nil
		}
		if errors.As(err, &code) && code == errStreamChange {
			if err := decoder.selectOutput(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		var at int64
		_ = sample.call(sampleGetTime, uintptr(unsafe.Pointer(&at)))
		err = emit(time.Unix(0, at*100), func() (picture *image.YCbCr, err error) {
			err = withSampleData(sample, func(data []byte) error {
				picture, err = nv12Image(data, decoder.stride, decoder.rows, decoder.width, decoder.height, decoder.fullRange)
				return err
			})
			return picture, err
		})
		sample.release()
		if err != nil {
			return err
		}
	}
}

func (decoder *mediaDecoder) close() {
	decoder.transform.release()
	decoder.stop()
}
