//go:build !js

package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// 本文件收拢所有直接依赖 Wails 桌面运行时的方法。其余代码同时编译成
// 桌面版和网页版（GOOS=js），不要在别处引入 application 包。

// ServiceStartup 在 Wails 应用启动时注入事件发射器，并打开诊断日志。
func (p *PerfService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	app := application.Get()
	p.mu.Lock()
	p.emit = func(name string, data any) { app.Event.Emit(name, data) }
	p.mu.Unlock()
	p.openLog()

	return nil
}

// RestartApp quits, and main starts the program again once everything is shut
// down. Both at once would compete for the phone's connection.
func (p *PerfService) RestartApp(discardUnsaved bool) error {
	app := application.Get()
	if app == nil {
		return errors.New("请在桌面应用中重启")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := p.prepareRestart(exe, discardUnsaved); err != nil {
		return err
	}
	// Quit waits for the event loop, which may be waiting for this call.
	go app.Quit()
	return nil
}

func (p *PerfService) prepareRestart(exe string, discardUnsaved bool) error {
	// The window's own warning may be a moment old.
	if !discardUnsaved && p.Status().Unsaved {
		return errors.New("当前录制还没保存，请先保存")
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("找不到程序文件，请手动重新打开：%w", err)
	}
	p.mu.Lock()
	p.restartPath = exe
	p.mu.Unlock()
	return nil
}

// FinishRestart starts the program again if RestartApp asked for it. It is not
// a method, so the windows cannot call it.
func FinishRestart(p *PerfService) error {
	p.mu.Lock()
	exe := p.restartPath
	p.restartPath = ""
	p.mu.Unlock()
	if exe == "" {
		return nil
	}
	next := exec.Command(exe)
	next.Dir = filepath.Dir(exe)
	if err := next.Start(); err != nil {
		return err
	}
	return next.Process.Release()
}

// themeFile remembers the last theme for the window that opens before the page
// can say which one it uses. The page's own setting stays authoritative.
func themeFile() (string, error) {
	base, err := os.UserCacheDir()
	return filepath.Join(base, "unityperf", "window-theme"), err
}

func windowColour(dark bool) application.RGBA {
	if dark {
		return application.NewRGB(21, 23, 28) // --bg in desktop.css
	}
	return application.NewRGB(255, 255, 255)
}

func windowTheme(dark bool) application.Theme {
	if dark {
		return application.Dark
	}
	return application.Light
}

// WindowStyle returns the colours for a new window.
func WindowStyle() (application.RGBA, application.Theme) {
	path, err := themeFile()
	if err != nil {
		return windowColour(false), windowTheme(false)
	}
	saved, _ := os.ReadFile(path)
	dark := string(saved) == "dark"
	return windowColour(dark), windowTheme(dark)
}

func saveWindowTheme(dark bool) error {
	path, err := themeFile()
	if err != nil {
		return err
	}
	if !dark {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("dark"), 0o644)
}

// SetDarkWindow matches the native windows to the page's theme.
func (p *PerfService) SetDarkWindow(dark bool) error {
	if app := application.Get(); app != nil {
		for _, window := range app.Window.GetAll() {
			window.SetBackgroundColour(windowColour(dark))
		}
	}
	return saveWindowTheme(dark)
}

func (p *PerfService) ShowMemoryWindow() {
	p.memoryWindowMu.Lock()
	defer p.memoryWindowMu.Unlock()
	app := application.Get()
	if w, ok := app.Window.GetByName("memory-snapshots"); ok {
		if w.IsMinimised() {
			w.Restore()
		}
		w.Show()
		w.Focus()
		return
	}
	colour, theme := WindowStyle()
	app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "memory-snapshots", Title: "内存快照 · unityperf", URL: "/?window=memory", Width: 1020, Height: 680, MinWidth: 700, MinHeight: 440, BackgroundColour: colour, Windows: application.WindowsWindow{Theme: theme}})
}

// Local files are chosen explicitly with the native Windows picker.
func (p *PerfService) CopyLocalLogFiles() (LogCopyResult, error) {
	app := application.Get()
	if app == nil {
		return LogCopyResult{}, errors.New("请在桌面应用中选择文件")
	}
	paths, err := app.Dialog.OpenFile().SetTitle("选择电脑上的日志文件").CanChooseFiles(true).PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return LogCopyResult{}, err
	}
	if err = copyFilesToClipboard(paths); err != nil {
		return LogCopyResult{}, err
	}
	return LogCopyResult{FirstPath: paths[0], Count: len(paths)}, nil
}

func (p *PerfService) OpenRenderDocStudio(tool, path string, eventID uint32, topRatio float64) (RenderDocStudioStatus, error) {
	var empty RenderDocStudioStatus
	if runtime.GOOS != "windows" || application.Get() == nil {
		return empty, errors.New("高级分析需要 Windows 桌面版")
	}
	host, ok := application.Get().Window.GetByName("unityperf-main")
	if !ok {
		return empty, errors.New("未找到 UnityPerf 主窗口")
	}
	return p.studio.open(tool, path, eventID, topRatio, uintptr(host.NativeWindow()))
}
