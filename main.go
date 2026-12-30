package main

import (
	"embed"
	"log"
	"runtime"
	"runtime/debug"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"unityperf/internal/capturectl"
	"unityperf/services"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// 注册事件类型，绑定生成器会为前端生成强类型 API。
	application.RegisterEvent[services.TickEvent](services.TickEventName)
	application.RegisterEvent[services.ImportProgressEvent](services.ImportProgressEventName)
	application.RegisterEvent[services.ExportProgressEvent](services.ExportProgressEventName)
	application.RegisterEvent[services.FilesDroppedEvent](services.FilesDroppedEventName)
	application.RegisterEvent[services.UpdateProgressEvent](services.UpdateProgressEventName)
}

func main() {
	// The raw stream is up to 1 GiB without pointers: collecting more often is
	// cheap and keeps the process from growing to twice that.
	debug.SetGCPercent(50)
	session := services.NewPerfService()
	app := application.New(application.Options{
		Name:        "unityperf",
		Description: "独立于 Unity Editor 的真机性能分析工具（Unity 2022）",
		Services: []application.Service{
			application.NewService(session),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	colour, theme := services.WindowStyle()
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "unityperf-main",
		Title:            "unityperf",
		Width:            1440,
		Height:           900,
		MinWidth:         1080,
		MinHeight:        680,
		Frameless:        true,
		EnableFileDrop:   true,
		BackgroundColour: colour,
		URL:              "/",
		Windows: application.WindowsWindow{
			Theme:                  theme,
			NonClientRegionSupport: true,
		},
	})
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		// 拖放结束时焦点还在资源管理器，取回焦点才能用键盘操作确认框。
		window.Focus()
		app.Event.Emit(services.FilesDroppedEventName, services.FilesDroppedEvent{Paths: event.Context().DroppedFiles()})
	})

	if runtime.GOOS == "windows" {
		listener, err := capturectl.ListenDesktop(session, `D:\unityperf`, func(args capturectl.Args) {
			app.Event.Emit("perf:control", args)
		})
		if err != nil {
			log.Printf("capture control unavailable: %v", err)
		} else {
			defer listener.Close()
		}
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
	if err := services.FinishRestart(session); err != nil {
		log.Printf("restart: %v", err)
	}
}
