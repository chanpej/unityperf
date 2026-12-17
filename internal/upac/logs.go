package upac

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strconv"
)

const (
	logVersion      uint16 = 6
	logFlag         uint16 = 16
	MaxUnityLogs           = 20000
	MaxLogTextBytes        = 16 << 20
)

// LastFrameIndex is the last decoded frame at receipt, never a claim about
// which frame emitted the message. DeviceAt is the optional logcat wall clock.
type UnityLog struct {
	ID             int64  `json:"id"`
	ReceivedAt     int64  `json:"receivedAt"`
	DeviceAt       int64  `json:"deviceAt,omitempty"`
	History        bool   `json:"history,omitempty"`
	ClockEpoch     int    `json:"clockEpoch,omitempty"`
	LastFrameIndex string `json:"lastFrameIndex,omitempty"`
	Level          string `json:"level"`
	Text           string `json:"text"`
}

type LogTrack struct {
	Entries []UnityLog
	Dropped uint64
}

func validLog(row UnityLog, previous int64, remaining int) bool {
	if row.ID <= previous || row.ID > 1<<53-1 || row.ReceivedAt <= 0 || row.ReceivedAt > 8640000000000000 ||
		row.DeviceAt < 0 || row.DeviceAt > 8640000000000000 || row.Text == "" || len(row.Text) > remaining ||
		row.ClockEpoch < 0 || row.Level == "" || len(row.Level) > 32 {
		return false
	}
	if row.LastFrameIndex == "" {
		return row.ClockEpoch == 0
	}
	_, err := strconv.ParseUint(row.LastFrameIndex, 10, 64)
	return err == nil && !row.History
}

// A count and individual length prefixes bound allocation even for a corrupt
// input. JSON can expand each text byte to a six-character escape.
func writeLogs(w io.Writer, track LogTrack) error {
	if len(track.Entries) == 0 || len(track.Entries) > MaxUnityLogs {
		return errors.New("Unity 日志数量无效")
	}
	if err := binary.Write(w, binary.LittleEndian, uint32(len(track.Entries))); err != nil {
		return err
	}
	if err := binary.Write(w, binary.LittleEndian, track.Dropped); err != nil {
		return err
	}
	var prev int64
	remaining := MaxLogTextBytes
	for _, row := range track.Entries {
		if !validLog(row, prev, remaining) {
			return errors.New("Unity 日志无效或超过容量限制")
		}
		data, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if err = binary.Write(w, binary.LittleEndian, uint32(len(data))); err != nil {
			return err
		}
		if err = writeAll(w, data); err != nil {
			return err
		}
		prev = row.ID
		remaining -= len(row.Text)
	}
	return nil
}

func readLogs(r io.Reader) (LogTrack, error) {
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return LogTrack{}, err
	}
	if count == 0 || count > MaxUnityLogs {
		return LogTrack{}, errors.New("Unity 日志数量无效")
	}
	track := LogTrack{Entries: make([]UnityLog, count)}
	if err := binary.Read(r, binary.LittleEndian, &track.Dropped); err != nil {
		return LogTrack{}, err
	}
	var prev int64
	remaining := MaxLogTextBytes
	for i := range track.Entries {
		var size uint32
		if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
			return LogTrack{}, err
		}
		if size == 0 || int64(size) > int64(6*remaining+512) {
			return LogTrack{}, errors.New("Unity 日志长度无效")
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return LogTrack{}, err
		}
		row := &track.Entries[i]
		if json.Unmarshal(data, row) != nil || !validLog(*row, prev, remaining) || len(data) > 6*len(row.Text)+512 {
			return LogTrack{}, errors.New("Unity 日志数据损坏")
		}
		prev = row.ID
		remaining -= len(row.Text)
	}
	return track, nil
}
