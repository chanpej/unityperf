package upac

import (
	"fmt"
	"io"

	"unityperf/internal/profileframe"
)

// Salvage returns what can still be written after saving file failed, and a
// description of everything it had to leave out or replace.
func Salvage(file File) (File, []string) {
	var lost []string
	drop := func(name string, err error) { lost = append(lost, fmt.Sprintf("%s没有保存：%v", name, err)) }
	out := File{SessionID: file.SessionID, Phone: file.Phone, Handshake: file.Handshake, Notes: append([]string(nil), file.Notes...)}
	frames := file.Frames
	if len(file.Raw) > 0 {
		if err := writable(File{Raw: file.Raw}); err == nil {
			out.Raw = file.Raw
		} else if len(file.Backup) > 0 {
			frames = file.Backup
			out.Notes = append(out.Notes, "原始数据流无法保存，已保存可见帧、调用树及时间线。")
			lost = append(lost, fmt.Sprintf("原始数据流无法保存，已改存解析好的性能帧：%v", err))
		} else {
			drop("性能帧", err)
		}
	}
	if len(frames) > 0 {
		var err error
		out.Frames, err = writableFrames(frames)
		if missing := len(frames) - len(out.Frames); missing > 0 {
			drop(fmt.Sprintf("%d 帧（共 %d 帧）", missing, len(frames)), err)
		}
	}
	if len(file.Screen.Shots) > 0 {
		if err := writable(File{Screen: file.Screen}); err != nil {
			drop("截图", err)
		} else {
			out.Screen = file.Screen
		}
	}
	for _, entry := range file.Memory {
		kept := append(out.Memory[:len(out.Memory):len(out.Memory)], entry)
		if err := writable(File{Memory: kept}); err != nil {
			drop(fmt.Sprintf("内存记录 %.80s", entry.Target), err)
		} else {
			out.Memory = kept
		}
	}
	if len(file.Energy.Samples) > 0 {
		if err := writable(File{Energy: file.Energy}); err != nil {
			drop("功耗", err)
		} else {
			out.Energy = file.Energy
		}
	}
	if len(file.GPU.Samples) > 0 {
		if err := writable(File{GPU: file.GPU}); err != nil {
			drop("GPU 计数器", err)
		} else {
			out.GPU = file.GPU
		}
	}
	if len(file.Logs.Entries) > 0 {
		out.Logs = LogTrack{Dropped: file.Logs.Dropped}
		previous, remaining := int64(0), MaxLogTextBytes
		for _, row := range file.Logs.Entries {
			if len(out.Logs.Entries) < MaxUnityLogs && validLog(row, previous, remaining) {
				out.Logs.Entries = append(out.Logs.Entries, row)
				previous, remaining = row.ID, remaining-len(row.Text)
			}
		}
		if missing := len(file.Logs.Entries) - len(out.Logs.Entries); missing > 0 {
			out.Logs.Dropped += uint64(missing)
			lost = append(lost, fmt.Sprintf("%d 条 Unity 日志没有保存：内容无效或超过容量限制", missing))
		}
	}
	return out, lost
}

// Empty reports whether there is nothing to save.
func (file File) Empty() bool { return file.empty() }

func writable(file File) (err error) {
	defer recoverError(&err)
	return encode(io.Discard, file, nil)
}

func writableFrames(frames []profileframe.Frame) (kept []profileframe.Frame, lastErr error) {
	check := func(frame profileframe.Frame) (err error) {
		defer recoverError(&err)
		_, err = encodeFrame(frame)
		return err
	}
	for _, frame := range frames {
		if len(kept) == maxSavedFrames {
			return kept, fmt.Errorf("超过 %d 帧上限", maxSavedFrames)
		}
		if err := check(frame); err != nil {
			lastErr = err
			continue
		}
		kept = append(kept, frame)
	}
	return kept, lastErr
}

func recoverError(err *error) {
	if reason := recover(); reason != nil {
		*err = fmt.Errorf("内部错误：%v", reason)
	}
}
