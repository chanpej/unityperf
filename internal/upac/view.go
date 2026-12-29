package upac

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"

	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
)

// A view is the parsed form of one archive, made for opening it over HTTP.
// Everything the first screen needs is in one small index; sample trees,
// screenshots and memory snapshots are read later, each by its position.
// Views are derived data: they can be deleted and rebuilt from the archive.
//
// Layout: header, records in any order, gzip(gob(viewIndex)).
const (
	// ViewVersion must change with the layout or viewIndex. The web viewer
	// has the same number in frontend/src/web/remote.ts and ignores others.
	ViewVersion      uint32 = 1
	viewHeaderSize          = 64
	maxViewIndexSize        = 1 << 30
)

var (
	viewMagic  = [4]byte{'U', 'P', 'V', 'W'}
	errBadView = errors.New("解析文件已损坏或版本不符，请重新生成")
)

// ViewSource identifies what a view was made from and by which program.
type ViewSource struct {
	Size    uint64
	ModTime int64    // Unix nanoseconds.
	Program [16]byte // Decoders improve between releases.
}

type viewHeader struct {
	Magic       [4]byte
	Version     uint32
	IndexOffset uint64
	IndexSize   uint32
	IndexCRC    uint32
	Source      ViewSource
	Reserved    [8]byte
}

type viewRecord struct {
	Offset int64
	Size   uint32
	CRC    uint32
}

type viewFrame struct {
	Record                     viewRecord
	PlayerStartNS, PlayerEndNS int64
	ClockEpoch                 int
}

type viewShot struct {
	Record            viewRecord
	Epoch             int
	TimeNS, CaptureMs int64
	Streamed          bool
}

type viewMemory struct {
	Record viewRecord // Zero for entries without a snapshot.
	Meta   []byte
}

// viewIndex keeps the small tracks in the archive's own encoding. gob cannot
// tell a missing counter from zero.
type viewIndex struct {
	Meta              []byte
	Summaries         []protocol.FrameData
	Frames            []viewFrame
	ScreenOffsets     map[int]int64
	Shots             []viewShot
	Memory            []viewMemory
	Energy, Logs, GPU []byte
}

// ReadViewSource returns what the view at path was made from.
func ReadViewSource(path string) (ViewSource, error) {
	in, err := openShared(path)
	if err != nil {
		return ViewSource{}, err
	}
	defer in.Close()
	h, err := readViewHeader(in)
	return h.Source, err
}

func readViewHeader(in *os.File) (viewHeader, error) {
	var h viewHeader
	if err := binary.Read(io.NewSectionReader(in, 0, viewHeaderSize), binary.LittleEndian, &h); err != nil {
		return h, err
	}
	info, err := in.Stat()
	if err != nil {
		return h, err
	}
	if h.Magic != viewMagic || h.Version != ViewVersion || h.IndexOffset < viewHeaderSize || h.IndexSize > maxViewIndexSize ||
		h.IndexOffset > uint64(info.Size()) || uint64(info.Size())-h.IndexOffset != uint64(h.IndexSize) {
		return h, errBadView
	}
	return h, nil
}

func isView(in *os.File) bool {
	var magic [4]byte
	_, err := in.ReadAt(magic[:], 0)
	return err == nil && magic == viewMagic
}

// SaveView writes the parsed form of file, replacing path only when complete.
func SaveView(path string, file File, source ViewSource) error {
	if len(file.Raw) > 0 {
		return errors.New("解析文件只能由已解码的帧生成")
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".upac-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if err := errors.Join(writeView(out, file, source), out.Close()); err != nil {
		return err
	}
	// CreateTemp files are private to this account, but a web server usually
	// runs as another one. Windows inherits permissions from the directory.
	if err := os.Chmod(out.Name(), 0o644); err != nil {
		return err
	}
	return replaceFile(out.Name(), path)
}

func writeView(out *os.File, file File, source ViewSource) error {
	offset := int64(viewHeaderSize)
	if _, err := out.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	w := bufio.NewWriterSize(out, 1<<20)
	add := func(data []byte) (viewRecord, error) {
		record := viewRecord{offset, uint32(len(data)), crc32.ChecksumIEEE(data)}
		offset += int64(len(data))
		return record, writeAll(w, data)
	}

	var index viewIndex
	var err error
	if index.Meta, err = json.Marshal(archiveMetadata{Handshake: file.Handshake, SessionID: file.SessionID, Phone: file.Phone, Notes: file.Notes}); err != nil {
		return err
	}
	for _, frame := range file.Frames {
		data, err := encodeFrame(frame)
		if err != nil {
			return fmt.Errorf("第 %d 帧：%w", frame.Summary.FrameIndex, err)
		}
		record, err := add(data)
		if err != nil {
			return err
		}
		index.Summaries = append(index.Summaries, frame.Summary)
		index.Frames = append(index.Frames, viewFrame{record, frame.PlayerStartNS, frame.PlayerEndNS, frame.ClockEpoch})
	}
	index.ScreenOffsets = file.Screen.Offsets
	for _, shot := range file.Screen.Shots {
		data, err := shot.Image()
		if err != nil {
			return err
		}
		record, err := add(data)
		if err != nil {
			return err
		}
		index.Shots = append(index.Shots, viewShot{record, shot.Epoch, shot.TimeNS, shot.CaptureMs, shot.Streamed})
	}
	for _, entry := range file.Memory {
		meta, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		data, err := entry.Snapshot()
		if err != nil {
			return err
		}
		saved := viewMemory{Meta: meta}
		if len(data) > 0 {
			if saved.Record, err = add(data); err != nil {
				return err
			}
		}
		index.Memory = append(index.Memory, saved)
	}
	track := func(target *[]byte, present bool, write func(io.Writer) error) {
		if !present || err != nil {
			return
		}
		var data bytes.Buffer
		err = write(&data)
		*target = data.Bytes()
	}
	track(&index.Energy, len(file.Energy.Samples) > 0, func(w io.Writer) error { return writeEnergy(w, file.Energy) })
	track(&index.Logs, len(file.Logs.Entries) > 0, func(w io.Writer) error { return writeLogs(w, file.Logs) })
	track(&index.GPU, len(file.GPU.Samples) > 0, func(w io.Writer) error { return writeGPU(w, file.GPU) })
	if err != nil {
		return err
	}

	var packed bytes.Buffer
	gz := gzip.NewWriter(&packed)
	if err := errors.Join(gob.NewEncoder(gz).Encode(index), gz.Close()); err != nil {
		return err
	}
	if packed.Len() > maxViewIndexSize {
		return errors.New("录制的索引过大，无法生成解析文件")
	}
	record, err := add(packed.Bytes())
	if err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	var head bytes.Buffer
	if err := binary.Write(&head, binary.LittleEndian, viewHeader{Magic: viewMagic, Version: ViewVersion,
		IndexOffset: uint64(record.Offset), IndexSize: record.Size, IndexCRC: record.CRC, Source: source}); err != nil {
		return err
	}
	_, err = out.WriteAt(head.Bytes(), 0)
	return err
}

// openView leaves in open for as long as any record refers to it.
func openView(in *os.File) (File, error) {
	h, err := readViewHeader(in)
	if err != nil {
		return File{}, err
	}
	store := &frameStore{file: in, cache: new(frameCache)}
	packed, err := (&frameRef{store: store, offset: int64(h.IndexOffset), size: h.IndexSize, crc: h.IndexCRC}).read()
	if err != nil {
		return File{}, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return File{}, errBadView
	}
	var index viewIndex
	if err := gob.NewDecoder(bufio.NewReader(io.LimitReader(gz, maxViewIndexSize))).Decode(&index); err != nil {
		return File{}, fmt.Errorf("%w：%v", errBadView, err)
	}
	if len(index.Summaries) != len(index.Frames) {
		return File{}, errBadView
	}
	ref := func(record viewRecord) (*frameRef, error) {
		if record.Offset < viewHeaderSize || record.Offset > int64(h.IndexOffset) || int64(record.Size) > int64(h.IndexOffset)-record.Offset {
			return nil, errBadView
		}
		return &frameRef{store: store, offset: record.Offset, size: record.Size, crc: record.CRC}, nil
	}

	var meta archiveMetadata
	if err := json.Unmarshal(index.Meta, &meta); err != nil {
		return File{}, errBadView
	}
	file := File{Handshake: meta.Handshake, SessionID: meta.SessionID, Phone: meta.Phone, Notes: meta.Notes}
	if len(index.Frames) > 0 {
		file.Frames = make([]profileframe.Frame, len(index.Frames))
	}
	for i, saved := range index.Frames {
		detail, err := ref(saved.Record)
		if err != nil {
			return File{}, err
		}
		file.Frames[i] = profileframe.Frame{Summary: index.Summaries[i], PlayerStartNS: saved.PlayerStartNS,
			PlayerEndNS: saved.PlayerEndNS, ClockEpoch: saved.ClockEpoch, Detail: detail}
	}
	file.Screen.Offsets = index.ScreenOffsets
	for _, saved := range index.Shots {
		image, err := ref(saved.Record)
		if err != nil {
			return File{}, err
		}
		file.Screen.Shots = append(file.Screen.Shots, screenshots.Shot{Epoch: saved.Epoch, TimeNS: saved.TimeNS,
			CaptureMs: saved.CaptureMs, Streamed: saved.Streamed, Load: image.read})
	}
	for _, saved := range index.Memory {
		var entry MemoryEntry
		if err := json.Unmarshal(saved.Meta, &entry); err != nil {
			return File{}, errBadView
		}
		if saved.Record.Size > 0 {
			snapshot, err := ref(saved.Record)
			if err != nil {
				return File{}, err
			}
			entry.Load = snapshot.read
		}
		file.Memory = append(file.Memory, entry)
	}
	if index.Energy != nil {
		if file.Energy, err = readEnergy(bytes.NewReader(index.Energy)); err != nil {
			return File{}, err
		}
	}
	if index.Logs != nil {
		if file.Logs, err = readLogs(bytes.NewReader(index.Logs)); err != nil {
			return File{}, err
		}
	}
	if index.GPU != nil {
		if file.GPU, err = readGPU(bytes.NewReader(index.GPU)); err != nil {
			return File{}, err
		}
	}
	return file, nil
}
