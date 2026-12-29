package services

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"unityperf/internal/upac"
)

// WebViewSuffix is appended to the archive's name. The web viewer looks for
// the parsed file at that address before it downloads the archive.
const WebViewSuffix = ".view"

// WebView reports on the parsed file of one archive.
type WebView struct {
	Path    string `json:"path"`
	View    string `json:"view"`
	Bytes   int64  `json:"bytes"`
	Created bool   `json:"created"` // False if it was already up to date.
	Error   string `json:"error,omitempty"`
}

// BuildWebViews parses the archive at path, or every archive below that
// directory, and saves the results next to them. Files that are up to date are
// left alone. One damaged archive does not stop the others.
func BuildWebViews(path string, force bool) ([]WebView, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(path), ".upac") {
			return nil, fmt.Errorf("%s 不是 .upac 存档", filepath.Base(path))
		}
		view, err := buildWebView(path, force)
		return []WebView{view}, err
	}
	views := []WebView{}
	failed := 0
	err = filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(name), ".upac") {
			return nil
		}
		view, err := buildWebView(name, force)
		if err != nil {
			view.Error = err.Error()
			failed++
		}
		views = append(views, view)
		return nil
	})
	if err == nil && failed > 0 {
		err = fmt.Errorf("%d 份录制生成失败", failed)
	}
	return views, err
}

func buildWebView(path string, force bool) (WebView, error) {
	result := WebView{Path: path, View: path + WebViewSuffix}
	identify := func() (upac.ViewSource, error) {
		info, err := os.Stat(path)
		if err != nil {
			return upac.ViewSource{}, err
		}
		source := upac.ViewSource{Size: uint64(info.Size()), ModTime: info.ModTime().UnixNano()}
		copy(source.Program[:], appVersion)
		return source, nil
	}
	source, err := identify()
	if err != nil {
		return result, err
	}
	if existing, err := upac.ReadViewSource(result.View); force || err != nil || existing != source {
		p := NewPerfService()
		defer p.ServiceShutdown()
		p.replayOnly = true
		file, err := p.readUPAC(path)
		if err != nil {
			return result, err
		}
		// An upload may still be in progress.
		if now, err := identify(); err != nil || now != source {
			return result, fmt.Errorf("%s 在解析期间被修改，请等上传完成后重试", filepath.Base(path))
		}
		if err := upac.SaveView(result.View, file, source); err != nil {
			return result, fmt.Errorf("无法保存解析文件：%w", err)
		}
		result.Created = true
	}
	info, err := os.Stat(result.View)
	if err != nil {
		return result, err
	}
	result.Bytes = info.Size()
	return result, nil
}
