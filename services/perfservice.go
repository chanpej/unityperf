// Package services 定义暴露给前端的 Wails 服务。
package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"unityperf/internal/adbforward"
	"unityperf/internal/capture"
	"unityperf/internal/collector"
	"unityperf/internal/device"
	"unityperf/internal/profileframe"
	"unityperf/internal/profilerproxy"
	"unityperf/internal/protocol"
	"unityperf/internal/unityprofiler"
	"unityperf/internal/upac"
)

// TickEventName 是采集进度事件名，前端据此增量刷新。
const TickEventName = "perf:tick"

// ImportProgressEventName 是加载存档解析进度事件名。
const ImportProgressEventName = "perf:import-progress"

const ExportProgressEventName = "perf:export-progress"

type ExportProgressEvent struct {
	Path    string `json:"path"`
	Percent int    `json:"percent"`
}

const importProgressMinInterval = 80 * time.Millisecond

const tickInterval = 250 * time.Millisecond

// TickEvent 是推送给前端的采集进度。
type TickEvent struct {
	Reconnecting bool   `json:"reconnecting"`
	LastError    string `json:"lastError"`
	TotalFrames  uint64 `json:"totalFrames"`
	Retained     int    `json:"retained"`
	Connected    bool   `json:"connected"`
	Recording    bool   `json:"recording"`
	// Connecting 只用来触发刷新，界面从 Status 读取。
	Connecting bool `json:"connecting"`
}

// FilesDroppedEventName 是把文件拖进主窗口时推送给前端的事件名。
const FilesDroppedEventName = "perf:files-dropped"

// FilesDroppedEvent 携带拖入文件的本机路径，由前端确认后再加载。
type FilesDroppedEvent struct {
	Paths []string `json:"paths"`
}

// ImportProgressEvent 是加载存档时的解析进度。
type ImportProgressEvent struct {
	Phase    string `json:"phase"`
	Done     int    `json:"done"`
	Total    int    `json:"total"`
	Percent  int    `json:"percent"`
	FileName string `json:"fileName"`
}

// Status 是连接状态快照。
type Status struct {
	Connected bool `json:"connected"`
	// Mode 固定为 "profiler"：Unity Editor Profiler 协议采集。
	Mode string `json:"mode"`
	// Transport 为 "adb"（USB adb forward）或空。
	Transport      string             `json:"transport"`
	Device         protocol.Handshake `json:"device"`
	TotalFrames    uint64             `json:"totalFrames"`
	Retained       int                `json:"retained"`
	UnitySupported bool               `json:"unitySupported"`
	// Recording 为 true 时把收到的帧写入会话；false 表示暂停抓取。
	Recording bool `json:"recording"`
	// SourceFile 是当前数据来自的存档路径；实时采集时为空。
	SourceFile string `json:"sourceFile"`
	// DeepProfiling / CallStacks 是工具栏开关；连接后会下发给 Player。
	DeepProfiling bool `json:"deepProfiling"`
	CallStacks    bool `json:"callStacks"`
	// DeepProfilerSupported / ManagedCallstacksSupported 来自 Player 能力位。
	DeepProfilerSupported      bool `json:"deepProfilerSupported"`
	ManagedCallstacksSupported bool `json:"managedCallstacksSupported"`
	// LastError 是最近一次采集异常中断的原因；正常断开、对端 EOF 自动重连或未出错时为空。
	// 解码失步这类问题必须让用户看见，否则界面只会停在"已连接但不再出帧"。
	LastError string `json:"lastError"`
	// Reconnecting 表示用户仍要保持采集，但对端已断开（典型是 Android native Activity
	// 盖住 Unity 时 PlayerConnection 直接 EOF），正在等游戏回到前台后自动重连。
	Reconnecting bool `json:"reconnecting"`
	// Connecting 表示正在建立用户发起的连接，此时 Disconnect 会取消它。
	Connecting bool `json:"connecting"`
	// Unsaved 表示有实时录制还没有完整导出，新建连接会清空它。
	Unsaved bool `json:"unsaved"`
	// Phone 是当前录制所用的手机，录制时没有连接 ADB 则为空。
	Phone *PhoneInfo `json:"phone"`
	// HasRaw 表示会话里有可导出的原始 Profiler 数据流。
	HasRaw      bool   `json:"hasRaw"`
	LogCount    int    `json:"logCount"`
	LogsDropped uint64 `json:"logsDropped"`
}

// PerfService 是性能采集与分析的门面，供前端调用。
type PerfService struct {
	iosLogs           iosLogSession
	renderDoc         renderDocSession
	replay            renderDocReplay
	studio            renderDocStudio
	energy            energyState
	gpu               gpuCounterState
	connectPhoneIP    string
	connectionMu      sync.Mutex
	mu                sync.Mutex
	client            *device.Client
	session           *collector.Session
	transport         string
	tunnel            *adbforward.Tunnel
	adbRun            adbforward.Runner
	emit              func(name string, data any)
	logger            *log.Logger
	logFile           *os.File
	recording         bool
	captureRaw        bool
	replayOnly        bool // The web viewer cannot save, so it drops the raw stream.
	rawGap            bool // A paused or cut stream cannot be concatenated at arbitrary byte offsets.
	sourceFile        string
	loadedHS          protocol.Handshake
	capturePhone      *upac.PhoneInfo
	captureGeneration uint64
	exportSessionID   string
	savedData         recordedData
	updateCancel      context.CancelFunc
	iphones           iphoneUSB
	restartPath       string // Set by RestartApp: start this program after quitting.
	spoolDir          string // Empty means the system's temporary folder.
	rescueDir         string // Empty means the user's documents.
	chipMu            sync.Mutex
	chips             map[string]phoneChip
	memoryEntries     []upac.MemoryEntry
	archiveNotes      []string
	historyInstance   string
	logTransferMu     sync.Mutex
	memoryWindowMu    sync.Mutex
	memoryCaptureMu   sync.Mutex
	memoryProgress    MemoryCaptureProgress
	deep              bool
	callStacks        bool
	lastErr           string

	// wantLive 表示用户点了连接且尚未点断开。对端 EOF 后仍为 true，会自动重连。
	wantLive        bool
	reconnecting    bool
	liveHS          protocol.Handshake
	usbSerial       string
	iphoneSerial    string // 当前或等待重连的 iPhone
	usbPackage      string
	liveHost        string
	livePort        int
	liveKind        string
	reconnectCancel context.CancelFunc
	reconnectDone   chan struct{}
	connectCancel   context.CancelFunc // 正在进行的 Connect 或 ConnectUSB。
	incoming        *unityprofiler.AutoconnectListener
	incomingPort    int
	playerLogs      playerLogBuffer
	usbLogCancel    context.CancelFunc
	screen          screenState

	// tickReq 是"界面需要刷新"的合并信号，容量 1 且非阻塞投递。
	tickReq chan struct{}
	stopUI  chan struct{}
}

// reconnectInterval 是自动重连的间隔。native Activity 关掉后 Unity 会重建
// localabstract:Unity-{包名}，需要反复探测直到它回来。
var reconnectInterval = 400 * time.Millisecond

// NewPerfService 创建服务实例。
func NewPerfService() *PerfService {
	p := &PerfService{
		historyInstance: fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()),
		client:          device.NewClient(),
		session:         collector.NewSession(0),
		adbRun:          adbforward.DefaultRun,
		emit:            func(string, any) {},
		recording:       true,
		captureRaw:      true,
		tickReq:         make(chan struct{}, 1),
		stopUI:          make(chan struct{}),
	}
	p.client.SetRawHandler(p.onRaw)
	p.client.SetLogHandler(p.onPlayerLog)
	go p.uiLoop()
	return p
}

func (p *PerfService) ServiceShutdown() error {
	p.iosLogs.stop(0)
	p.studio.close("")
	p.replay.close("")
	p.shutdownRenderDoc()
	p.Disconnect()
	p.waitEnergyShutdown()
	p.waitGPUCounters()
	close(p.stopUI)
	p.mu.Lock()
	f := p.logFile
	p.logFile = nil
	p.mu.Unlock()
	if f != nil {
		_ = f.Close()
	}
	return nil
}

// openLog 在可执行文件旁开一份诊断日志，记录采集链路的关键指标。
// 排障时不必重新构建就能看清"连上了但没数据"卡在哪一环。
func (p *PerfService) openLog() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(exe), "unityperf.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.logFile = f
	p.logger = log.New(f, "", log.LstdFlags|log.Lmicroseconds)
	p.mu.Unlock()
	p.logf("=== unityperf 启动 ===")
}

func (p *PerfService) logf(format string, args ...any) {
	p.mu.Lock()
	logger := p.logger
	p.mu.Unlock()
	if logger != nil {
		logger.Printf(format, args...)
	}
}

func (p *PerfService) connectedLocked() bool {
	return p.client.Connected()
}

func (p *PerfService) connected() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connectedLocked()
}

// beginConnect 登记一次用户发起的连接，Disconnect 可以取消它。须持有 connectionMu。
func (p *PerfService) beginConnect() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.connectCancel = cancel
	p.mu.Unlock()
	p.notifyUI()
	return ctx, func() {
		cancel()
		p.mu.Lock()
		p.connectCancel = nil
		p.mu.Unlock()
		p.notifyUI()
	}
}

// cancelable 让 adb 命令随连接一起取消。
func cancelable(ctx context.Context, run adbforward.Runner) adbforward.Runner {
	return func(commandCtx context.Context, args ...string) (string, error) {
		commandCtx, cancel := context.WithCancel(commandCtx)
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		out, err := run(commandCtx, args...)
		if ctx.Err() != nil {
			return out, unityprofiler.ErrConnectCanceled
		}
		return out, err
	}
}

// Connect 通过 PlayerConnection 直连指定 IP；端口为 0 时自动查找 Player。
func (p *PerfService) Connect(host string, port int) (protocol.Handshake, error) {
	if serial, viaADB := adbforward.ParseHost(host); viaADB {
		return p.ConnectUSB(serial, "")
	}
	host = strings.TrimSpace(host)
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return protocol.Handshake{}, errors.New("请输入有效的手机 IP 地址")
	}
	if port < 0 || port > 65535 {
		return protocol.Handshake{}, errors.New("端口必须在 1–65535 之间，或使用 0 自动查找")
	}
	return p.connectExclusive(func(ctx context.Context) (protocol.Handshake, error) {
		return p.connectTCP(ctx, host, port, "tcp", true)
	})
}

// connectExclusive 停止等待小游戏后执行 dial，失败时恢复监听。
func (p *PerfService) connectExclusive(dial func(context.Context) (protocol.Handshake, error)) (protocol.Handshake, error) {
	p.connectionMu.Lock()
	defer p.connectionMu.Unlock()
	if err := p.renderDoc.checkUnityConnect(); err != nil {
		return protocol.Handshake{}, err
	}
	p.mu.Lock()
	if p.connectedLocked() || (p.wantLive && p.incoming == nil) {
		p.mu.Unlock()
		return protocol.Handshake{}, errors.New("已有连接或正在重连，请先断开")
	}
	incoming, listenPort := p.incoming, p.incomingPort
	if incoming != nil {
		p.incoming = nil
		p.incomingPort = 0
		p.wantLive = false
		p.reconnecting = false
		p.transport = ""
	}
	p.mu.Unlock()
	if incoming != nil {
		incoming.Close()
	}
	ctx, done := p.beginConnect()
	defer done()
	hs, err := dial(ctx)
	if err != nil && incoming != nil && ctx.Err() == nil {
		p.startDefaultAutoconnect(listenPort)
	}
	return hs, err
}

// ConnectUSB 通过 adb forward 连接 USB 手机上的 Development Player。
// packageID 为应用包名（如 com.company.game），用于 localabstract:Unity-{bundleId}。
// 只使用官方通道，不回退 tcp:55000。
func (p *PerfService) ConnectUSB(serial, packageID string) (protocol.Handshake, error) {
	p.connectionMu.Lock()
	defer p.connectionMu.Unlock()
	if err := p.renderDoc.checkUnityConnect(); err != nil {
		return protocol.Handshake{}, err
	}
	packageID = adbforward.NormalizePackageID(packageID)
	if err := adbforward.ValidatePackageID(packageID); err != nil {
		return protocol.Handshake{}, err
	}
	p.mu.Lock()
	if p.connectedLocked() {
		p.mu.Unlock()
		return protocol.Handshake{}, errors.New("已有连接，请先断开")
	}
	incoming, port := p.incoming, p.incomingPort
	if incoming != nil {
		p.incoming = nil
		p.incomingPort = 0
		p.wantLive = false
		p.reconnecting = false
		p.transport = ""
	} else if p.wantLive && p.reconnecting {
		hs := p.liveHS
		p.mu.Unlock()
		return hs, nil
	}
	p.mu.Unlock()
	if incoming != nil {
		incoming.Close()
	}
	ctx, done := p.beginConnect()
	defer done()
	hs, err := p.dialUSB(ctx, serial, packageID, true)
	if err != nil && incoming != nil && ctx.Err() == nil {
		p.startDefaultAutoconnect(port)
	}
	return hs, err
}

func (p *PerfService) dialUSB(ctx context.Context, serial, packageID string, fresh bool) (protocol.Handshake, error) {
	p.mu.Lock()
	adb := p.adbRun
	p.mu.Unlock()
	run := cancelable(ctx, adb)

	if err := adbforward.ValidatePackageID(packageID); err != nil {
		return protocol.Handshake{}, err
	}

	dev, err := adbforward.ResolveSerial(run, serial)
	if err != nil {
		return protocol.Handshake{}, err
	}
	specs := adbforward.ProbeForwardSpecs(run, dev.Serial, packageID)
	if ctx.Err() != nil {
		return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
	}
	if len(specs) == 0 {
		return protocol.Handshake{}, errors.New("adb forward 失败：未找到 localabstract:Unity-{包名}，请确认 Development Build 正在前台运行")
	}

	var lastErr error
	for _, spec := range specs {
		if !strings.HasPrefix(spec.Remote, "localabstract:Unity-") {
			continue
		}
		adbforward.RemoveStale(run, dev.Serial, spec.Remote)
		tun, err := adbforward.ForwardRemote(adb, dev.Serial, spec.Remote)
		if err != nil {
			lastErr = err
			continue
		}
		hs, err := p.connectTCP(ctx, "127.0.0.1", tun.LocalPort, "adb", fresh)
		if err != nil {
			_ = adbforward.Remove(adb, tun)
			if ctx.Err() != nil {
				return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
			}
			wrapped := fmt.Errorf("adb forward 本机:%d -> %s 已建立。%w", tun.LocalPort, spec.Remote, err)
			if unityprofiler.IsPlayerReject(err) {
				return protocol.Handshake{}, wrapped
			}
			if errors.Is(err, unityprofiler.ErrPlayerSilent) {
				return protocol.Handshake{}, wrapped
			}
			lastErr = fmt.Errorf("adb forward 本机:%d -> %s 已建立，但 Profiler 握手失败（需 Unity 2022 Development Build）: %w", tun.LocalPort, spec.Remote, err)
			continue
		}
		p.client.PatchHandshake(func(h *protocol.Handshake) {
			if h.UnityVersion == "" {
				h.UnityVersion = adbforward.ProbeUnityVersion(run, dev.Serial)
			}
			if h.DeviceModel == "" {
				h.DeviceModel = dev.Model
			}
			if h.OS == "" {
				h.OS = "Android"
			}
		})
		hs, _ = p.client.Handshake()
		p.mu.Lock()
		if ctx.Err() != nil {
			// Disconnect 取消 ctx 时持有 p.mu，之后不会再登记这条转发。
			p.mu.Unlock()
			p.client.Close()
			_ = adbforward.Remove(adb, tun)
			return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
		}
		old := p.tunnel
		p.tunnel = &tun
		p.usbSerial = dev.Serial
		p.usbPackage = packageID
		p.liveHS = hs
		p.loadedHS = hs
		p.startAndroidLogsLocked(adb, dev.Serial, packageID, "", fresh)
		p.mu.Unlock()
		go p.ConnectedPhones()
		if old != nil && (old.LocalPort != tun.LocalPort || old.Remote != tun.Remote) {
			_ = adbforward.Remove(adb, *old)
		}
		return hs, nil
	}
	if lastErr == nil {
		lastErr = errors.New("adb forward 失败：未找到 localabstract:Unity-{包名}，请确认 Development Build 正在前台运行")
	}
	return protocol.Handshake{}, lastErr
}

func (p *PerfService) connectTCP(ctx context.Context, host string, port int, transport string, fresh bool) (protocol.Handshake, error) {
	return p.connectPlayer(ctx, host, transport, fresh, func() (protocol.Handshake, int, error) {
		if transport == "tcp" && port == 0 {
			return p.client.ConnectDirect(ctx, host, p.onFrame, p.onClosed)
		}
		hs, err := p.client.ConnectContext(ctx, host, port, p.onFrame, p.onClosed)
		return hs, port, err
	})
}

// connectPlayer 准备好会话后执行 dial。host 为空表示不经过网络。
func (p *PerfService) connectPlayer(ctx context.Context, host, transport string, fresh bool, dial func() (protocol.Handshake, int, error)) (protocol.Handshake, error) {
	p.mu.Lock()
	if p.connectedLocked() {
		p.mu.Unlock()
		return protocol.Handshake{}, errors.New("已有连接，请先断开")
	}
	if ctx.Err() != nil {
		p.mu.Unlock()
		return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
	}
	if fresh {
		p.resetEnergyLocked()
		p.resetGPUCountersLocked()
		p.session.SetSpool(p.newFrameSpool(), p.spoolFailed)
		p.session.ClearAll()
		p.captureGeneration++
		p.exportSessionID = ""
		p.archiveNotes = nil
		p.memoryEntries = nil
		p.playerLogs.reset(upac.LogTrack{})
		p.capturePhone = nil
		p.resetScreenLocked(true)
		p.sourceFile = ""
		p.loadedHS = protocol.Handshake{}
	}
	p.playerLogs.hasFrame = false
	p.transport = transport
	if fresh {
		p.recording = true
		p.captureRaw = true
		p.rawGap = false
	}
	p.startEnergyLocked()
	p.startGPUCountersLocked()
	p.lastErr = ""
	p.mu.Unlock()

	hs, port, err := dial()
	if err != nil {
		if fresh {
			p.mu.Lock()
			p.transport = ""
			p.mu.Unlock()
		}
		p.logf("连接 %s:%d(%s) 失败: %v", host, port, transport, err)
		return protocol.Handshake{}, err
	}
	p.logf("已连接 %s:%d(%s): 设备=%q 系统=%q 引擎=%q 流版本=%#x",
		host, port, transport, hs.DeviceName, hs.OS, hs.UnityVersion, hs.ProfilerStreamVersion)
	p.mu.Lock()
	deep, stacks := p.deep, p.callStacks
	if ctx.Err() != nil || (!fresh && !p.wantLive) {
		p.transport = ""
		p.mu.Unlock()
		p.client.Close()
		return protocol.Handshake{}, unityprofiler.ErrConnectCanceled
	}
	if fresh {
		p.wantLive = true
	}
	p.reconnecting = false
	p.liveHost = host
	p.livePort = port
	p.liveKind = transport
	if transport == "tcp" && net.ParseIP(host).IsGlobalUnicast() {
		p.startAndroidLogsLocked(p.adbRun, "", "", host, fresh)
	}
	p.liveHS = hs
	p.loadedHS = hs
	if !hs.DeepProfilerSupported {
		p.deep = false
		deep = false
	}
	p.mu.Unlock()
	if deep || stacks {
		if err := p.client.SetProfilerOptions(deep, stacks); err != nil {
			p.logf("下发 Deep Profile/Call Stacks 失败: %v", err)
		}
	}
	if transport == "tcp" {
		if _, err := wirelessEndpoint(host); err == nil {
			go p.ConnectedPhones()
		}
	}
	p.notifyUI()
	return hs, nil
}

// DiscoverPlayers 列出 USB 上可通过 adb forward 连接的设备（不含 Wi‑Fi 组播）。
func (p *PerfService) DiscoverPlayers() ([]unityprofiler.PlayerInfo, error) {
	p.mu.Lock()
	run := p.adbRun
	p.mu.Unlock()
	return adbforward.USBPlayers(run)
}

// Disconnect 断开 Profiler 连接（并拆除 adb forward）。已采集数据保留。
// 正在建立的连接会先被取消，不必等它超时。
func (p *PerfService) Disconnect() {
	p.mu.Lock()
	if p.connectCancel != nil {
		p.connectCancel()
	}
	p.mu.Unlock()
	p.connectionMu.Lock()
	defer p.connectionMu.Unlock()
	p.mu.Lock()
	p.stopEnergyLocked()
	p.energy.enabled = false
	p.energy.status = ""
	p.disableGPUCountersLocked("")
	p.stopScreenLocked()
	incoming := p.incoming
	p.incoming = nil
	p.incomingPort = 0
	if p.usbLogCancel != nil {
		p.usbLogCancel()
		p.usbLogCancel = nil
	}
	p.wantLive = false
	p.reconnecting = false
	p.stopReconnectLocked()
	reconnectDone := p.reconnectDone
	p.reconnectDone = nil
	p.usbSerial = ""
	p.usbPackage = ""
	p.iphoneSerial = ""
	p.liveHost = ""
	p.livePort = 0
	p.liveKind = ""
	p.liveHS = protocol.Handshake{}
	p.mu.Unlock()
	if incoming != nil {
		incoming.Close()
	}
	p.client.Close()
	if reconnectDone != nil {
		// 等旧的重连退出，它不能再改动随后新建的连接。
		<-reconnectDone
	}
	p.mu.Lock()
	p.transport = ""
	tun := p.tunnel
	p.tunnel = nil
	run := p.adbRun
	p.mu.Unlock()
	if tun != nil {
		_ = adbforward.Remove(run, *tun)
	}
	p.logf("已断开")
	p.notifyUI()
}

// Status 返回连接状态快照。
func (p *PerfService) Status() Status {
	p.mu.Lock()
	logCount, dropped := len(p.playerLogs.track.Entries), p.playerLogs.track.Dropped
	transport := p.transport
	recording := p.recording
	sourceFile := p.sourceFile
	loadedHS := p.loadedHS
	liveHS := p.liveHS
	deep := p.deep
	callStacks := p.callStacks
	lastErr := p.lastErr
	reconnecting := p.reconnecting
	connecting := p.connectCancel != nil
	phone := p.capturePhone
	recorded := p.recordedDataLocked()
	unsaved := sourceFile == "" && !recorded.empty() && recorded != p.savedData
	p.mu.Unlock()
	hs, _ := p.client.Handshake()
	if hs == (protocol.Handshake{}) {
		if liveHS != (protocol.Handshake{}) {
			hs = liveHS
		} else {
			hs = loadedHS
		}
	}
	connected := p.client.Connected()
	return Status{
		LogCount:                   logCount,
		LogsDropped:                dropped,
		Connected:                  connected,
		Mode:                       "profiler",
		Transport:                  transport,
		Device:                     hs,
		TotalFrames:                p.session.Total(),
		Retained:                   p.session.Len(),
		UnitySupported:             (connected || reconnecting) && hs.Supported(),
		Recording:                  recording,
		SourceFile:                 sourceFile,
		DeepProfiling:              deep,
		CallStacks:                 callStacks,
		DeepProfilerSupported:      hs.DeepProfilerSupported,
		ManagedCallstacksSupported: hs.ManagedCallstacksSupported,
		LastError:                  lastErr,
		Reconnecting:               reconnecting,
		Connecting:                 connecting,
		Unsaved:                    unsaved,
		Phone:                      phone,
		HasRaw:                     p.session.Len() > 0 && p.session.RawLen() > 0,
	}
}

func (p *PerfService) Frames(offset, limit int) []protocol.FrameData {
	return p.session.Range(offset, limit)
}

func (p *PerfService) Latest(n int) []protocol.FrameData {
	return p.session.Latest(n)
}

func (p *PerfService) FrameAt(index int) protocol.FrameData {
	f, ok := p.session.At(index)
	if !ok {
		return protocol.FrameData{}
	}
	return f
}

func (p *PerfService) FrameCount() int {
	return p.session.Len()
}

func (p *PerfService) Stats() collector.Stats {
	return p.session.Stats()
}

func (p *PerfService) Clear() {
	p.mu.Lock()
	p.clearLocked()
	p.mu.Unlock()
	p.notifyUI()
}

// ReturnToLive 退出回放，保留已有的 Player 连接或监听，等待新的实时帧。
func (p *PerfService) ReturnToLive() {
	p.mu.Lock()
	// 重复点击或延迟到达的请求不能清除已经开始的实时录制。
	if p.sourceFile == "" {
		p.mu.Unlock()
		return
	}
	p.recording = true
	p.clearLocked()
	p.mu.Unlock()
	p.notifyUI()
}

func (p *PerfService) clearLocked() {
	connected := p.client.Connected()
	p.session.SetSpool(p.newFrameSpool(), p.spoolFailed)
	p.session.ClearAll()
	p.captureGeneration++
	p.exportSessionID = ""
	p.archiveNotes = nil
	p.memoryEntries = nil
	p.playerLogs.reset(upac.LogTrack{})
	if !connected || p.sourceFile != "" {
		p.capturePhone = nil
	}
	// A live decoder can finish a split record after Clear. A new decoder
	// cannot replay that suffix. Keep normalized frames until a fresh header.
	p.rawGap = connected
	p.resetEnergyLocked()
	p.resetGPUCountersLocked()
	p.resetScreenLocked(false)
	if connected || p.screen.epoch > 0 {
		p.screen.epoch = 1
	}
	p.sourceFile = ""
	p.loadedHS = protocol.Handshake{}
	// A listening Player can be temporarily offline. Its next connection still
	// belongs to a live capture and must retain raw data for export.
	p.captureRaw = connected || p.wantLive
	p.startEnergyLocked()
	p.startGPUCountersLocked()
}

// SetRecording 开关抓取。连接保持不变；暂停时丢弃新到的帧，已采集数据保留。
func (p *PerfService) SetRecording(on bool) {
	p.mu.Lock()
	if on && p.sourceFile != "" {
		// Never append a live Player to a loaded archive.
		if !p.client.Connected() {
			p.mu.Unlock()
			return
		}
		p.clearLocked()
	}
	p.recording = on
	if !on {
		p.playerLogs.hasFrame = false
	}
	if on {
		p.startEnergyLocked()
		p.startGPUCountersLocked()
	} else {
		p.stopEnergyLocked()
		if p.energy.enabled {
			p.energy.status = "已暂停"
		}
		p.pauseGPUCountersLocked()
	}
	p.mu.Unlock()
	p.logf("采集开关: recording=%v", on)
	p.notifyUI()
}

// SetDeepProfiling 开关 Deep Profile。连接后立即下发给 Player，影响后续帧。
func (p *PerfService) SetDeepProfiling(on bool) error {
	return p.changeProfilerOption(true, on)
}

func (p *PerfService) SetCallStacks(on bool) error {
	return p.changeProfilerOption(false, on)
}

func (p *PerfService) changeProfilerOption(isDeep, on bool) error {
	p.mu.Lock()
	deep, stacks := p.deep, p.callStacks
	if isDeep {
		deep = on
	} else {
		stacks = on
	}
	if p.client.Connected() {
		if err := p.client.SetProfilerOptions(deep, stacks); err != nil {
			p.mu.Unlock()
			return err
		}
	}
	p.deep, p.callStacks = deep, stacks
	p.mu.Unlock()
	p.notifyUI()
	return nil
}

// FrameHierarchy 返回选中帧的 CPU Hierarchy。
func (p *PerfService) FrameHierarchy(index int) ([]protocol.SampleNode, error) {
	frame, ok := p.session.FrameAt(index)
	if !ok {
		return nil, nil
	}
	frame, err := p.loadFrame(frame)
	return slices.Clone(frame.MainThread), err
}

// loadFrame reads the sample trees of an archived frame from disk.
func (p *PerfService) loadFrame(frame profileframe.Frame) (profileframe.Frame, error) {
	loaded, err := frame.Load()
	if err != nil {
		err = fmt.Errorf("无法从存档读取第 %d 帧：%w", frame.Summary.FrameIndex, err)
		p.logf("%v", err)
	}
	return loaded, err
}

func (p *PerfService) FrameTimeline(index int, frameIndex uint64) ([]protocol.TimelineThread, error) {
	frame, ok := p.session.FrameAt(index)
	if !ok || frame.Summary.FrameIndex != frameIndex {
		return nil, nil
	}
	frame, err := p.loadFrame(frame)
	return frame.TimelineThreads(), err
}

func (p *PerfService) FrameTimelineContext(index int, frameIndex uint64) ([]protocol.TimelineFrame, error) {
	const neighbors = 3
	if index < 0 {
		return nil, nil
	}
	start := max(0, index-neighbors)
	frames := p.session.RangeFrames(start, index-start+neighbors+1)
	selected := index - start
	if selected >= len(frames) || frames[selected].Summary.FrameIndex != frameIndex {
		return nil, nil
	}
	anchor := frames[selected]
	left, right := selected, selected
	for left > 0 && timelineFramesShareClock(frames[left-1], frames[left]) {
		left--
	}
	for right+1 < len(frames) && timelineFramesShareClock(frames[right], frames[right+1]) {
		right++
	}
	result := make([]protocol.TimelineFrame, right-left+1)
	for position := left; position <= right; position++ {
		frame, err := p.loadFrame(frames[position])
		if err != nil {
			return nil, err
		}
		result[position-left] = protocol.TimelineFrame{
			FrameIndex: frame.Summary.FrameIndex, DurationMs: timelineFrameDuration(frame),
			Selected: position == selected, Threads: frame.TimelineThreads(),
		}
	}
	center := selected - left
	for position := center - 1; position >= 0; position-- {
		result[position].OffsetMs = result[position+1].OffsetMs - result[position].DurationMs
	}
	for position := center + 1; position < len(result); position++ {
		result[position].OffsetMs = result[position-1].OffsetMs + result[position-1].DurationMs
	}
	if anchor.PlayerEndNS > anchor.PlayerStartNS {
		for position := range result {
			result[position].OffsetMs = float64(frames[left+position].PlayerStartNS-anchor.PlayerStartNS) / 1e6
		}
	}
	return result, nil
}

func timelineFramesShareClock(previous, next profileframe.Frame) bool {
	if previous.ClockEpoch != next.ClockEpoch || previous.Summary.FrameIndex >= next.Summary.FrameIndex {
		return false
	}
	previousTimed := previous.PlayerEndNS > previous.PlayerStartNS
	nextTimed := next.PlayerEndNS > next.PlayerStartNS
	if previousTimed != nextTimed {
		return false
	}
	if previousTimed {
		return previous.PlayerEndNS <= next.PlayerStartNS
	}
	return previous.Summary.FrameIndex+1 == next.Summary.FrameIndex && timelineFrameDuration(previous) > 0 && timelineFrameDuration(next) > 0
}

func timelineFrameDuration(frame profileframe.Frame) float64 {
	if frame.PlayerEndNS > frame.PlayerStartNS {
		return float64(frame.PlayerEndNS-frame.PlayerStartNS) / 1e6
	}
	return float64(max(frame.Summary.CPUTimeMs, frame.Summary.MainThreadMs))
}

// RevealExport selects the saved capture in the system file manager.
func (p *PerfService) RevealExport(path string) error {
	fullPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		return fmt.Errorf("无法定位导出文件：%w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("导出路径不是文件")
	}
	return revealFile(fullPath)
}

// ExportCapture stores the current PD3U stream as a native .upac archive.
func (p *PerfService) ExportCapture(path string) error {
	return p.ExportCaptureSelected(path, ExportSelection{Frames: true, Screens: true, Snapshots: true, PSS: true, Energy: true, GPU: true, Logs: true})
}

type ExportSelection struct {
	Logs      bool `json:"logs"`
	Frames    bool `json:"frames"`
	Screens   bool `json:"screens"`
	Snapshots bool `json:"snapshots"`
	PSS       bool `json:"pss"`
	Energy    bool `json:"energy"`
	GPU       bool `json:"gpu"`
}

func (p *PerfService) ExportUnityData(path, editor string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	recorded := p.recordedData()
	count, err := capture.ExportWithEditor(ctx, strings.TrimSpace(editor), strings.TrimSpace(path), p.session.Raw())
	if err == nil {
		p.markSaved(recorded, ExportSelection{Frames: true})
		p.logf("Unity Editor 已导出 %d 帧 -> %s", count, path)
	}
	return count, err
}

// ImportCapture loads either a native .upac archive or a Unity Editor .data
// file. .upac is the native lossless PD3U session format.
func (p *PerfService) ImportCapture(path string) (int, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return 0, errors.New("加载路径为空")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".upac":
		return p.importUPAC(path)
	case ".uppc":
		return p.importUPPC(path)
	default:
		return p.importUnityData(path)
	}
}

func (p *PerfService) importUnityData(path string) (int, error) {
	fileName := filepath.Base(path)
	last := time.Time{}
	p.emitImportProgress(fileName, "read", 0, 1, true, &last)
	file, err := capture.LoadFileWithProgress(path, func(done, total int64) {
		p.emitImportProgress(fileName, "parse", int(done), int(total), false, &last)
	})
	if err != nil {
		return 0, fmt.Errorf("无法读取 Unity Editor .data：%w", err)
	}
	if len(file.Frames) == 0 {
		return 0, errors.New("Profiler .data 没有可解析的帧")
	}
	p.emitImportProgress(fileName, "parse", 1, 1, true, &last)
	return p.finishImport(path, upac.File{Frames: file.Frames, Handshake: file.Handshake})
}

func (p *PerfService) importUPAC(path string) (int, error) {
	file, err := p.readUPAC(path)
	if err != nil {
		return 0, err
	}
	return p.finishImport(path, file)
}

// readUPAC returns an archive with decoded frames, whichever kind it holds.
func (p *PerfService) readUPAC(path string) (upac.File, error) {
	fileName := filepath.Base(path)
	last := time.Time{}
	p.emitImportProgress(fileName, "read", 0, 1, true, &last)
	replay := p.newFrameReplay()
	defer replay.close()
	releasePrevious := sync.OnceFunc(p.releaseReplay)
	var raw [][]byte
	decoding, metadataOnly, chunks := true, true, 0
	file, err := upac.OpenStream(path, func(done, total int) {
		releasePrevious()
		p.emitImportProgress(fileName, "parse", done, total, false, &last)
	}, func(index, total int, body []byte) {
		releasePrevious()
		chunks = total
		metadataOnly = metadataOnly && isStreamMetadata(body)
		// The rest of the archive is still read, so that a damaged file is
		// reported as such.
		decoding = decoding && replay.Feed(body)
		if !p.replayOnly {
			raw = append(raw, body)
		}
		p.emitImportProgress(fileName, "parse", index+1, total, false, &last)
	})
	if err != nil {
		return upac.File{}, fmt.Errorf("无法读取 UPAC 存档：%w", err)
	}
	standalone := len(file.Memory) > 0 || len(file.Screen.Shots) > 0 || len(file.Energy.Samples) > 0 || len(file.GPU.Samples) > 0 || len(file.Logs.Entries) > 0
	if chunks == 0 || (metadataOnly && standalone) {
		n := len(file.Frames)
		p.emitImportProgress(fileName, "parse", n, n, true, &last)
		return file, nil
	}
	frames, err := replay.finish()
	if err != nil {
		return upac.File{}, fmt.Errorf("解析 %s 的 PD3U 数据失败：%w", filepath.Ext(path), err)
	}
	p.emitImportProgress(fileName, "parse", chunks, chunks, true, &last)
	file.Raw, file.Frames = raw, frames
	return file, nil
}

// releaseReplay makes room for the next recording where memory is scarce. The
// desktop version keeps the previous one until the new one has loaded.
func (p *PerfService) releaseReplay() {
	if p.replayOnly {
		p.Clear()
	}
}

// importUPPC loads a transparent Editor↔Player proxy capture. It is a lossless
// PD3U source and preserves the counters unavailable in Unity Editor .data files.
func (p *PerfService) importUPPC(path string) (int, error) {
	fileName := filepath.Base(path)
	last := time.Time{}
	p.emitImportProgress(fileName, "read", 0, 1, true, &last)
	captureFile, err := profilerproxy.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("无法读取 UPPC 原始抓包：%w", err)
	}
	return p.importRawPD3U(path, fileName, upac.File{Raw: captureFile.Bodies, Handshake: handshakeFromPD3U(captureFile.Bodies)}, &last)
}

func (p *PerfService) importRawPD3U(path, fileName string, file upac.File, last *time.Time) (int, error) {
	raw := file.Raw
	frames, err := p.replayFrames(raw, func(done, total int) {
		p.emitImportProgress(fileName, "parse", done, total, false, last)
	})
	if err != nil {
		return 0, fmt.Errorf("解析 %s 的 PD3U 数据失败：%w", filepath.Ext(path), err)
	}
	if len(frames) == 0 {
		return 0, fmt.Errorf("%s 存档没有可解析的帧", strings.TrimPrefix(strings.ToUpper(filepath.Ext(path)), "."))
	}
	p.emitImportProgress(fileName, "parse", len(raw), len(raw), true, last)
	file.Frames = frames
	return p.finishImport(path, file)
}

func handshakeFromPD3U(raw [][]byte) protocol.Handshake {
	for _, body := range raw {
		header, err := unityprofiler.ParseStreamHeader(body)
		if err == nil {
			return protocol.Handshake{
				UnityVersion: header.EngineVersion, ProfilerStreamVersion: header.FormatVersion,
				MainThreadID: header.MainThreadID,
			}
		}
	}
	return protocol.Handshake{}
}

const exampleName = "示例录制 · 场景加载.upac"

// OpenExample uses the normal decoder and cannot replace a user's session.
func (p *PerfService) OpenExample() (int, error) {
	raw := unityprofiler.ExampleRecording()
	frames, err := unityprofiler.ReplayFrames(raw)
	if err != nil {
		return 0, err
	}
	hs := handshakeFromPD3U(raw)
	hs.DeviceName = "示例录制"
	sample := upac.File{Handshake: hs, Frames: frames, Raw: raw, Notes: []string{"UnityPerf 内置示例，数据由模拟 Player 生成。"}}
	return p.installCapture(exampleName, sample, true)
}

func (p *PerfService) finishImport(path string, file upac.File) (int, error) {
	return p.installCapture(path, file, false)
}

func (p *PerfService) installCapture(path string, file upac.File, example bool) (int, error) {
	// Publish every track together. A live callback must never append a frame
	// between replacing the replay data and turning off recording.
	p.mu.Lock()
	if example && (p.client.Connected() || (p.wantLive && p.incoming == nil) || p.sourceFile != "" || p.session.Len() != 0 || p.session.RawLen() != 0 || len(p.memoryEntries) != 0 || len(p.screen.track.Shots) != 0 || len(p.energy.track.Samples) != 0 || len(p.playerLogs.track.Entries) > 0 || p.energy.enabled || len(p.gpu.track.Samples) != 0 || p.gpu.enabled) {
		p.mu.Unlock()
		return 0, errors.New("请先保存并清空当前会话，再打开示例")
	}
	p.session.SetSpool(p.newFrameSpool(), p.spoolFailed)
	p.session.ReplaceFrames(file.Frames)
	if len(file.Raw) > 0 && !p.replayOnly {
		p.session.SetRaw(file.Raw)
	}
	p.resetScreenLocked(true)
	p.resetEnergyLocked()
	p.resetGPUCountersLocked()
	p.energy.enabled = false
	p.energy.track = file.Energy
	p.disableGPUCountersLocked("")
	p.gpu.track = file.GPU
	p.screen.track = file.Screen
	p.sourceFile = path
	p.loadedHS = file.Handshake
	p.captureGeneration++
	p.exportSessionID = file.SessionID
	p.archiveNotes = file.Notes
	p.memoryEntries = file.Memory
	p.playerLogs.reset(file.Logs)
	p.capturePhone = file.Phone
	p.captureRaw = false
	p.rawGap = false
	if p.client.Connected() || p.wantLive {
		p.recording = false
	}
	n := p.session.Len()
	p.mu.Unlock()
	p.logf("已加载 %d 帧 <- %s", n, path)
	p.notifyUI()
	return n, nil
}

func (p *PerfService) onFrame(frame profileframe.Frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.recording || p.sourceFile != "" {
		if p.captureRaw {
			p.rawGap = true
		}
		return
	}
	if p.rawGap && p.captureRaw {
		// The first frame after a cut may be delivered by a pending callback.
		p.useDecodedFramesLocked()
	}
	if frame.PlayerEndNS > frame.PlayerStartNS {
		frame.ClockEpoch = p.screen.epoch
		now := energyNowNS()
		p.screen.track.Observe(frame.ClockEpoch, now, frame.PlayerEndNS)
		if frame.ClockEpoch > 0 {
			if p.energy.track.Offsets == nil {
				p.energy.track.Offsets = make(map[int]int64)
			}
			off := now - frame.PlayerEndNS
			if old, ok := p.energy.track.Offsets[frame.ClockEpoch]; !ok || off < old {
				p.energy.track.Offsets[frame.ClockEpoch] = off
			}
			if old, ok := p.gpu.track.Offsets[frame.ClockEpoch]; !ok || off < old {
				if p.gpu.track.Offsets == nil {
					p.gpu.track.Offsets = make(map[int]int64)
				}
				p.gpu.track.Offsets[frame.ClockEpoch] = off
			}
		}
	}
	p.session.AppendFrame(frame)
	p.playerLogs.hasFrame = true
	p.notifyUI()
}

func onlyStreamMetadata(raw [][]byte) bool {
	for _, body := range raw {
		if !isStreamMetadata(body) {
			return false
		}
	}
	return true
}

func isStreamMetadata(body []byte) bool {
	if unityprofiler.IsStreamHeader(body) {
		return true
	}
	chunk, err := unityprofiler.ParseChunk(body)
	return err == nil && chunk.IsMetadata()
}

func (p *PerfService) useDecodedFramesLocked() {
	p.session.SetRaw(nil)
	p.captureRaw = false
	p.rawGap = false
	p.archiveNotes = []string{"清空或暂停后继续录制，已保存可见帧、调用树及时间线。"}
}

func (p *PerfService) onRaw(body []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sourceFile != "" {
		return
	}
	header := unityprofiler.IsStreamHeader(body)
	if header {
		p.screen.epoch++
		p.playerLogs.hasFrame = false
	}
	if !p.captureRaw {
		return
	}
	if !p.recording {
		p.rawGap = true
		return
	}
	if p.rawGap {
		if !header || p.session.Len() != 0 {
			p.useDecodedFramesLocked()
			return
		}
		p.session.SetRaw(nil)
		p.screen.epoch = 1
		p.rawGap = false
	}
	p.session.AppendRaw(body)
}

func (p *PerfService) onClosed(err error) {
	p.mu.Lock()
	if p.usbLogCancel != nil {
		p.usbLogCancel()
		p.usbLogCancel = nil
	}
	want := p.wantLive
	if !want {
		p.lastErr = ""
		if err != nil {
			p.lastErr = strings.TrimPrefix(err.Error(), "unityprofiler: ")
		}
		p.mu.Unlock()
		if err != nil {
			p.logf("采集连接关闭: %v", err)
		} else {
			p.logf("采集连接关闭")
		}
		p.notifyUI()
		return
	}
	if err == nil {
		// 本端 Close（重连前清理）。用户点断开时 wantLive 已是 false。
		p.mu.Unlock()
		return
	}
	if !unityprofiler.IsLostConnection(err) {
		p.wantLive = false
		p.reconnecting = false
		p.stopReconnectLocked()
		p.lastErr = strings.TrimPrefix(err.Error(), "unityprofiler: ")
		p.mu.Unlock()
		p.logf("采集连接关闭: %v", err)
		p.notifyUI()
		return
	}
	if p.reconnecting {
		p.mu.Unlock()
		p.logf("采集连接中断（%v），继续等待游戏恢复", err)
		p.notifyUI()
		return
	}
	p.reconnecting = true
	p.lastErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	p.reconnectCancel = cancel
	done := make(chan struct{})
	p.reconnectDone = done
	p.mu.Unlock()
	p.logf("采集连接被游戏断开（%v），等待回到前台后自动重连", err)
	p.notifyUI()
	go func() {
		defer close(done)
		p.reconnectLoop(ctx)
	}()
}

func (p *PerfService) stopReconnectLocked() {
	if p.reconnectCancel != nil {
		p.reconnectCancel()
		p.reconnectCancel = nil
	}
}

func (p *PerfService) reconnectLoop(ctx context.Context) {
	defer func() {
		p.mu.Lock()
		if ctx.Err() != nil {
			p.reconnecting = false
		}
		p.mu.Unlock()
		p.notifyUI()
	}()
	logged := false
	for {
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		if !p.wantLive || p.client.Connected() {
			p.reconnecting = false
			p.mu.Unlock()
			return
		}
		kind, serial, pkg, iphone := p.liveKind, p.usbSerial, p.usbPackage, p.iphoneSerial
		host, port := p.liveHost, p.livePort
		interval := reconnectInterval
		p.mu.Unlock()

		p.client.Close()
		var err error
		if kind == "adb" {
			_, err = p.dialUSB(ctx, serial, pkg, false)
		} else if kind == iphoneTransport {
			_, err = p.dialIPhone(ctx, iphone, false)
		} else {
			_, err = p.connectTCP(ctx, host, port, kind, false)
		}
		if err == nil {
			p.logf("已恢复采集连接")
			return
		}
		if ctx.Err() != nil {
			return
		}
		if unityprofiler.IsPlayerReject(err) {
			p.mu.Lock()
			p.wantLive = false
			p.reconnecting = false
			p.lastErr = strings.TrimPrefix(err.Error(), "unityprofiler: ")
			p.mu.Unlock()
			p.logf("自动重连失败（Player 拒绝）: %v", err)
			p.notifyUI()
			return
		}
		if !logged {
			p.logf("等待游戏恢复采集: %v", err)
			logged = true
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func importPercent(done, total int) int {
	if total <= 0 {
		if done > 0 {
			return 100
		}
		return 0
	}
	p := done * 100 / total
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

func (p *PerfService) emitImportProgress(fileName, phase string, done, total int, force bool, last *time.Time) {
	now := time.Now()
	if !force && last != nil && !last.IsZero() && now.Sub(*last) < importProgressMinInterval {
		return
	}
	if last != nil {
		*last = now
	}
	percent := 0
	if phase != "read" {
		percent = importPercent(done, total)
	}
	ev := ImportProgressEvent{
		Phase:    phase,
		Done:     done,
		Total:    total,
		Percent:  percent,
		FileName: fileName,
	}
	p.mu.Lock()
	emit := p.emit
	p.mu.Unlock()
	if emit != nil {
		emit(ImportProgressEventName, ev)
	}
}

// notifyUI 请求刷新界面；通道满即丢弃（合并为一次刷新），永不阻塞调用方。
func (p *PerfService) notifyUI() {
	select {
	case p.tickReq <- struct{}{}:
	default:
	}
}

// uiLoop 独占事件推送，是唯一允许被 webview 拖慢的 goroutine。
func (p *PerfService) uiLoop() {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	var last TickEvent
	var logAt time.Time
	for {
		select {
		case <-p.stopUI:
			return
		case <-p.tickReq:
		case <-ticker.C:
		}
		p.mu.Lock()
		recording := p.recording
		reconnecting, lastErr := p.reconnecting, p.lastErr
		connecting := p.connectCancel != nil
		p.mu.Unlock()
		ev := TickEvent{
			Connecting:   connecting,
			Reconnecting: reconnecting,
			LastError:    lastErr,
			TotalFrames:  p.session.Total(),
			Retained:     p.session.Len(),
			Connected:    p.connected(),
			Recording:    recording,
		}
		if ev != last {
			last = ev
			p.mu.Lock()
			emit := p.emit
			p.mu.Unlock()
			emit(TickEventName, ev)
		}
		if ev.Connected && time.Since(logAt) >= time.Second {
			logAt = time.Now()
			p.logf("采集中: 帧=%d 保留=%d 解码=%+v", ev.TotalFrames, ev.Retained, p.client.DecodeStats())
		}
	}
}

func (p *PerfService) CaptureRenderEvents() ([]unityprofiler.RenderEvent, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return p.client.CaptureRenderEvents(ctx)
}

func (p *PerfService) BeginRenderDebug() ([]unityprofiler.RenderEvent, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return p.client.BeginRenderDebug(ctx)
}
func (p *PerfService) SetRenderLimit(limit int) error { return p.client.SetRenderLimit(limit) }
func (p *PerfService) EndRenderDebug() error          { return p.client.EndRenderDebug() }

func (p *PerfService) RenderDetail(limit int) (*unityprofiler.RenderDetail, error) {
	return p.client.RenderDetail(limit)
}
