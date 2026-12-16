package services

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"unityperf/internal/procutil"
	"unityperf/internal/rdpack"
)

//go:embed renderdoc_android.py
var renderDocScript []byte

type RenderDocCapture struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Frame     uint64 `json:"frame"`
	Size      int64  `json:"size"`
	API       string `json:"api"`
	PackageID string `json:"packageId,omitempty"`
	SavedAt   int64  `json:"savedAt,omitempty"`
}

type RenderDocState struct {
	Active    bool               `json:"active"`
	Phase     string             `json:"phase"`
	Message   string             `json:"message"`
	Serial    string             `json:"serial"`
	PackageID string             `json:"packageId"`
	API       string             `json:"api"`
	Version   string             `json:"version"`
	Captures  []RenderDocCapture `json:"captures"`
}

// The helper owns one target-control connection. Navigating away from the
// panel must not kill it or discard the last successful capture.
type renderDocSession struct {
	mu          sync.Mutex
	state       RenderDocState
	dir, output string
	done        chan struct{}
	launching   bool
	changed     time.Time
}

func (p *PerfService) RenderDocStatus() RenderDocState {
	r := &p.renderDoc
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Phase == "" {
		return RenderDocState{Phase: "idle"}
	}
	return r.state
}

func (r *renderDocSession) checkUnityConnect() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.launching {
		return errors.New("RenderDoc 正在重启游戏，请等待连接完成或先断开抓帧")
	}
	return nil
}

func renderDocRequirements(target GPUTarget, attach bool) error {
	if target.APILevel < 23 {
		return errors.New("RenderDoc 需要 Android 6.0 或更高版本")
	}
	if attach {
		if !target.Running {
			return errors.New("应用未运行，请先通过 RenderDoc 启动游戏")
		}
		return nil
	}
	if !target.Debuggable {
		return errors.New("重启抓帧需要可调试的 Android 开发包")
	}
	if !gpuActivity.MatchString(target.Activity) || strings.Contains(target.Activity, "$") {
		return errors.New("未找到可用于抓帧的启动 Activity")
	}
	return nil
}

// StartRenderDoc never falls back from attach to a restart. Recheck the
// explicitly confirmed device and package instead of following focus changes.
func (p *PerfService) StartRenderDoc(path, serial, packageID string, attach bool) error {
	p.connectionMu.Lock()
	defer p.connectionMu.Unlock()
	if p.RenderDocStatus().Active {
		return errors.New("已有 RenderDoc 会话，请先断开")
	}
	if !attach {
		p.mu.Lock()
		busy := p.wantLive || p.reconnecting || p.incoming != nil || p.connectedLocked()
		p.mu.Unlock()
		if busy {
			return errors.New("重启游戏前请先断开 Unity 连接或停止监听")
		}
	}
	if packageID == "" {
		return errors.New("请先确认要抓帧的应用包名")
	}
	exe, err := resolveRenderDoc(path)
	if err != nil {
		return err
	}
	if !gpuRegularFile(filepath.Join(filepath.Dir(exe), "plugins", "android", "org.renderdoc.renderdoccmd.arm64.apk")) {
		return errors.New("请选择包含 Android 抓帧组件的 RenderDoc 通用版，Quest 专版不适用")
	}
	target, err := p.InspectGPUTarget(serial, packageID)
	if err != nil {
		return err
	}
	if err = renderDocRequirements(target, attach); err != nil {
		return err
	}
	root, err := renderDocRoot()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	output, err := os.MkdirTemp(root, packageID+"-"+time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return err
	}
	if err = p.renderDoc.start(exe, target, attach, output); err != nil {
		_ = os.Remove(output)
		return err
	}
	return nil
}

func (r *renderDocSession) start(exe string, target GPUTarget, attach bool, output string) error {
	dir, err := os.MkdirTemp("", "unityperf-renderdoc-")
	if err != nil {
		return err
	}
	request, err := json.Marshal(map[string]any{"serial": target.Serial, "packageId": target.PackageID,
		"activity": target.Activity, "attach": attach, "output": output})
	script := filepath.Join(dir, "capture.py")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "request.json"), request, 0600)
	}
	native := filepath.Base(exe) == rdpack.Worker
	if !native && err == nil {
		err = os.WriteFile(script, renderDocScript, 0600)
	}
	cmd := procutil.Command(exe, "--python", script)
	if native {
		cmd = procutil.Command(exe, "capture", dir)
	}
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "UNITYPERF_RDC_JOB="+dir)
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("无法启动 RenderDoc：%w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dir, r.output, r.done = dir, output, make(chan struct{})
	r.state = RenderDocState{Active: true, Phase: "connecting", Serial: target.Serial, PackageID: target.PackageID}
	r.launching = !attach
	r.changed = time.Now()
	go r.monitor(cmd)
	return nil
}

func (r *renderDocSession) readLocked() {
	var next RenderDocState
	data, err := os.ReadFile(filepath.Join(r.dir, "state.json"))
	if err != nil || json.Unmarshal(data, &next) != nil || next.Phase == "" {
		return
	}
	for i, c := range next.Captures {
		if filepath.Base(c.Name) != c.Name || filepath.Ext(c.Name) != ".rdc" || !filepath.IsLocal(c.Name) {
			return
		}
		next.Captures[i].Path = filepath.Join(r.output, c.Name)
	}
	next.PackageID, next.Serial, next.Active = r.state.PackageID, r.state.Serial, true
	if r.state.Phase == "stopping" && next.Phase != "error" && next.Phase != "stopped" {
		next.Phase = "stopping"
	}
	if next.Phase == "ready" && gpuRegularFile(filepath.Join(r.dir, "trigger")) {
		next.Phase = "capturing"
	}
	if next.Phase != r.state.Phase {
		r.changed = time.Now()
	}
	if next.Phase == "ready" {
		r.launching = false
	}
	r.state = next
}

func (r *renderDocSession) monitor(cmd *exec.Cmd) {
	result := make(chan error, 1)
	go func() { result <- cmd.Wait() }()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	timedOut := false
	for {
		select {
		case err := <-result:
			r.mu.Lock()
			r.readLocked()
			if r.state.Phase == "stopping" {
				r.state.Phase = "stopped"
			} else if r.state.Phase != "stopped" && r.state.Phase != "error" {
				r.state.Phase = "error"
				r.state.Message = "RenderDoc 意外退出，请检查版本和 Android 组件"
				if timedOut {
					r.state.Message = "RenderDoc 响应超时，请检查游戏与 ADB 连接"
				} else if err != nil {
					r.state.Message += "：" + err.Error()
				}
			}
			r.state.Active, r.launching = false, false
			_ = os.RemoveAll(r.dir)
			_ = os.Remove(filepath.Join(r.output, "copy.rdc.part"))
			_ = os.Remove(r.output) // Only empty sessions are removed.
			close(r.done)
			r.mu.Unlock()
			return
		case <-tick.C:
			r.mu.Lock()
			r.readLocked()
			timeout := 150 * time.Second
			if r.state.Phase == "stopping" {
				timeout = 20 * time.Second
			}
			if r.state.Phase != "ready" && time.Since(r.changed) > timeout && !timedOut {
				timedOut = true
				_ = cmd.Process.Kill()
			}
			r.mu.Unlock()
		}
	}
}

func (p *PerfService) TriggerRenderDoc() error {
	r := &p.renderDoc
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.state.Active || r.state.Phase != "ready" {
		return errors.New("请等待游戏绘制并完成上一次抓帧")
	}
	if err := os.WriteFile(filepath.Join(r.dir, "trigger"), nil, 0600); err != nil {
		return err
	}
	r.state.Phase, r.changed = "capturing", time.Now()
	return nil
}

func (p *PerfService) StopRenderDoc() error {
	r := &p.renderDoc
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.state.Active || r.state.Phase == "stopping" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(r.dir, "stop"), nil, 0600); err != nil {
		return err
	}
	r.state.Phase, r.changed = "stopping", time.Now()
	return nil
}

func (p *PerfService) shutdownRenderDoc() {
	p.connectionMu.Lock()
	defer p.connectionMu.Unlock()
	if p.StopRenderDoc() != nil {
		return
	}
	r := &p.renderDoc
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if done != nil {
		<-done
	}
}
