package upac

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"

	"unityperf/internal/gpucounters"
)

const (
	gpuFlag     uint16 = 32
	gpuVersion  uint16 = 7
	maxGPUBytes        = 256 << 20
)

func writeGPU(w io.Writer, t gpucounters.Track) error {
	if err := t.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if len(data) > maxGPUBytes {
		return errors.New("GPU counter track too large")
	}
	if err = binary.Write(w, binary.LittleEndian, uint32(len(data))); err != nil {
		return err
	}
	return writeAll(w, data)
}

func readGPU(r io.Reader) (t gpucounters.Track, err error) {
	var n uint32
	if err = binary.Read(r, binary.LittleEndian, &n); err != nil {
		return t, err
	}
	if n > maxGPUBytes {
		return t, errors.New("GPU counter track too large")
	}
	data := make([]byte, n)
	if _, err = io.ReadFull(r, data); err != nil {
		return t, err
	}
	if err = json.Unmarshal(data, &t); err != nil {
		return t, err
	}
	return t, t.Validate()
}
