// Package gpuprobe carries the counter sampler for Mali and PowerVR phones. Its
// source, build steps and third-party licenses are in build/gpuprobe.
package gpuprobe

import (
	"bytes"
	"compress/gzip"
	"io"
)

// Program unpacks the Android arm64 program. gzip checks its integrity.
func Program() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}
