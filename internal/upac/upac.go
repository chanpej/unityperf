// Package upac stores unityperf sessions without pretending to be a
// Unity Editor .data file. A UPAC archive preserves the original PD3U message
// bodies so newer decoders can replay old captures losslessly.
package upac

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"unityperf/internal/gpucounters"
	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/unityprofiler"
)

const (
	Version          uint16 = 2
	headerSize              = 20
	maxChunks               = 1 << 24
	maxMetadataBytes        = 1 << 20
	maxRawBytes             = 1 << 30
	maxScreenBytes          = 512 << 20
	screenFlag       uint16 = 1
)

var (
	Magic                 = [4]byte{'U', 'P', 'A', 'C'}
	ErrBadMagic           = errors.New("不是有效的 unityperf .upac 存档")
	ErrUnsupportedVersion = errors.New("UPAC 存档版本不受支持")
	ErrNoRawData          = errors.New("没有可保存的原始 PD3U 数据")
)

// File is a complete native capture. Raw contains Player-to-Editor
// MsgIDProfilerData bodies in receive order, including the PD3U stream header.
type PhoneInfo struct {
	Serial   string `json:"serial"`
	Model    string `json:"model"`
	Brand    string `json:"brand"`
	Android  string `json:"android"`
	SDK      string `json:"sdk"`
	ABI      string `json:"abi"`
	SoC      string `json:"soc"` // Empty in recordings made before v0.2.9.
	GPU      string `json:"gpu"`
	Screen   string `json:"screen"`
	Memory   string `json:"memory"`
	IP       string `json:"ip"`
	Endpoint string `json:"endpoint"`
}

// archiveMetadata keeps handshake keys at the root for existing UPAC v2 readers.
type archiveMetadata struct {
	protocol.Handshake
	SessionID string     `json:"sessionId,omitempty"`
	Phone     *PhoneInfo `json:"phone,omitempty"`
	Notes     []string   `json:"notes,omitempty"`
}

type File struct {
	SessionID string
	Logs      LogTrack
	Energy    iosenergy.Track
	GPU       gpucounters.Track
	Frames    []profileframe.Frame
	Notes     []string
	Memory    []MemoryEntry
	Phone     *PhoneInfo
	Handshake protocol.Handshake
	Raw       [][]byte
	Screen    screenshots.Track

	// Backup holds the decoded frames of Raw. It is not written, but lets
	// Salvage keep the recording if Raw turns out to be unusable.
	Backup []profileframe.Frame
}

type header struct {
	Magic      [4]byte
	Version    uint16
	Flags      uint16
	FrameSize  uint16 // Reserved: retained for the retired UPAC v1 layout.
	Reserved   uint16
	ChunkCount uint32
	MetaLen    uint32
}

func (h header) writeTo(w io.Writer) error {
	var data [headerSize]byte
	copy(data[0:4], h.Magic[:])
	binary.LittleEndian.PutUint16(data[4:6], h.Version)
	binary.LittleEndian.PutUint16(data[6:8], h.Flags)
	binary.LittleEndian.PutUint16(data[8:10], h.FrameSize)
	binary.LittleEndian.PutUint16(data[10:12], h.Reserved)
	binary.LittleEndian.PutUint32(data[12:16], h.ChunkCount)
	binary.LittleEndian.PutUint32(data[16:20], h.MetaLen)
	return writeAll(w, data[:])
}

func readHeader(r io.Reader) (header, error) {
	var data [headerSize]byte
	if _, err := io.ReadFull(r, data[:]); err != nil {
		return header{}, err
	}
	var h header
	copy(h.Magic[:], data[0:4])
	h.Version = binary.LittleEndian.Uint16(data[4:6])
	h.Flags = binary.LittleEndian.Uint16(data[6:8])
	h.FrameSize = binary.LittleEndian.Uint16(data[8:10])
	h.Reserved = binary.LittleEndian.Uint16(data[10:12])
	h.ChunkCount = binary.LittleEndian.Uint32(data[12:16])
	h.MetaLen = binary.LittleEndian.Uint32(data[16:20])
	return h, nil
}

// SaveFile writes a native .upac archive.
func SaveFile(path string, file File) error {
	return SaveFileWithProgress(path, file, nil)
}

func SaveFileWithProgress(path string, file File, progress func(done, total int)) error {
	if file.empty() {
		return ErrNoRawData
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".upac-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	buffered := bufio.NewWriterSize(out, 1<<20)
	err = encode(buffered, file, progress)
	if err == nil {
		err = buffered.Flush()
	}
	if err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return replaceFile(out.Name(), path)
}

// Encode serializes a native archive to w.
func Encode(w io.Writer, file File) error {
	return encode(w, file, nil)
}

func (file File) empty() bool {
	return len(file.Raw) == 0 && len(file.Memory) == 0 && len(file.Frames) == 0 && len(file.Energy.Samples) == 0 && len(file.GPU.Samples) == 0 && len(file.Screen.Shots) == 0 && len(file.Logs.Entries) == 0
}

func encode(w io.Writer, file File, progress func(done, total int)) error {
	if file.empty() {
		return ErrNoRawData
	}
	if len(file.Raw) > maxChunks {
		return fmt.Errorf("原始 PD3U 分块数 %d 超过上限 %d", len(file.Raw), maxChunks)
	}
	if err := validateDictionary(file.Raw); err != nil {
		return err
	}
	metadata, err := json.Marshal(archiveMetadata{Handshake: file.Handshake, SessionID: file.SessionID, Phone: file.Phone, Notes: file.Notes})
	if err != nil {
		return fmt.Errorf("编码握手信息失败：%w", err)
	}
	if len(metadata) > maxMetadataBytes {
		return fmt.Errorf("握手信息过大（%d 字节）", len(metadata))
	}
	var flags uint16
	var screenBytes countingWriter
	if len(file.Screen.Shots) > 0 {
		err = writeScreens(&screenBytes, file.Screen)
		if err != nil || screenBytes > maxScreenBytes || len(file.Screen.Shots) > screenshots.MaxShots {
			return errors.New("截图数据无法保存或超过上限")
		}
		flags = screenFlag
	}
	if len(file.Frames) > 0 && len(file.Raw) > 0 {
		return errors.New("archive cannot contain both raw and decoded frames")
	}
	if len(file.Memory) > 0 {
		flags |= memoryFlag
	}
	if len(file.Frames) > 0 {
		flags |= framesFlag
	}
	if len(file.Energy.Samples) > 0 {
		flags |= energyFlag
	}
	if len(file.Logs.Entries) > 0 {
		flags |= logFlag
	}
	if len(file.GPU.Samples) > 0 {
		flags |= gpuFlag
	}
	if err := (header{Magic: Magic, Version: versionForFlags(flags), Flags: flags, ChunkCount: uint32(len(file.Raw)), MetaLen: uint32(len(metadata))}).writeTo(w); err != nil {
		return err
	}
	if err := writeAll(w, metadata); err != nil {
		return err
	}
	totalRawBytes := 0
	for i, body := range file.Raw {
		if len(body) > unityprofiler.MaxPayloadSize {
			return fmt.Errorf("第 %d 个 PD3U 分块过大（%d 字节）", i, len(body))
		}
		if len(body) > maxRawBytes-totalRawBytes {
			return fmt.Errorf("原始 PD3U 数据超过上限 %d 字节", maxRawBytes)
		}
		var length [4]byte
		binary.LittleEndian.PutUint32(length[:], uint32(len(body)))
		if err := writeAll(w, length[:]); err != nil {
			return err
		}
		if err := writeAll(w, body); err != nil {
			return err
		}
		totalRawBytes += len(body)
		if progress != nil {
			progress(i+1, len(file.Raw))
		}
	}
	if flags&screenFlag != 0 {
		var length [4]byte
		binary.LittleEndian.PutUint32(length[:], uint32(screenBytes))
		if err := writeAll(w, length[:]); err != nil {
			return err
		}
		if err := writeScreens(w, file.Screen); err != nil {
			return err
		}
	}
	if len(file.Memory) > 0 {
		if err := writeMemory(w, file.Memory); err != nil {
			return err
		}
	}
	if len(file.Frames) > 0 {
		if err := writeFrames(w, file.Frames, progress); err != nil {
			return err
		}
	}
	if flags&energyFlag != 0 {
		if err := writeEnergy(w, file.Energy); err != nil {
			return err
		}
	}
	if flags&logFlag != 0 {
		if err := writeLogs(w, file.Logs); err != nil {
			return err
		}
	}
	if flags&gpuFlag != 0 {
		return writeGPU(w, file.GPU)
	}
	return nil
}

// replaceFile also handles a target that OpenFile still reads frames from. Some
// Windows versions refuse to replace an open file but allow renaming it.
func replaceFile(from, to string) error {
	err := os.Rename(from, to)
	if err == nil {
		return nil
	}
	if info, statErr := os.Lstat(to); statErr != nil || !info.Mode().IsRegular() {
		return err
	}
	aside := from + ".old"
	if os.Rename(to, aside) != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return errors.Join(err, os.Rename(aside, to))
	}
	_ = os.Remove(aside)
	return nil
}

// LoadFile reads a native .upac archive.
func LoadFile(path string) (File, error) {
	in, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer in.Close()
	return Decode(in)
}

func versionForFlags(flags uint16) uint16 {
	switch {
	case flags&gpuFlag != 0:
		return gpuVersion
	case flags&logFlag != 0:
		return logVersion
	case flags&energyFlag != 0:
		return energyVersion
	case flags&framesFlag != 0:
		return framesVersion
	case flags&memoryFlag != 0:
		return memoryVersion
	default:
		return Version
	}
}

// Decode reads a native archive from r.
func Decode(r io.Reader) (File, error) {
	return decode(r, readFrames, nil)
}

func decode(r io.Reader, readFrames func(io.Reader) ([]profileframe.Frame, error), visitRaw func(index, total int, body []byte)) (File, error) {
	h, err := readHeader(r)
	if err != nil {
		return File{}, err
	}
	if h.Magic != Magic {
		return File{}, ErrBadMagic
	}
	if h.Version < Version || h.Version > gpuVersion {
		return File{}, fmt.Errorf("%w：%d", ErrUnsupportedVersion, h.Version)
	}
	if h.MetaLen > maxMetadataBytes {
		return File{}, fmt.Errorf("握手信息过大（%d 字节）", h.MetaLen)
	}
	if h.Flags & ^(screenFlag|memoryFlag|framesFlag|energyFlag|logFlag|gpuFlag) != 0 ||
		h.Version != versionForFlags(h.Flags) || (h.Flags&framesFlag != 0 && h.ChunkCount != 0) {
		return File{}, errors.New("无效的 UPAC 功能标记")
	}
	if h.ChunkCount == 0 && h.Flags == 0 {
		return File{}, ErrNoRawData
	}
	if h.ChunkCount > maxChunks {
		return File{}, fmt.Errorf("原始 PD3U 分块数 %d 超过上限 %d", h.ChunkCount, maxChunks)
	}

	metadata := make([]byte, h.MetaLen)
	if _, err := io.ReadFull(r, metadata); err != nil {
		return File{}, fmt.Errorf("读取握手信息失败：%w", err)
	}
	var out File
	var meta archiveMetadata
	if err := json.Unmarshal(metadata, &meta); err != nil {
		return File{}, fmt.Errorf("握手信息损坏：%w", err)
	}
	out.Handshake, out.Phone, out.Notes = meta.Handshake, meta.Phone, meta.Notes
	out.SessionID = meta.SessionID
	if visitRaw == nil {
		out.Raw = make([][]byte, h.ChunkCount)
		visitRaw = func(index, _ int, body []byte) { out.Raw[index] = body }
	}
	totalRawBytes := 0
	for i := range int(h.ChunkCount) {
		var length [4]byte
		if _, err := io.ReadFull(r, length[:]); err != nil {
			return File{}, fmt.Errorf("读取第 %d 个 PD3U 分块长度失败：%w", i, err)
		}
		n := binary.LittleEndian.Uint32(length[:])
		if n > unityprofiler.MaxPayloadSize {
			return File{}, fmt.Errorf("第 %d 个 PD3U 分块过大（%d 字节）", i, n)
		}
		if int(n) > maxRawBytes-totalRawBytes {
			return File{}, fmt.Errorf("原始 PD3U 数据超过上限 %d 字节", maxRawBytes)
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return File{}, fmt.Errorf("读取第 %d 个 PD3U 分块失败：%w", i, err)
		}
		totalRawBytes += int(n)
		visitRaw(i, int(h.ChunkCount), body)
	}
	if h.Flags&screenFlag != 0 {
		var length [4]byte
		if _, err := io.ReadFull(r, length[:]); err != nil {
			return File{}, err
		}
		size := binary.LittleEndian.Uint32(length[:])
		if size > maxScreenBytes {
			return File{}, errors.New("截图数据超过上限")
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return File{}, err
		}
		if err := json.Unmarshal(data, &out.Screen); err != nil {
			return File{}, fmt.Errorf("截图轨道损坏：%w", err)
		}
		if len(out.Screen.Shots) == 0 && h.ChunkCount == 0 && h.Flags == screenFlag {
			return File{}, ErrNoRawData
		}
		if len(out.Screen.Shots) > screenshots.MaxShots {
			return File{}, errors.New("截图数量超过上限")
		}
		for index, shot := range out.Screen.Shots {
			if len(shot.JPEG) == 0 || shot.Epoch <= 0 || (index > 0 && (shot.Epoch < out.Screen.Shots[index-1].Epoch || shot.TimeNS < out.Screen.Shots[index-1].TimeNS)) {
				return File{}, errors.New("截图轨道无效")
			}
		}
	}
	if h.Flags&memoryFlag != 0 {
		out.Memory, err = readMemory(r)
		if err != nil {
			return File{}, err
		}
	}
	if h.Flags&framesFlag != 0 {
		out.Frames, err = readFrames(r)
		if err != nil {
			return File{}, err
		}
	}
	if h.Flags&energyFlag != 0 {
		out.Energy, err = readEnergy(r)
		if err != nil {
			return File{}, err
		}
	}
	if h.Flags&logFlag != 0 {
		out.Logs, err = readLogs(r)
		if err != nil {
			return File{}, fmt.Errorf("读取 Unity 日志失败：%w", err)
		}
	}
	if h.Flags&gpuFlag != 0 {
		out.GPU, err = readGPU(r)
		if err != nil {
			return File{}, fmt.Errorf("读取 GPU 计数器失败：%w", err)
		}
	}
	var trailing [1]byte
	if _, err := io.ReadFull(r, trailing[:]); err == nil {
		return File{}, errors.New("UPAC 存档末尾存在意外数据")
	} else if err != io.EOF {
		return File{}, err
	}
	return out, nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
