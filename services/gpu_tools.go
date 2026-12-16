package services

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"unityperf/internal/rdpack"
)

const renderDocExe = "qrenderdoc.exe"
const embeddedTool = "builtin"

type RenderDocPaths struct {
	Standard string `json:"standard"`
	Meta     string `json:"meta"`
	Bundled  string `json:"bundled,omitempty"`
}

// RenderDocTools only checks files and never launches a tool during discovery.
func (p *PerfService) RenderDocTools() RenderDocPaths {
	if rdpack.Available() {
		return RenderDocPaths{Standard: embeddedTool, Bundled: rdpack.Version}
	}
	return discoverRenderDoc()
}

func discoverRenderDoc() RenderDocPaths {
	var paths RenderDocPaths
	findRenderDoc := func(dir string) {
		exe := filepath.Join(dir, renderDocExe)
		if !gpuRegularFile(exe) {
			return
		}
		slot := &paths.Standard
		// The Quest fork ships a qrenderdoc.exe too, but uses Oculus APKs.
		if strings.Contains(strings.ToLower(filepath.Base(dir)), "metaquest") ||
			gpuRegularFile(filepath.Join(dir, "plugins", "android", "com.oculus.renderdoccmd.arm64.apk")) {
			slot = &paths.Meta
		}
		if *slot == "" {
			*slot = exe
		}
	}
	findInstalls := func(root string) {
		if !filepath.IsAbs(root) {
			return
		}
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(strings.ToLower(entry.Name()), "renderdoc") {
				findRenderDoc(filepath.Join(root, entry.Name()))
			}
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(local) {
		tools := filepath.Join(local, "UnityPerf", "Tools")
		findRenderDoc(filepath.Join(tools, "RenderDoc_1.34_64"))
		findInstalls(tools)
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		findInstalls(os.Getenv(key))
	}
	// Ignore relative PATH entries and never search the current directory.
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if paths.Standard != "" && paths.Meta != "" {
			break
		}
		if filepath.IsAbs(dir) {
			findRenderDoc(dir)
		}
	}
	return paths
}

func gpuRegularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func resolveRenderDoc(path string) (string, error) {
	if path == embeddedTool || (path == "" && rdpack.Available()) {
		return rdpack.Executable()
	}
	if path == "" {
		path = discoverRenderDoc().Standard
		if path == "" {
			return "", errors.New("未找到通用版 RenderDoc，请指定 qrenderdoc.exe 路径")
		}
	}
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), renderDocExe) || !gpuRegularFile(path) {
		return "", errors.New("请指定有效的 qrenderdoc.exe 绝对路径")
	}
	return path, nil
}

func renderDocCommand(path, capture string) (*exec.Cmd, error) {
	if path == embeddedTool || path == "" {
		path = discoverRenderDoc().Standard
		if path == "" {
			return nil, errors.New("未安装独立版 RenderDoc，可用内置查看器打开文件")
		}
	}
	exe, err := resolveRenderDoc(path)
	if err != nil {
		return nil, err
	}
	var args []string
	if capture != "" {
		capture = filepath.Clean(capture)
		if !filepath.IsAbs(capture) || !strings.EqualFold(filepath.Ext(capture), ".rdc") || !gpuRegularFile(capture) {
			return nil, errors.New("请指定有效的 .rdc 文件绝对路径")
		}
		args = append(args, capture)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	return cmd, nil
}

// OpenRenderDoc is called only for an explicit launch or open-file action.
func (p *PerfService) OpenRenderDoc(path, capture string) error {
	cmd, err := renderDocCommand(path, capture)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 %s：%w", filepath.Base(cmd.Path), err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
