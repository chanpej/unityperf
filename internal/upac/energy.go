package upac

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"unityperf/internal/iosenergy"
)

const energyFlag uint16 = 8
const energyVersion uint16 = 5
const maxEnergyBytes = 96 << 20

func writeEnergy(w io.Writer, t iosenergy.Track) error {
	if len(t.Samples) > iosenergy.MaxSamples {
		return errors.New("too many energy samples")
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if len(data) > maxEnergyBytes {
		return errors.New("energy track too large")
	}
	if err = binary.Write(w, binary.LittleEndian, uint32(len(data))); err != nil {
		return err
	}
	return writeAll(w, data)
}
func readEnergy(r io.Reader) (t iosenergy.Track, err error) {
	var n uint32
	if err = binary.Read(r, binary.LittleEndian, &n); err != nil {
		return
	}
	if n > maxEnergyBytes {
		return t, errors.New("energy track too large")
	}
	data := make([]byte, n)
	if _, err = io.ReadFull(r, data); err != nil {
		return
	}
	if err = json.Unmarshal(data, &t); err != nil {
		return
	}
	if len(t.Samples) == 0 || len(t.Samples) > iosenergy.MaxSamples {
		return t, errors.New("invalid energy count")
	}
	for i, s := range t.Samples {
		if s.Values[0] == nil || (s.PID <= 0 && s.Source != "android-battery") || (i > 0 && t.Samples[i-1].TimeNS > s.TimeNS) {
			return t, errors.New("invalid energy sample")
		}
	}
	return
}
