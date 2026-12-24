//go:build !windows

package screenshots

import "errors"

func newH264Decoder(width, height int) (h264Decoder, error) {
	return nil, errors.New("H.264 decoding is only available on Windows")
}
