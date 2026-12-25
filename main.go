package main

import (
	"embed"
	"log"
	"runtime"
	"runtime/debug"

	"github.com/wailsapp/wails/v3/pkg/application"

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

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "unityperf-main",
		Title:            "unityperf",
		Width:            1440,
		Height:           900,
		MinWidth:         1080,
		MinHeight:        680,
		Frameless:        true,
		BackgroundColour: application.NewRGB(255, 255, 255),
		URL:              "/",
		Windows: application.WindowsWindow{
			Theme:                  application.Light,
			NonClientRegionSupport: true,
		},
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
}
