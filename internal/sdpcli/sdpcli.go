// Package sdpcli carries Qualcomm's Snapdragon Profiler CLI for Android arm64,
// unmodified, from SnapdragonProfilerCLIAndroid 2026.8.0:
// https://softwarecenter.qualcomm.com/catalog/item/SnapdragonProfilerCLIAndroid
//
// It is separate from gpucounters so that tools which only read archives do not
// include it.
package sdpcli

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
)

const Digest = "186dc240e235b3bc30259647e535a5337a6127c15427f1b578f152c0ed721f55"

//go:embed sdpcli.gz
var packed []byte

// Program unpacks the program that runs on the phone.
func Program() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != Digest {
		return nil, errors.New("内置的 sdpcli 已损坏，请重新下载 UnityPerf")
	}
	return data, nil
}
