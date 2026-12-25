package services

import (
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"unityperf/internal/gpucounters"
	"unityperf/internal/iosenergy"
	"unityperf/internal/profileframe"
	"unityperf/internal/protocol"
	"unityperf/internal/screenshots"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

const exportTimeLayout = "2006-01-02-150405"

type UPACExportInfo struct {
	Available     ExportSelection `json:"available"`
	FrameCount    int             `json:"frameCount"`
	Screens       int             `json:"screens"`
	Thumbnails    int             `json:"thumbnails"`
	Snapshots     int             `json:"snapshots"`
	PSS           int             `json:"pss"`
	EnergyMs      int64           `json:"energyMs"`
	EnergySamples int             `json:"energySamples"`
	GPUMs         int64           `json:"gpuMs"`
	GPUSamples    int             `json:"gpuSamples"`
	LogCount      int             `json:"logCount"`
	LogsDropped   uint64          `json:"logsDropped"`
	Stamp         string          `json:"stamp"`
	Revision      string          `json:"revision"`
}

// recordedData identifies what a live recording contains. Unity logs are left
// out: they arrive without a recording and are not worth a warning.
type recordedData struct {
	generation, frames                   uint64
	snapshots, pss, screens, energy, gpu int
}

func (d recordedData) empty() bool {
	return d.frames == 0 && d.snapshots == 0 && d.pss == 0 && d.screens == 0 && d.energy == 0 && d.gpu == 0
}

func (p *PerfService) recordedDataLocked() recordedData {
	data := recordedData{generation: p.captureGeneration, frames: p.session.Total(),
		screens: len(p.screen.track.Shots), energy: len(p.energy.track.Samples), gpu: len(p.gpu.track.Samples)}
	for _, entry := range p.memoryEntries {
		if entry.Source == "pss" {
			data.pss++
		} else {
			data.snapshots++
		}
	}
	return data
}

func (p *PerfService) recordedData() recordedData {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.recordedDataLocked()
}

// markSaved remembers a finished export that left nothing out. Take data
// before the export starts, so anything recorded meanwhile stays unsaved.
func (p *PerfService) markSaved(data recordedData, selection ExportSelection) {
	missing := (data.frames > 0 && !selection.Frames) || (data.screens > 0 && !selection.Screens) ||
		(data.energy > 0 && !selection.Energy) || (data.gpu > 0 && !selection.GPU) || (data.snapshots > 0 && !selection.Snapshots) || (data.pss > 0 && !selection.PSS)
	if missing {
		return
	}
	p.mu.Lock()
	p.savedData = data
	p.mu.Unlock()
	p.notifyUI()
}

func (p *PerfService) exportKeyLocked() string {
	return fmt.Sprintf("%s-%d", p.historyInstance, p.captureGeneration)
}

func (p *PerfService) exportSessionIDLocked() string {
	if p.exportSessionID == "" {
		p.exportSessionID = rand.Text()
	}
	return p.exportSessionID
}

func (p *PerfService) AvailableExportData() ExportSelection {
	return p.UPACExportInfo().Available
}

func (p *PerfService) UPACExportInfo() UPACExportInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	samples := p.energy.track.Samples
	info := UPACExportInfo{
		Stamp: time.Now().Format(exportTimeLayout), Revision: p.exportKeyLocked(),
		FrameCount: p.session.Len(), Screens: len(p.screen.track.Shots),
		EnergySamples: len(samples), GPUSamples: len(p.gpu.track.Samples), LogCount: len(p.playerLogs.track.Entries), LogsDropped: p.playerLogs.track.Dropped,
	}
	for i := 1; i < len(samples); i++ {
		if samples[i].Segment == samples[i-1].Segment {
			info.EnergyMs += samples[i].TimeNS/int64(time.Millisecond) - samples[i-1].TimeNS/int64(time.Millisecond)
		}
	}
	for i, row := range p.gpu.track.Samples {
		if i > 0 && row.Segment == p.gpu.track.Samples[i-1].Segment {
			info.GPUMs += row.TimeNS/int64(time.Millisecond) - p.gpu.track.Samples[i-1].TimeNS/int64(time.Millisecond)
		}
	}
	for _, row := range p.memoryEntries {
		if len(row.Thumbnail) > 0 {
			info.Thumbnails++
		}
		switch row.Source {
		case "snap":
			info.Snapshots++
		case "pss":
			info.PSS++
		}
	}
	info.Available = ExportSelection{Frames: info.FrameCount > 0, Screens: info.Screens+info.Thumbnails > 0, Snapshots: info.Snapshots > 0,
		PSS: info.PSS > 0, Energy: info.EnergySamples > 0, GPU: info.GPUSamples > 0, Logs: info.LogCount > 0}
	return info
}

// Snapshot all requested tracks under the same lock. Validation and I/O run
// outside it, so new incoming frames cannot change the other batch members.
func (p *PerfService) freezeExport(selection ExportSelection, expected string) (upac.File, error) {
	hs, _ := p.client.Handshake()
	p.mu.Lock()
	if expected != "" && expected != p.exportKeyLocked() {
		p.mu.Unlock()
		return upac.File{}, errors.New("录制会话已切换，请重新选择导出内容")
	}
	var raw [][]byte
	var frames, backup []profileframe.Frame
	rawCovers := p.session.RawCoversFrames()
	if selection.Frames {
		raw = p.session.Raw()
		frames = p.session.RangeFrames(0, p.session.Len())
	}
	notes := append([]string(nil), p.archiveNotes...)
	if hs == (protocol.Handshake{}) {
		hs = p.liveHS
	}
	if p.sourceFile != "" || hs == (protocol.Handshake{}) {
		hs = p.loadedHS
	}
	phone := p.capturePhone
	var memory []upac.MemoryEntry
	for _, entry := range p.memoryEntries {
		if (entry.Source == "pss" && selection.PSS) || (entry.Source == "snap" && selection.Snapshots) {
			if !selection.Screens {
				entry.Thumbnail = nil
			}
			memory = append(memory, entry)
		}
	}
	var screen screenshots.Track
	if selection.Screens {
		screen = p.screenTrackLocked()
	}
	var energy iosenergy.Track
	if selection.Energy {
		energy = p.energy.track
		energy.Samples = append([]iosenergy.Sample(nil), energy.Samples...)
		energy.Offsets = maps.Clone(energy.Offsets)
	}
	var gpu gpucounters.Track
	if selection.GPU {
		gpu = p.gpu.track
		gpu.Metrics = slices.Clone(gpu.Metrics)
		gpu.Samples = slices.Clone(gpu.Samples)
		gpu.Offsets = maps.Clone(gpu.Offsets)
	}
	var logs upac.LogTrack
	if selection.Logs {
		logs = p.playerLogs.track
		logs.Entries = append([]upac.UnityLog(nil), logs.Entries...)
	}
	sessionID := p.exportSessionIDLocked()
	p.mu.Unlock()
	// Validate the same frozen snapshot that will be written. A chunk may
	// arrive just before its decoded frame, or the raw buffer may be full.
	if len(raw) > 0 {
		if onlyStreamMetadata(raw) {
			raw = nil
		} else if !rawCovers && len(frames) > 0 {
			// Checking takes a full decode, and the answer is already known.
			notes = append(notes, "录制超出原始流的保存上限，已保存可见帧、调用树及时间线。")
			raw = nil
		} else if err := unityprofiler.CheckFrameWindow(raw, frames); err != nil {
			if len(frames) == 0 {
				return upac.File{}, err
			}
			notes = append(notes, "原始流与已记录帧不一致，已保存可见帧、调用树及时间线。")
			raw = nil
		} else {
			frames, backup = nil, frames
		}
	}
	if len(raw) == 0 && len(memory) == 0 && len(frames) == 0 && len(energy.Samples) == 0 && len(gpu.Samples) == 0 && len(screen.Shots) == 0 && len(logs.Entries) == 0 {
		return upac.File{}, errors.New("所选类型没有可导出的数据")
	}
	if len(frames) > 0 && len(notes) == 0 {
		notes = []string{"保存了已解析的帧数据；原始 PD3U 数据流不可用。"}
	}
	return upac.File{SessionID: sessionID, Logs: logs, Energy: energy, GPU: gpu, Frames: frames, Notes: notes, Memory: memory, Phone: phone, Handshake: hs, Raw: raw, Backup: backup, Screen: screen}, nil
}

type exportPart struct {
	path string
	file upac.File
}

// Thumbnails stay with their originating snapshot or PSS record. A screen
// archive only exists when a standalone screenshot track was captured.
func splitExport(dir, stamp string, capture upac.File, filenames map[string]string) []exportPart {
	var parts []exportPart
	add := func(key, name string, f upac.File) {
		f.SessionID, f.Handshake, f.Phone = capture.SessionID, capture.Handshake, capture.Phone
		file, ok := filenames[key]
		if !ok {
			file = name + "-" + stamp + ".upac"
		}
		parts = append(parts, exportPart{filepath.Join(dir, file), f})
	}
	var snaps, pss []upac.MemoryEntry
	for _, entry := range capture.Memory {
		switch entry.Source {
		case "snap":
			snaps = append(snaps, entry)
		case "pss":
			pss = append(pss, entry)
		}
	}
	if len(snaps) > 0 {
		add("snapshots", "内存", upac.File{Memory: snaps})
	}
	if len(capture.Energy.Samples) > 0 {
		add("energy", "功耗", upac.File{Energy: capture.Energy})
	}
	if len(capture.GPU.Samples) > 0 {
		add("gpu", "GPU硬件", upac.File{GPU: capture.GPU})
	}
	if len(capture.Frames)+len(capture.Raw) > 0 {
		add("frames", "性能帧", upac.File{Frames: capture.Frames, Raw: capture.Raw, Backup: capture.Backup, Notes: capture.Notes})
	}
	if len(pss) > 0 {
		add("pss", "PSS", upac.File{Memory: pss})
	}
	if len(capture.Screen.Shots) > 0 {
		add("screens", "截图", upac.File{Screen: capture.Screen})
	}
	if len(capture.Logs.Entries) > 0 {
		add("logs", "Unity日志", upac.File{Logs: capture.Logs})
	}
	return parts
}

// ExportCaptureSelected keeps the legacy explicit-path API and CLI semantics.
func (p *PerfService) ExportCaptureSelected(path string, selection ExportSelection) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("导出路径为空")
	}
	if strings.EqualFold(filepath.Ext(path), ".data") {
		return errors.New("请通过「导出 Unity .data」选择 Editor，或保存为 .upac")
	}
	result, err := p.ExportCaptureReport(path, selection)
	if err != nil {
		return err
	}
	return result.incomplete()
}

func (p *PerfService) writeExportPart(target string, part exportPart, index, count int) error {
	p.mu.Lock()
	emit := p.emit
	p.mu.Unlock()
	lastUpdate := time.Time{}
	lastPercent := 0
	progress := func(done, total int) {
		if emit == nil || total <= 0 {
			return
		}
		percent := int((int64(index)*int64(total) + int64(done)) * 99 / (int64(total) * int64(count)))
		if percent > lastPercent && (done == total || time.Since(lastUpdate) >= importProgressMinInterval) {
			lastUpdate, lastPercent = time.Now(), percent
			emit(ExportProgressEventName, ExportProgressEvent{Path: target, Percent: percent})
		}
	}
	if err := upac.SaveFileWithProgress(part.path, part.file, progress); err != nil {
		return fmt.Errorf("保存 %s 失败：%w", filepath.Base(part.path), err)
	}
	progress(1, 1)
	return nil
}

type UPACExportResult struct {
	Paths     []string `json:"paths"`
	SessionID string   `json:"sessionId"`
	// Warnings lists data that is missing and files saved somewhere else.
	Warnings []string `json:"warnings"`
}

// ExportUPAC selects a directory for split output or a single path for a
// combined export. The dialog's revision prevents a pending picker from
// exporting a different session after a CLI import, clear or reconnect.
func (p *PerfService) ExportUPAC(target string, selection ExportSelection, split bool, stamp, revision string) (UPACExportResult, error) {
	return p.ExportNamedUPAC(target, selection, split, stamp, revision, nil)
}

var reservedExportName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[1-9¹²³]) *(\.|$)`)

func validateExportName(name string) error {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if !strings.EqualFold(ext, ".upac") || stem == "" || stem != strings.TrimSpace(stem) ||
		strings.HasSuffix(stem, ".") || strings.ContainsAny(name, `<>:"/\|?*`) ||
		strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 ||
		reservedExportName.MatchString(stem) || len(utf16.Encode([]rune(name))) > 255 {
		return fmt.Errorf("无效的 UPAC 文件名 %q", name)
	}
	return nil
}

// Split names are keyed by track so reordering or disabling a track never
// transfers a user-supplied filename to another file.
func (p *PerfService) ExportNamedUPAC(target string, selection ExportSelection, split bool, stamp, revision string, filenames map[string]string) (UPACExportResult, error) {
	var result UPACExportResult
	if strings.TrimSpace(target) == "" {
		return result, errors.New("请选择导出位置")
	}
	if split {
		if _, err := time.Parse(exportTimeLayout, stamp); err != nil {
			return result, errors.New("导出时间无效")
		}
		st, err := os.Stat(target)
		if err != nil {
			return result, err
		}
		if !st.IsDir() {
			return result, errors.New("独立导出需要选择文件夹")
		}
		for _, name := range filenames {
			if err := validateExportName(name); err != nil {
				return result, err
			}
		}
	} else if err := validateExportName(filepath.Base(target)); err != nil {
		return result, err
	}
	recorded := p.recordedData()
	capture, err := p.freezeExport(selection, revision)
	if err != nil {
		return result, err
	}
	parts := []exportPart{{target, capture}}
	if split {
		parts = splitExport(target, stamp, capture, filenames)
		for i, part := range parts {
			for _, prev := range parts[:i] {
				if strings.EqualFold(part.path, prev.path) {
					return result, errors.New("本次导出的文件名不能重复")
				}
			}
		}
	}
	if len(parts) == 0 {
		return result, errors.New("所选类型没有可导出的数据")
	}
	result.SessionID = capture.SessionID
	var failures []error
	for i, part := range parts {
		reserved, err := reserveExportPath(part.path)
		if err == nil {
			part.path = reserved
		}
		// Without a reservation the write fails too and moves to another folder.
		path, warnings, err := p.saveExportPart(target, part, i, len(parts))
		if reserved != "" && path != reserved {
			_ = os.Remove(reserved)
		}
		if err != nil {
			failures = append(failures, err)
			result.Warnings = append(result.Warnings, err.Error())
			continue
		}
		result.Paths = append(result.Paths, path)
		result.Warnings = append(result.Warnings, warnings...)
	}
	if len(result.Paths) == 0 {
		return UPACExportResult{}, exportFailed(errors.Join(failures...))
	}
	if len(result.Warnings) == 0 {
		p.markSaved(recorded, selection)
	}
	return result, nil
}

// Reserve with exclusive creation, including when two exports race in the
// same second. SaveFileWithProgress replaces the reservation after encoding.
func reserveExportPath(path string) (string, error) {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 0; i < 10000; i++ {
		name := path
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err = f.Close(); err != nil {
			_ = os.Remove(name)
			return "", err
		}
		return name, nil
	}
	return "", errors.New("同名文件过多，请选择其他导出位置")
}
