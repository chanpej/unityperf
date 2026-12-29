package upac

import (
	"encoding/json"
	"io"

	"unityperf/internal/screenshots"
)

// writeScreens writes the same bytes as json.Marshal(track), one screenshot at
// a time. A full track is hundreds of megabytes, too much to build in memory.
func writeScreens(w io.Writer, track screenshots.Track) error {
	offsets, err := json.Marshal(track.Offsets)
	if err != nil {
		return err
	}
	if err := writeAll(w, append(append([]byte(`{"Offsets":`), offsets...), `,"Shots":[`...)); err != nil {
		return err
	}
	for i, shot := range track.Shots {
		image, err := shot.Image()
		if err != nil {
			return err
		}
		shot.JPEG = image
		data, err := json.Marshal(shot)
		if err != nil {
			return err
		}
		if i > 0 {
			data = append([]byte{','}, data...)
		}
		if err := writeAll(w, data); err != nil {
			return err
		}
	}
	return writeAll(w, []byte("]}"))
}

type countingWriter int64

func (count *countingWriter) Write(p []byte) (int, error) {
	*count += countingWriter(len(p))
	return len(p), nil
}
