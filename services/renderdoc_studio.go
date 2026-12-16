package services

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"unityperf/internal/procutil"
)

//go:embed renderdoc_studio.py
var studioScript []byte

// Only the main UnityPerf window can host a workspace. Neither an HWND nor
// Python code is ever accepted from the webview.
type renderDocStudio struct {
	mu  sync.Mutex
	job *studioJob
}

type studioJob struct {
	dir   string
	state RenderDocStudioStatus
	done  chan struct{}
}

type RenderDocStudioStatus struct {
	Session  string `json:"session"`
	Phase    string `json:"phase"`
	EventID  uint32 `json:"eventId"`
	Path     string `json:"path"`
	Panel    string `json:"panel"`
	Message  string `json:"message"`
	Modified bool   `json:"modified"`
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

func (s *renderDocStudio) open(tool, path string, eventID uint32, ratio float64, host uintptr) (RenderDocStudioStatus, error) {
	var empty RenderDocStudioStatus
	if host == 0 || !(ratio > 0 && ratio < 0.5) {
		return empty, errors.New("无法定位高级分析区域")
	}
	if tool == embeddedTool || tool == "" {
		return empty, errors.New("内置模式请使用 UnityPerf 高级分析")
	}
	exe, err := resolveRenderDoc(tool)
	if err != nil {
		return empty, err
	}
	file, err := validateRenderDocFile(path)
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := os.MkdirTemp("", "unityperf-rdc-studio-")
	if err != nil {
		return empty, err
	}
	script := filepath.Join(dir, "studio.py")
	request, err := json.Marshal(map[string]any{"host": host, "parentPID": os.Getpid(), "path": file, "eventId": eventID, "ratio": ratio})
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "request.json"), request, 0600)
	}
	if err == nil {
		err = os.WriteFile(script, studioScript, 0600)
	}
	cmd := procutil.Command(exe, "--python", script)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(localReplayEnv(), "UNITYPERF_STUDIO_JOB="+dir)
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return empty, fmt.Errorf("启动 RenderDoc 高级分析失败：%w", err)
	}
	if s.job != nil {
		s.job.signal("close")
	}
	j := &studioJob{dir: dir, done: make(chan struct{}), state: RenderDocStudioStatus{Session: filepath.Base(dir), Phase: "loading", Path: file, EventID: eventID}}
	s.job = j
	go func() {
		_ = cmd.Wait()
		s.mu.Lock()
		j.refresh()
		if j.state.Phase != "error" && j.state.Phase != "closed" && j.state.Phase != "detached" {
			j.state.Phase = "error"
			j.state.Message = "RenderDoc 已退出，请检查版本、文件与显卡驱动，或尝试外部打开"
		}
		close(j.done)
		s.mu.Unlock()
		_ = os.RemoveAll(dir)
	}()
	return j.state, nil
}

func (j *studioJob) signal(name string) error {
	select {
	case <-j.done:
		return nil
	default:
	}
	return os.WriteFile(filepath.Join(j.dir, name), nil, 0600)
}

func (j *studioJob) refresh() {
	var state RenderDocStudioStatus
	data, err := os.ReadFile(filepath.Join(j.dir, "status.json"))
	if err == nil && json.Unmarshal(data, &state) == nil && state.Phase != "" {
		state.Session = j.state.Session
		j.state = state
	}
}

// The child computes width and height from the actual native client area.
// A ratio keeps its top edge aligned with WebView2 across monitor DPI changes.
func (p *PerfService) RenderDocStudioUpdate(session string, ratio float64, panel string) (RenderDocStudioStatus, error) {
	s := &p.studio
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.job
	if j == nil || session != j.state.Session {
		return RenderDocStudioStatus{}, errors.New("高级分析已结束")
	}
	j.refresh()
	if j.state.Phase == "ready" || j.state.Phase == "loading" {
		if ratio != 0 {
			if !(ratio > 0 && ratio < 0.5) {
				return j.state, errors.New("无效的窗口位置")
			}
			if err := os.WriteFile(filepath.Join(j.dir, "ratio"), []byte(fmt.Sprint(ratio)), 0600); err != nil {
				return j.state, err
			}
		}
		if panel != "" {
			switch panel {
			case "texture", "mesh", "pipeline", "api", "events", "timeline", "resources", "stats", "counters", "messages", "comments", "python", "diagnostics", "detach":
			default:
				return j.state, errors.New("未知的 RenderDoc 面板")
			}
			if err := j.signal("show-" + panel); err != nil {
				return j.state, err
			}
		}
	}
	return j.state, nil
}

func (s *renderDocStudio) close(session string) {
	s.mu.Lock()
	j := s.job
	if j == nil || (session != "" && session != j.state.Session) {
		s.mu.Unlock()
		return
	}
	s.job = nil
	_ = j.signal("close")
	s.mu.Unlock()
	// Allow Qt to close or detach an edited capture without killing it.
	if session == "" {
		select {
		case <-j.done:
		case <-time.After(900 * time.Millisecond):
		}
	}
}

func (p *PerfService) CloseRenderDocStudio(session string) {
	if session != "" {
		p.studio.close(session)
	}
}
