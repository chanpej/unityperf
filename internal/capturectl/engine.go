package capturectl

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"unityperf/internal/collector"
	"unityperf/services"
)

// Engine owns the state that must survive successive requests from one client.
// Its RDC controller is independent from the viewer on the desktop.
type Engine struct {
	service *services.PerfService
	notify  func(Args)
	mu      sync.Mutex
	rdc     *services.PerfService
	replay  services.RenderDocIndex
}

func NewEngine(p *services.PerfService, notify func(Args)) *Engine {
	return &Engine{service: p, notify: notify}
}
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rdc != nil {
		e.rdc.ServiceShutdown()
		e.rdc = nil
		e.replay = services.RenderDocIndex{}
	}
}

func (e *Engine) Execute(req Request) (result Result) {
	defer func() {
		if r := recover(); r != nil {
			result = Failure(req, "internal", fmt.Errorf("调用失败：%v", r))
		}
	}()
	c, ok := Find(req.Command)
	if !ok {
		return Failure(req, "unknown_command", fmt.Errorf("未知命令 %q，使用 schema 查看可用命令", req.Command))
	}
	args, err := Normalize(c, req.Args)
	if err != nil {
		return Failure(req, "invalid_arguments", err)
	}
	// Reading status or waiting must not block pause/disconnect, even while a
	// slow snapshot or frame is being transferred.
	switch c.Name {
	case "status", "schema", "memory-progress", "gpu-status", "wait", "energy-status", "gpu-counters-status", "disconnect":
	default:
		e.mu.Lock()
		defer e.mu.Unlock()
	}
	value, err := e.dispatch(c.Name, args)
	if err != nil {
		code := "operation_failed"
		if errors.Is(err, errReplace) {
			code = "confirmation_required"
		}
		if errors.Is(err, errTimeout) {
			code = "timeout"
		}
		if errors.Is(err, os.ErrExist) {
			code = "exists"
		}
		return Failure(req, code, err)
	}
	if e.notify != nil && (c.Effect == "session" || c.Effect == "device") {
		switch c.Name {
		case "example", "open", "live", "connect", "connect-ios", "connect-ip", "listen", "clear":
			e.notify(Args{"reset": true})
		case "pss", "snapshot":
			e.notify(Args{"memory": true})
		case "gpu-attach", "gpu-restart", "gpu-stop", "gpu-capture":
			e.notify(Args{"gpu": true})
		case "rdc-open", "rdc-close":
		default:
			e.notify(Args{})
		}
	}
	return Success(req, value)
}

var errReplace = errors.New("当前会话有数据，先导出或显式传入 confirm=true 允许替换")
var errTimeout = errors.New("等待超时")

func hasData(p *services.PerfService) bool {
	return p.Status().SourceFile != "" || p.AvailableExportData() != (services.ExportSelection{}) || p.EnergyWindow(0, 0).Enabled
}
func (e *Engine) dispatch(name string, a Args) (any, error) {
	p := e.service
	serial, pkg, path := a.str("serial"), a.str("package"), a.str("path")
	offset, limit := a.num("offset", 0), a.num("limit", 60)
	if name != "render-detail" && name != "adb-logs" && (limit == 0 || limit > 2000) {
		return nil, errors.New("limit 有效范围为 1–2000")
	}
	switch name {
	case "schema":
		return map[string]any{"version": 1, "commands": Catalog, "indexBase": 0}, nil
	case "status":
		return p.Status(), nil
	case "devices":
		return p.ConnectedPhones(), nil
	case "players":
		return p.DiscoverPlayers()
	case "addresses":
		return p.AutoconnectAddresses(), nil
	case "iphones":
		return p.IPhones(), nil
	case "connect", "connect-ios", "connect-ip", "listen":
		st := p.Status()
		if st.Connected || (st.Reconnecting && st.Transport != "autoconnect") {
			return nil, errors.New("已有 Player 会话，请先断开")
		}
		if !a.flag("confirm") && hasData(p) {
			return nil, errReplace
		}
		if name == "connect" {
			return p.ConnectUSB(serial, pkg)
		}
		if name == "connect-ios" {
			return p.ConnectIPhone(serial)
		}
		host, port := a.str("host"), a.num("port", 0)
		if port > 65535 {
			return nil, errors.New("端口超出范围")
		}
		if name == "connect-ip" {
			if net.ParseIP(host) == nil {
				return nil, errors.New("需要 Player IP 地址")
			}
			return p.Connect(host, port)
		}
		if st.Reconnecting {
			return nil, errors.New("已在监听，请先断开")
		}
		if err := p.SetConnectPhoneIP(host); err != nil {
			return nil, err
		}
		if port == 0 {
			port = 37100
		}
		return Args{"port": port, "host": host}, p.StartAutoconnect(port)
	case "disconnect":
		p.Disconnect()
	case "adb-disconnect":
		return nil, p.DisconnectWirelessADB(serial)
	case "pause", "resume":
		if p.Status().SourceFile != "" {
			return nil, errors.New("回放期间不能切换录制，请先执行 live")
		}
		p.SetRecording(name == "resume")
	case "clear":
		p.Clear()
	case "live":
		p.ReturnToLive()
	case "deep-profile", "call-stacks":
		on := a.flag("enabled")
		st := p.Status()
		if on && st.Connected && ((name == "deep-profile" && !st.DeepProfilerSupported) || (name == "call-stacks" && !st.ManagedCallstacksSupported)) {
			return nil, errors.New("当前 Player 不支持此采集选项")
		}
		if name == "deep-profile" {
			if err := p.SetDeepProfiling(on); err != nil {
				return nil, err
			}
		} else if err := p.SetCallStacks(on); err != nil {
			return nil, err
		}
	case "wait":
		frames, seconds := a.num("frames", 0), a.num("seconds", 30)
		if frames < 1 || frames > collector.DefaultCapacity || seconds < 1 || seconds > 300 {
			return nil, errors.New("frames 需为 1–108000，seconds 需为 1–300")
		}
		end := time.Now().Add(time.Duration(seconds) * time.Second)
		for p.FrameCount() < frames {
			if !time.Now().Before(end) {
				return nil, fmt.Errorf("%w，当前 %d 帧，目标 %d 帧", errTimeout, p.FrameCount(), frames)
			}
			time.Sleep(80 * time.Millisecond)
		}
	case "example":
		if _, err := p.OpenExample(); err != nil {
			return nil, err
		}
	case "open":
		if err := checkFile(path, ".upac", ".uppc", ".data"); err != nil {
			return nil, err
		}
		if !a.flag("confirm") && hasData(p) {
			return nil, errReplace
		}
		if _, err := p.ImportCapture(path); err != nil {
			return nil, err
		}
	case "export-options":
		return p.AvailableExportData(), nil
	case "export":
		return saveUPAC(p, path, a.str("include"), a.flag("split"))
	case "stats":
		return p.Stats(), nil
	case "frames":
		return p.Frames(offset, limit), nil
	case "latest":
		return p.Latest(a.num("limit", 1)), nil
	case "slowest":
		frames := p.Frames(0, p.FrameCount())
		type slow struct {
			Index int     `json:"index"`
			Frame uint64  `json:"frameIndex"`
			CPU   float32 `json:"cpuTimeMs"`
			GPU   float32 `json:"gpuTimeMs"`
			FPS   float32 `json:"fps"`
			GC    float32 `json:"gcAllocKB"`
		}
		rows := make([]slow, len(frames))
		for i, f := range frames {
			rows[i] = slow{i, f.FrameIndex, f.CPUTimeMs, f.GPUTimeMs, f.FPS, f.GCAllocKB}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].CPU > rows[j].CPU })
		return rows[:min(len(rows), a.num("limit", 10))], nil
	case "frame", "hierarchy", "timeline":
		i := a.num("index", p.FrameCount()-1)
		if i < 0 || i >= p.FrameCount() {
			return nil, errors.New("帧下标超出保留范围")
		}
		f := p.FrameAt(i)
		if name == "frame" {
			return f, nil
		}
		if name == "hierarchy" {
			return p.FrameHierarchy(i)
		}
		if a.flag("context") {
			return p.FrameTimelineContext(i, f.FrameIndex)
		}
		return p.FrameTimeline(i, f.FrameIndex)
	case "heavy", "hotspots":
		end := a.num("end", p.FrameCount()-1)
		start := a.num("start", max(0, end-59))
		if end < start || end-start >= 2000 {
			return nil, errors.New("请指定 1–2000 帧的有效范围")
		}
		profile, err := p.FrameHeavyProfile(start, end)
		if err != nil {
			return nil, err
		}
		if name == "hotspots" {
			for i := range profile.Threads {
				thread := &profile.Threads[i]
				thread.Roots = nil
				sort.SliceStable(thread.Functions, func(i, j int) bool { return thread.Functions[i].SelfMs > thread.Functions[j].SelfMs })
				thread.Functions = thread.Functions[:min(len(thread.Functions), a.num("limit", 10))]
			}
		}
		return profile, nil
	case "screen-start":
		if a.str("address") != "" {
			return nil, p.StartWirelessScreenCapture(a.str("address"))
		}
		return nil, p.SetScreenCapture(true)
	case "screen-stop":
		return nil, p.SetScreenCapture(false)
	case "screens":
		strip := p.ScreenFilmstrip(offset, limit, a.num("index", -1))
		if !a.flag("images") {
			if strip.Selected != nil {
				strip.Selected.Image = ""
			}
			for i := range strip.Thumbnails {
				strip.Thumbnails[i].Image = ""
			}
		}
		return strip, nil
	case "memory-list":
		lib, err := p.MemorySnapshotLibrary()
		if !a.flag("images") {
			for i := range lib.Records {
				lib.Records[i].Thumbnail = nil
			}
		}
		return lib, err
	case "memory-detail":
		return p.MemorySnapshotDetails(a.str("id"))
	case "memory-progress":
		return p.GetMemoryCaptureProgress(), nil
	case "memory-open":
		if err := checkFile(path, ".snap"); err != nil {
			return nil, err
		}
		return p.OpenMemorySnapshot(path)
	case "pss":
		return p.CaptureAndroidMemory()
	case "snapshot":
		if a.str("source") == "android" {
			return p.CaptureUnityMemory()
		}
		return p.CaptureMiniGameMemory()
	case "energy-devices":
		return p.AndroidEnergyDevices()
	case "iphone-processes":
		return p.IPhoneProcesses()
	case "ios-reports":
		return p.IOSReports()
	case "ios-preview":
		return p.PreviewIOSReport(a.str("device"), a.str("name"))
	case "ios-copy":
		return p.CopyIOSReport(a.str("device"), a.str("name"))
	case "ios-logs":
		seconds := a.num("seconds", 3)
		if seconds < 1 || seconds > 20 {
			return nil, errors.New("seconds 需为 1–20")
		}
		// Keep a CLI read independent of a running desktop log stream.
		reader := services.NewPerfService()
		defer reader.ServiceShutdown()
		token := reader.StartIOSLogs()
		deadline := time.Now().Add(15 * time.Second)
		for {
			logs := reader.IOSLogsAfter(token, 0)
			if logs.Error != "" {
				return nil, errors.New(logs.Error)
			}
			if logs.State == "live" {
				break
			}
			if time.Now().After(deadline) {
				return nil, errTimeout
			}
			time.Sleep(150 * time.Millisecond)
		}
		time.Sleep(time.Duration(seconds) * time.Second)
		logs := reader.IOSLogsAfter(token, 0)
		if logs.Error != "" {
			return nil, errors.New(logs.Error)
		}
		return logs, nil
	case "energy-start", "energy-stop":
		target := a.str("target")
		if a.str("platform") == "android" {
			target = "android:" + target
		} else if strings.HasPrefix(strings.TrimSpace(target), "android:") {
			return nil, errors.New("请选择 android 平台")
		}
		if err := p.SetEnergyCapture(name == "energy-start", target); err != nil {
			return nil, err
		}
		fallthrough
	case "energy-status":
		v := p.EnergyWindow(0, 0)
		v.Bins = nil
		return v, nil
	case "energy":
		return p.EnergyHistoryWindow(offset, limit, int64(a.num("position", -1))), nil
	case "gpu-counters-start", "gpu-counters-stop":
		if err := p.SetGPUCounterCapture(name == "gpu-counters-start", a.str("serial"), a.str("preset")); err != nil {
			return nil, err
		}
		fallthrough
	case "gpu-counters-status":
		return p.GPUCounterWindow(0, 0, -1, nil), nil
	case "gpu-counters":
		var metrics []string
		for v := range strings.SplitSeq(a.str("metrics"), ",") {
			if v = strings.TrimSpace(v); v != "" {
				metrics = append(metrics, v)
			}
		}
		view := p.GPUCounterWindow(offset, limit, int64(a.num("position", -1)), metrics)
		if len(metrics) == 0 {
			view = p.GPUCounterWindow(offset, limit, int64(a.num("position", -1)), view.Metrics)
		}
		return view, nil
	case "player-logs":
		rows := p.PlayerLogs(int64(a.num("after", 0)))
		if n := a.num("limit", 0); n > 0 && n < len(rows) {
			rows = rows[:n]
		}
		return rows, nil
	case "adb-logs":
		buffer := a.str("buffer")
		if buffer == "" {
			buffer = "default"
		}
		return p.ReadADBLogs(serial, buffer, a.num("limit", 200))
	case "log-files":
		return p.BrowseAndroidLogs(serial, a.str("source"), a.str("location"))
	case "log-preview":
		return p.PreviewAndroidLog(serial, a.str("remote"))
	case "log-copy":
		return p.CopyAndroidLogFiles(serial, []string{a.str("remote")})
	case "render-events":
		return p.CaptureRenderEvents()
	case "render-detail":
		if a.num("limit", -1) == 0 {
			return nil, errors.New("渲染事件序号从 1 开始")
		}
		return renderDetail(p, a.num("limit", -1), a.flag("images"))
	case "gpu-target":
		return p.InspectGPUTarget(serial, pkg)
	case "gpu-attach", "gpu-restart":
		if err := p.StartRenderDoc("builtin", serial, pkg, name == "gpu-attach"); err != nil {
			return nil, err
		}
		return p.RenderDocStatus(), nil
	case "gpu-status":
		return p.RenderDocStatus(), nil
	case "gpu-capture":
		if err := p.TriggerRenderDoc(); err != nil {
			return nil, err
		}
		return p.RenderDocStatus(), nil
	case "gpu-stop":
		if err := p.StopRenderDoc(); err != nil {
			return nil, err
		}
		return p.RenderDocStatus(), nil
	case "rdc-history":
		return p.RenderDocHistory()
	case "rdc-copy":
		return nil, p.CopyRenderDocFiles([]string{path})
	case "rdc-open":
		if e.rdc == nil {
			e.rdc = services.NewPerfService()
		}
		index, err := e.rdc.OpenRenderDocReplay("builtin", path)
		if err != nil {
			return nil, err
		}
		e.replay = index
		return index, nil
	case "rdc-close":
		if e.rdc != nil {
			e.rdc.ServiceShutdown()
			e.rdc = nil
			e.replay = services.RenderDocIndex{}
		}
		return nil, nil
	case "rdc-event", "rdc-pixel", "rdc-shader", "rdc-counters":
		return e.queryGPU(name, a)
	case "view":
		if e.notify == nil {
			return nil, errors.New("view 需要 --pid 连接新版桌面程序")
		}
		if (a["index"] != nil || a.flag("follow")) && a.str("page") != "tracks" && a.str("page") != "overview" {
			return nil, errors.New("只有 overview 和 tracks 可以选帧")
		}
		if a["index"] != nil && (a.num("index", 0) >= p.FrameCount() || a.flag("follow")) {
			return nil, errors.New("无效帧位置或与 follow 冲突")
		}
		if a.str("tab") != "" && a.str("page") != "tracks" {
			return nil, errors.New("只有 tracks 支持 tab")
		}
		e.notify(a)
		return a, nil
	default:
		return nil, fmt.Errorf("命令未实现 %q", name)
	}
	return p.Status(), nil
}

func (e *Engine) queryGPU(name string, a Args) (any, error) {
	if e.rdc == nil || e.replay.Session == "" {
		return nil, errors.New("请先在同一会话执行 rdc-open")
	}
	event := uint32(a.num("event", int(e.replay.DefaultEvent)))
	if name == "rdc-event" {
		v, err := e.rdc.ReadRenderDocEvent(e.replay.Session, event, a.str("texture"))
		if !a.flag("images") {
			v.Image = ""
		}
		return v, err
	}
	delete(a, "event")
	if name == "rdc-pixel" {
		a["textureId"] = a.str("texture")
		delete(a, "texture")
		if a["observe"] == nil {
			a["observe"] = e.replay.API == "OpenGLES"
		}
	}
	if ids, ok := a["ids"]; ok {
		a["counterIds"] = ids
		delete(a, "ids")
	}
	data, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	result, err := e.rdc.AnalyzeRenderDocEvent(e.replay.Session, event, strings.TrimPrefix(name, "rdc-"), string(data))
	if err != nil {
		return nil, err
	}
	return json.RawMessage(result), nil
}

func renderDetail(p *services.PerfService, limit int, images bool) (value any, err error) {
	events, err := p.BeginRenderDebug()
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, errors.New("当前帧没有渲染事件")
	}
	defer func() { err = errors.Join(err, p.EndRenderDebug()) }()
	if limit < 0 {
		limit = len(events)
	}
	if limit == 0 || limit > len(events) {
		return nil, errors.New("渲染事件位置超出范围")
	}
	if limit != len(events) {
		if err = p.SetRenderLimit(limit); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(65 * time.Second)
	for time.Now().Before(deadline) {
		if !p.Status().Connected {
			return nil, errors.New("等待渲染详情时 Player 已断开")
		}
		detail, readErr := p.RenderDetail(limit)
		if readErr != nil {
			return nil, readErr
		}
		if detail != nil {
			if !images {
				detail.Output = ""
			}
			return detail, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return nil, errTimeout
}

func checkFile(path string, extensions ...string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	for _, ext := range extensions {
		if strings.EqualFold(filepath.Ext(path), ext) && info.Mode().IsRegular() {
			return nil
		}
	}
	return fmt.Errorf("请选择 %s 文件", strings.Join(extensions, " / "))
}

func saveUPAC(p *services.PerfService, path, include string, split bool) (any, error) {
	if !split && !strings.EqualFold(filepath.Ext(path), ".upac") {
		return nil, errors.New("导出文件需要 .upac 后缀")
	}
	var tracks services.ExportSelection
	if include == "" {
		include = "frames,screens,snapshots,pss,energy,gpu,logs"
	}
	for _, v := range strings.Split(include, ",") {
		switch strings.TrimSpace(v) {
		case "frames":
			tracks.Frames = true
		case "screens":
			tracks.Screens = true
		case "snapshots":
			tracks.Snapshots = true
		case "pss":
			tracks.PSS = true
		case "energy":
			tracks.Energy = true
		case "gpu":
			tracks.GPU = true
		case "logs":
			tracks.Logs = true
		default:
			return nil, fmt.Errorf("未知轨道 %q", v)
		}
	}
	if split {
		info := p.UPACExportInfo()
		return p.ExportUPAC(path, tracks, true, info.Stamp, info.Revision)
	}
	// Reserve the filename without overwriting an existing archive. UPAC writes
	// to a sibling temp file and renames it over our own empty reservation.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err == nil {
		_ = f.Close()
	}
	// If the location is unusable, the export moves to another folder.
	result, err := p.ExportCaptureReport(path, tracks)
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	if result.Paths[0] != path {
		_ = os.Remove(path)
	}
	info, err := os.Stat(result.Paths[0])
	if err != nil {
		return nil, err
	}
	reply := Args{"path": result.Paths[0], "bytes": info.Size()}
	if len(result.Warnings) > 0 {
		reply["warnings"] = result.Warnings
	}
	return reply, nil
}
