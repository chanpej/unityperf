package services

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"unityperf/internal/upac"
)

// saveExportPart writes one archive and, if that fails, saves as much as
// possible: first without the data that cannot be written, then in another
// folder. It returns the final path and what the user has to know.
func (p *PerfService) saveExportPart(target string, part exportPart, index, count int) (string, []string, error) {
	first := p.writeExportPart(target, part, index, count)
	if first == nil {
		return part.path, nil, nil
	}
	p.logf("导出失败，尝试保住其余数据：%v", first)
	file, warnings := upac.Salvage(part.file)
	if file.Empty() {
		return "", nil, first
	}
	part.file = file
	if len(warnings) > 0 {
		if p.writeExportPart(target, part, index, count) == nil {
			return part.path, warnings, nil
		}
	}
	// Nothing is wrong with the data, so the place is: a full disk, a missing
	// drive, or a folder without write permission.
	for _, dir := range p.rescueFolders() {
		if os.MkdirAll(dir, 0700) != nil {
			continue
		}
		path, err := reserveExportPath(filepath.Join(dir, filepath.Base(part.path)))
		if err != nil {
			continue
		}
		if err := p.writeExportPart(target, exportPart{path, part.file}, index, count); err != nil {
			_ = os.Remove(path)
			continue
		}
		return path, append(warnings, fmt.Sprintf("原位置无法写入，已改存到 %s。原因：%v", path, first)), nil
	}
	return "", nil, first
}

func (p *PerfService) rescueFolders() []string {
	if p.rescueDir != "" {
		return []string{p.rescueDir}
	}
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "Documents", "UnityPerf", "应急保存"))
	}
	return append(dirs, filepath.Join(os.TempDir(), "UnityPerf-应急保存"))
}

func exportFailed(err error) error {
	return fmt.Errorf("%w。录制仍保留在程序中，请不要关闭，换个位置再试", err)
}

// ExportCaptureReport saves to an explicit path and reports missing data in
// the result. Paths names another folder if the requested one is unusable.
func (p *PerfService) ExportCaptureReport(path string, selection ExportSelection) (UPACExportResult, error) {
	recorded := p.recordedData()
	capture, err := p.freezeExport(selection, "")
	if err != nil {
		return UPACExportResult{}, err
	}
	saved, warnings, err := p.saveExportPart(path, exportPart{path, capture}, 0, 1)
	if err != nil {
		return UPACExportResult{}, exportFailed(err)
	}
	if len(warnings) == 0 {
		p.markSaved(recorded, selection)
	}
	return UPACExportResult{Paths: []string{saved}, SessionID: capture.SessionID, Warnings: warnings}, nil
}

func (result UPACExportResult) incomplete() error {
	if len(result.Warnings) == 0 {
		return nil
	}
	err := fmt.Errorf("已保存到 %s，但不完整", result.Paths[0])
	for _, warning := range result.Warnings {
		err = errors.Join(err, errors.New(warning))
	}
	return err
}
