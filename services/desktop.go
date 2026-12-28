//go:build !js

package services

import (
	"context"
	"errors"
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
	app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "memory-snapshots", Title: "内存快照 · unityperf", URL: "/?window=memory", Width: 1020, Height: 680, MinWidth: 700, MinHeight: 440, BackgroundColour: application.NewRGB(255, 255, 255), Windows: application.WindowsWindow{Theme: application.Light}})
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
