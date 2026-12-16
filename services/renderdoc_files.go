package services

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"unityperf/internal/adbforward"
)

func renderDocRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Documents", "UnityPerf", "RenderDoc"), nil
}

var (
	renderDocSessionDir = regexp.MustCompile(`^([^-]+)-[0-9]{8}-[0-9]{6}-[0-9]+$`)
	renderDocFrameName  = regexp.MustCompile(`(?i)^frame-([0-9]+)-[0-9]+\.rdc$`)
)

// RenderDocHistory reads only metadata. The capture helper validates the RDC
// before renaming the temporary .part file into its final frame-*.rdc name.
func (p *PerfService) RenderDocHistory() ([]RenderDocCapture, error) {
	root, err := renderDocRoot()
	if err != nil {
		return nil, err
	}
	captures := []RenderDocCapture{}
	sessions, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return captures, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 RenderDoc 历史目录失败：%w", err)
	}
	for _, session := range sessions {
		if !session.IsDir() || session.Type()&os.ModeSymlink != 0 {
			continue
		}
		match := renderDocSessionDir.FindStringSubmatch(session.Name())
		if match == nil || adbforward.ValidatePackageID(match[1]) != nil {
			continue
		}
		dir := filepath.Join(root, session.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, file := range files {
			name := renderDocFrameName.FindStringSubmatch(file.Name())
			if name == nil || !file.Type().IsRegular() {
				continue
			}
			frame, err := strconv.ParseUint(name[1], 10, 64)
			if err != nil {
				continue
			}
			info, err := file.Info()
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			captures = append(captures, RenderDocCapture{
				Name: file.Name(), Path: filepath.Join(dir, file.Name()), PackageID: match[1],
				Frame: frame, Size: info.Size(), SavedAt: info.ModTime().UnixMilli(),
			})
		}
	}
	slices.SortStableFunc(captures, func(a, b RenderDocCapture) int {
		return cmp.Compare(b.SavedAt, a.SavedAt)
	})
	return captures, nil
}

// Manual imports may live outside the history directory. Reject network and
// device paths before touching the filesystem, including mixed UNC separators.
func validateRenderDocFile(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") ||
		strings.IndexFunc(path, unicode.IsControl) >= 0 || strings.Contains(path[len(filepath.VolumeName(path)):], ":") {
		return "", errors.New("请选择本机 .rdc 文件的绝对路径")
	}
	path = filepath.Clean(path)
	if !strings.EqualFold(filepath.Ext(path), ".rdc") {
		return "", errors.New("请选择 .rdc 抓帧文件")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("无法读取抓帧文件：%w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("%s 不是有效的非空 .rdc 文件", filepath.Base(path))
	}
	return path, nil
}

func (p *PerfService) CopyRenderDocFiles(paths []string) error {
	return copyRenderDocFiles(paths, copyFilesToClipboard)
}

func copyRenderDocFiles(paths []string, copyFiles func([]string) error) error {
	if len(paths) == 0 {
		return errors.New("请先选择要复制的 .rdc 文件")
	}
	files := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		file, err := validateRenderDocFile(path)
		if err != nil {
			return err
		}
		key := strings.ToLower(file)
		if !seen[key] {
			seen[key] = true
			files = append(files, file)
		}
	}
	return copyFiles(files)
}
