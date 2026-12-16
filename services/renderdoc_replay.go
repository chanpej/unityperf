package services

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"unityperf/internal/procutil"
	"unityperf/internal/rdpack"
)

//go:embed renderdoc_replay.py
var renderDocReplayScript []byte

type RenderDocAction struct {
	EventID   uint32 `json:"eventId"`
	Depth     int    `json:"depth"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Vertices  uint64 `json:"vertices"`
	Instances uint64 `json:"instances"`
}

type RenderDocTexture struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Format string `json:"format"`
}

type RenderDocIndex struct {
	Session      string             `json:"session"`
	API          string             `json:"api"`
	Version      string             `json:"version"`
	Frame        uint64             `json:"frame"`
	DefaultEvent uint32             `json:"defaultEvent"`
	Actions      []RenderDocAction  `json:"actions"`
	Textures     []RenderDocTexture `json:"textures"`
}

type RenderDocProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type RenderDocGroup struct {
	Name string              `json:"name"`
	Rows []RenderDocProperty `json:"rows"`
}

type RenderDocEvent struct {
	APIEvents    []RenderDocProperty `json:"apiEvents,omitempty"`
	Shaders      []RenderDocProperty `json:"shaders,omitempty"`
	Mesh         []RenderDocVertex   `json:"mesh,omitempty"`
	MeshTopology string              `json:"meshTopology,omitempty"`
	EventID      uint32              `json:"eventId"`
	TextureID    string              `json:"textureId"`
	Image        string              `json:"image"`
	Outputs      []string            `json:"outputs"`
	Groups       []RenderDocGroup    `json:"groups"`
	Message      string              `json:"message"`
}

type RenderDocVertex struct {
	Index uint32  `json:"index"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Z     float64 `json:"z"`
	W     float64 `json:"w"`
}

// Each isolated replay worker has one stateful controller. All reads,
// including counter fetches and shader traces, share the same request queue.
type renderDocReplay struct {
	mu      sync.Mutex
	current *replayWorker
}

type replayWorker struct {
	dir     string
	cmd     *exec.Cmd
	done    chan struct{}
	stop    chan struct{}
	queryMu sync.Mutex
	seq     uint64
}

func (w *replayWorker) wait(name string, target any, timeout time.Duration) error {
	tick := time.NewTicker(35 * time.Millisecond)
	defer tick.Stop()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		data, err := os.ReadFile(filepath.Join(w.dir, name))
		if err == nil {
			if err = json.Unmarshal(data, target); err != nil {
				return fmt.Errorf("读取 RenderDoc 回放结果失败：%w", err)
			}
			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}
		select {
		case <-w.stop:
			return errors.New("回放已关闭")
		case <-w.done:
			// A worker may publish a load error and exit between two polls.
			if gpuRegularFile(filepath.Join(w.dir, name)) {
				continue
			}
			return errors.New("RenderDoc 回放已退出，请重新打开文件，或检查显卡驱动和版本")
		case <-timer.C:
			return errors.New("RenderDoc 回放超时，请重新打开文件")
		case <-tick.C:
		}
	}
}

func (r *renderDocReplay) close(session string) {
	r.mu.Lock()
	w := r.current
	if w == nil || (session != "" && session != filepath.Base(w.dir)) {
		r.mu.Unlock()
		return
	}
	r.current = nil
	r.mu.Unlock()
	w.shutdown()
}

func (w *replayWorker) shutdown() {
	close(w.stop)
	_ = os.WriteFile(filepath.Join(w.dir, "stop"), nil, 0600)
	select {
	case <-w.done:
	case <-time.After(4 * time.Second):
		_ = w.cmd.Process.Kill()
		<-w.done
	}
	_ = os.RemoveAll(w.dir)
}

func (p *PerfService) CloseRenderDocReplay(session string) {
	if session != "" {
		p.replay.close(session)
	}
}

func localReplayEnv() []string {
	// Even offline, qrenderdoc 1.34 probes Android devices. Keep its child
	// adb away from live Unity and RenderDoc connections.
	return append(os.Environ(), "ADB_SERVER_SOCKET=", "ANDROID_ADB_SERVER_PORT=offline")
}

func (r *renderDocReplay) start(exe, path string) (*replayWorker, error) {
	dir, err := os.MkdirTemp("", "unityperf-rdc-replay-")
	if err != nil {
		return nil, err
	}
	script := filepath.Join(dir, "replay.py")
	request, _ := json.Marshal(map[string]string{"path": path})
	cmd := procutil.Command(exe, "--python", script)
	native := filepath.Base(exe) == rdpack.Worker
	if native {
		cmd = procutil.Command(exe, "replay", dir)
	}
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(localReplayEnv(), "UNITYPERF_REPLAY_JOB="+dir)
	err = os.WriteFile(filepath.Join(dir, "request.json"), request, 0600)
	if !native && err == nil {
		err = os.WriteFile(script, renderDocReplayScript, 0600)
	}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("无法启动 RenderDoc 回放：%w", err)
	}
	w := &replayWorker{dir: dir, cmd: cmd, done: make(chan struct{}), stop: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(w.done) }()
	r.mu.Lock()
	old := r.current
	r.current = w
	r.mu.Unlock()
	if old != nil {
		old.shutdown()
	}
	return w, nil
}

func (p *PerfService) OpenRenderDocReplay(tool, path string) (RenderDocIndex, error) {
	exe, err := resolveRenderDoc(tool)
	if err != nil {
		return RenderDocIndex{}, err
	}
	full, err := validateRenderDocFile(path)
	if err != nil {
		return RenderDocIndex{}, err
	}
	w, err := p.replay.start(exe, full)
	if err != nil {
		return RenderDocIndex{}, err
	}
	var result struct {
		RenderDocIndex
		Error string `json:"error"`
	}
	if err = w.wait("index.json", &result, 90*time.Second); err == nil && result.Error != "" {
		err = errors.New(result.Error)
	}
	if err != nil {
		p.replay.close(filepath.Base(w.dir))
		return RenderDocIndex{}, err
	}
	result.Session = filepath.Base(w.dir)
	return result.RenderDocIndex, nil
}

func (p *PerfService) ReadRenderDocEvent(session string, eventID uint32, textureID string) (RenderDocEvent, error) {
	reply, err := p.replayQuery(session, eventID, map[string]any{"textureId": textureID}, 45*time.Second)
	return reply.RenderDocEvent, err
}

// AnalyzeRenderDocEvent keeps 64-bit resource identifiers as strings and
// large result sets out of the normal preview response.
func (p *PerfService) AnalyzeRenderDocEvent(session string, eventID uint32, tool, params string) (string, error) {
	switch tool {
	case "shader", "pixel", "counters":
	default:
		return "", errors.New("未知 GPU 分析工具")
	}
	var args map[string]any
	if len(params) > 65536 || json.Unmarshal([]byte(params), &args) != nil || args == nil {
		return "", errors.New("GPU 分析参数无效")
	}
	args["tool"] = tool
	reply, err := p.replayQuery(session, eventID, args, 120*time.Second)
	if err != nil {
		return "", err
	}
	if len(reply.Data) == 0 || string(reply.Data) == "null" {
		return "", errors.New("此回放组件不支持所选分析工具")
	}
	return string(reply.Data), nil
}

type replayReply struct {
	RenderDocEvent
	HasImage bool            `json:"hasImage"`
	Seq      uint64          `json:"seq"`
	Error    string          `json:"error"`
	Data     json.RawMessage `json:"data"`
}

func (p *PerfService) replayQuery(session string, eventID uint32, args map[string]any, timeout time.Duration) (replayReply, error) {
	p.replay.mu.Lock()
	w := p.replay.current
	p.replay.mu.Unlock()
	if w == nil || filepath.Base(w.dir) != session {
		return replayReply{}, errors.New("回放已结束，请重新打开文件")
	}
	w.queryMu.Lock()
	defer w.queryMu.Unlock()
	select {
	case <-w.stop:
		return replayReply{}, errors.New("回放已关闭")
	default:
	}
	w.seq++
	args["seq"], args["eventId"] = w.seq, eventID
	payload, err := json.Marshal(args)
	pending := filepath.Join(w.dir, "pending-query.json")
	if err == nil {
		err = os.WriteFile(pending, payload, 0600)
	}
	if err == nil {
		err = os.Rename(pending, filepath.Join(w.dir, "query.json"))
	}
	var reply replayReply
	if err == nil {
		err = w.wait("reply.json", &reply, timeout)
	}
	if err == nil {
		err = os.Remove(filepath.Join(w.dir, "reply.json"))
	}
	if err == nil && reply.Seq != w.seq {
		err = errors.New("RenderDoc 回放响应已过期，请重新打开文件")
	}
	if err != nil {
		p.replay.close(session)
		return replayReply{}, err
	}
	if reply.Error != "" {
		return replayReply{}, errors.New(reply.Error)
	}
	if reply.HasImage {
		data, err := os.ReadFile(filepath.Join(w.dir, "texture.png"))
		if err != nil {
			return replayReply{}, err
		}
		reply.Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	}
	return reply, nil
}
