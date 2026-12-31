package capturectl

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// One catalog drives help, JSON discovery, argument parsing and server-side validation.
type Command struct {
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Effect      string               `json:"effect"`
	Args        map[string]Parameter `json:"args"`
}
type Parameter struct {
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Choices  []string `json:"choices,omitempty"`
}

func cmd(name, desc, effect, fields string) Command {
	c := Command{name, desc, effect, map[string]Parameter{}}
	for _, field := range strings.Fields(fields) {
		k, typ, _ := strings.Cut(field, ":")
		p := Parameter{Type: typ, Required: strings.HasSuffix(k, "!")}
		if strings.Contains(typ, "|") {
			p.Choices = strings.Split(typ, "|")
			p.Type = "string"
		}
		c.Args[strings.TrimSuffix(k, "!")] = p
	}
	return c
}

var Catalog = []Command{
	cmd("schema", "列出全部命令、必填字段、类型和副作用", "read", ""),
	cmd("status", "当前连接、帧数、录制状态与回放文件", "read", ""),
	cmd("devices", "列出已授权的 Android 设备，合并 USB 和无线通道", "read", ""),
	cmd("players", "列出 ADB Player 候选设备", "read", ""),
	cmd("addresses", "本机可用于小游戏连接的 IPv4 地址", "read", ""),
	cmd("connect", "连接指定 Android Player，已有数据时需 confirm", "session", "serial!:string package!:string confirm:bool"),
	cmd("iphones", "列出插线的 iPhone", "read", ""),
	cmd("connect-ios", "连接插线 iPhone 上的 Unity 2022 开发包，只插一台时可省略 serial", "session", "serial:string confirm:bool"),
	cmd("connect-ip", "按 IP 连接 Player，port 默认为自动探测", "session", "host!:string port:int confirm:bool"),
	cmd("listen", "启动小游戏监听，默认 37100，可用 host 限定手机 IP", "session", "host:string port:int confirm:bool"),
	cmd("disconnect", "断开 Player 和监听，取消正在建立的连接，停止采集，保留已录数据", "session", ""),
	cmd("adb-disconnect", "断开一条无线 ADB 连接，serial 取自 devices 的 wireless", "device", "serial!:string"),
	cmd("pause", "暂停性能录制", "session", ""),
	cmd("resume", "恢复采集，回放时先调用 live", "session", ""),
	cmd("clear", "清空当前录制，必须确认", "destructive", "confirm!:bool"),
	cmd("live", "退出回放，保留连接并开始实时采集", "session", ""),
	cmd("deep-profile", "切换 Deep Profile，取决于 Player 能力", "session", "enabled!:bool"),
	cmd("call-stacks", "切换调用栈采集", "session", "enabled!:bool"),
	cmd("wait", "等待保留帧数达到 frames，默认 30 秒", "read", "frames!:int seconds:int"),
	cmd("example", "空会话中加载 240 帧内置示例", "session", ""),
	cmd("open", "载入 .upac、.uppc 或 .data，替换已有数据时需 confirm", "session", "path!:path confirm:bool"),
	cmd("export-options", "列出可导出的录制内容", "read", ""),
	cmd("export", "保存新 UPAC，split=true 时 path 指定目录，按轨道独立保存。默认所有可用轨道，可按逗号指定 frames,screens,snapshots,pss,energy,gpu,logs，日志可能包含敏感信息", "file", "path!:path include:string split:bool"),
	cmd("stats", "FPS、CPU 分位数、GC 和内存等汇总", "read", ""),
	cmd("frames", "读取帧摘要，offset 从 0 开始，limit 默认 60，最多 2000", "read", "offset:int limit:int"),
	cmd("latest", "最近的帧摘要，limit 默认 1", "read", "limit:int"),
	cmd("slowest", "按 CPU 耗时降序找慢帧，返回可用于 frame 的 index", "read", "limit:int"),
	cmd("frame", "指定保留下标的计数器，0 为最早，省略时最新", "read", "index:int"),
	cmd("hierarchy", "主线程调用树，默认最新帧", "read", "index:int"),
	cmd("timeline", "多线程时间线，context=true 附相邻帧", "read", "index:int context:bool"),
	cmd("heavy", "区间调用树和热点函数，start 和 end 均包含，最多 2000 帧", "read", "start!:int end!:int"),
	cmd("hotspots", "各线程自身耗时最高的函数，默认最近 60 帧，每线程 10 项", "read", "start:int end:int limit:int"),
	cmd("screen-start", "启用截图轨道，可指定无线 ADB 地址", "device", "address:string"),
	cmd("screen-stop", "停止截图轨道", "device", ""),
	cmd("screens", "缩略图索引，默认不返回图片，传 index 指定选中帧", "read", "offset:int limit:int index:int images:bool"),
	cmd("memory-list", "列出本次会话快照和 PSS，默认省略缩略图", "read", "images:bool"),
	cmd("memory-progress", "读取内存快照采集进度", "read", ""),
	cmd("memory-detail", "按记录 ID 读取对象及堆详情", "read", "id!:string"),
	cmd("memory-open", "离线读取 .snap 的原生对象类型摘要", "read", "path!:path"),
	cmd("pss", "采集 Android 前台进程 PSS，连接插线 iPhone 时采集游戏的内存占用", "device", ""),
	cmd("snapshot", "采集 Unity 内存快照，可能暂停 Player", "device", "source!:android|mini"),
	cmd("energy-devices", "列出支持 Android 电池采集的无线 ADB 设备", "read", ""),
	cmd("iphone-processes", "列出 iPhone 进程，可能触发信任提示", "device", ""),
	cmd("ios-reports", "列出 iPhone 诊断报告", "device", ""),
	cmd("ios-preview", "预览 iPhone 诊断报告", "device", "device!:string name!:string"),
	cmd("ios-copy", "复制 iPhone 报告原文件到 Windows 剪贴板", "clipboard", "device!:string name!:string"),
	cmd("ios-logs", "读取当前 iPhone 系统日志快照，默认 3 秒，最多 20 秒", "device", "seconds:int"),
	cmd("energy-start", "Android 的 target 是无线 ADB 地址，iPhone 是进程名、包名或 PID", "device", "platform!:android|iphone target!:string"),
	cmd("energy-stop", "停止能耗采集，保留记录", "session", ""),
	cmd("energy", "读取按帧对齐的能耗或独立 30 秒窗口，position 单位毫秒，省略为最新", "read", "offset:int limit:int position:int"),
	cmd("energy-status", "最近的能耗值和样本数，不含分箱", "read", ""),
	cmd("gpu-counters-start", "在 Adreno、Mali 或 PowerVR 真机上采集 GPU 硬件计数器（整机数据），会临时向手机推送采集程序，preset 默认 core", "device", "serial:string preset:core|shader|texture|bandwidth|geometry"),
	cmd("gpu-counters-stop", "停止 GPU 计数器采集，保留记录", "device", ""),
	cmd("gpu-counters", "读取按帧对齐的 GPU 计数器或独立 30 秒窗口，metrics 为逗号分隔的指标名，默认全部", "read", "offset:int limit:int position:int metrics:string"),
	cmd("gpu-counters-status", "GPU 计数器的最近读数、指标和样本数", "read", ""),
	cmd("player-logs", "读取实时或录制中的 Unity 日志，after 为上次返回的日志 ID，limit 可限制条数", "read", "after:int limit:int"),
	cmd("adb-logs", "Android logcat，limit 可取 200、500、2000 或 5000", "read", "serial!:string buffer:default|main|system|crash|events|all limit:int"),
	cmd("log-files", "浏览 Android 日志，location 填包名或自定义目录", "read", "serial!:string source!:app|wechat|mini|folder location:string"),
	cmd("log-preview", "预览 Android 文本文件末尾 64 KiB", "read", "serial!:string remote!:string"),
	cmd("log-copy", "复制手机日志原文件至 Windows 剪贴板", "clipboard", "serial!:string remote!:string"),
	cmd("render-events", "抓取渲染事件列表，完成后自动释放", "device", ""),
	cmd("render-detail", "抓取一个事件详情，默认最后一个，最多等 65 秒，自动释放", "device", "limit:int images:bool"),
	cmd("gpu-target", "只读检查 Android 图形抓帧目标，默认前台程序", "read", "serial!:string package:string"),
	cmd("gpu-attach", "连接已有 RenderDoc 进程，不重启游戏", "device", "serial!:string package!:string"),
	cmd("gpu-restart", "用 RenderDoc 重启游戏，可能丢失进度并更新手机组件", "destructive", "serial!:string package!:string confirm!:bool"),
	cmd("gpu-status", "RenderDoc 状态、进度和文件列表", "read", ""),
	cmd("gpu-capture", "触发下一帧，使用 gpu-status 检查回传", "device", ""),
	cmd("gpu-stop", "断开 RenderDoc 抓帧连接", "device", ""),
	cmd("rdc-history", "已保存的本地抓帧历史", "read", ""),
	cmd("rdc-copy", "将本地 RDC 原文件复制到剪贴板", "clipboard", "path!:path"),
	cmd("rdc-open", "打开 RDC 并返回绘制、纹理和回放会话 ID", "session", "path!:path"),
	cmd("rdc-event", "查看绘制详情，event 为 EID，默认最后一次绘制，texture 为字符串 ID", "read", "event:int texture:string images:bool"),
	cmd("rdc-pixel", "查询像素历史，坐标从左上角开始，GLES 默认比较颜色", "read", "event:int texture!:string x!:int y!:int offset:int observe:bool"),
	cmd("rdc-shader", "读取 Shader 信息，trace=true 时采集调试轨迹", "read", "event:int stage!:vertex|pixel|compute trace:bool x:int y:int vertex:int instance:int groupX:int groupY:int groupZ:int threadX:int threadY:int threadZ:int"),
	cmd("rdc-counters", "枚举本机回放计数器，传 ids 数组采集指定列", "read", "event:int ids:integers"),
	cmd("rdc-close", "释放 CLI 打开的回放", "session", ""),
	cmd("view", "在桌面端切换工作区，index 为从 0 开始的保留帧位置", "ui", "page!:overview|tracks|memory|unity|renderdoc|power|logs|adb|ios|files|devices index:int tab:hierarchy|timeline|left-heavy follow:bool"),
}

type Args map[string]any

func ReadOnlyCatalog() []Command {
	list := make([]Command, 0, len(Catalog))
	for _, c := range Catalog {
		if c.Effect == "read" {
			list = append(list, c)
		}
	}
	return list
}

func (a Args) str(k string) string { v, _ := a[k].(string); return v }
func (a Args) num(k string, fallback int) int {
	if v, ok := a[k].(int); ok {
		return v
	}
	return fallback
}
func (a Args) flag(k string) bool { v, _ := a[k].(bool); return v }
func Find(name string) (Command, bool) {
	for _, c := range Catalog {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}

func number(v any) (int, error) {
	n, err := strconv.ParseUint(fmt.Sprint(v), 10, 31)
	if err != nil {
		return 0, fmt.Errorf("需要 0–2147483647 的整数")
	}
	return int(n), nil
}

// Flag values arrive as strings, JSON clients can also pass native types.
func Normalize(c Command, input Args) (Args, error) {
	a := Args{}
	for k, v := range input {
		param, ok := c.Args[k]
		if !ok {
			return nil, fmt.Errorf("%s 不接受参数 %s", c.Name, k)
		}
		var err error
		switch param.Type {
		case "int":
			a[k], err = number(v)
		case "bool":
			switch fmt.Sprint(v) {
			case "true":
				a[k] = true
			case "false":
				a[k] = false
			default:
				err = fmt.Errorf("需要 true 或 false")
			}
		case "integers":
			var list []any
			switch x := v.(type) {
			case string:
				for _, s := range strings.Split(x, ",") {
					list = append(list, strings.TrimSpace(s))
				}
			case []any:
				list = x
			case []int:
				for _, n := range x {
					list = append(list, n)
				}
			}
			if len(list) == 0 || len(list) > 256 {
				return nil, fmt.Errorf("%s 需要 1–256 个计数器 ID", k)
			}
			ids := []int{}
			for _, item := range list {
				n, e := number(item)
				if e != nil {
					return nil, e
				}
				ids = append(ids, n)
			}
			a[k] = ids
		default:
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) {
				return nil, fmt.Errorf("%s 需要非空字符串", k)
			}
			if len(param.Choices) > 0 {
				valid := false
				for _, choice := range param.Choices {
					valid = valid || choice == s
				}
				if !valid {
					return nil, fmt.Errorf("%s 可选 %s", k, strings.Join(param.Choices, ", "))
				}
			}
			if param.Type == "path" {
				s, err = filepath.Abs(s)
			}
			a[k] = s
		}
		if err != nil {
			return nil, fmt.Errorf("%s 参数错误，%w", k, err)
		}
	}
	for k, p := range c.Args {
		if p.Required && a[k] == nil {
			return nil, fmt.Errorf("缺少参数 %s", k)
		}
	}
	if c.Effect == "destructive" && !a.flag("confirm") {
		return nil, fmt.Errorf("该操作需要 confirm=true")
	}
	return a, nil
}

type Request struct {
	ID      json.RawMessage `json:"id,omitempty"`
	Command string          `json:"command"`
	Args    Args            `json:"args,omitempty"`
}
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type Result struct {
	ID      json.RawMessage `json:"id,omitempty"`
	OK      bool            `json:"ok"`
	Command string          `json:"command,omitempty"`
	Data    any             `json:"data,omitempty"`
	Error   *Problem        `json:"error,omitempty"`
}

func Failure(r Request, code string, err error) Result {
	return Result{ID: r.ID, Command: r.Command, Error: &Problem{code, err.Error()}}
}
func Success(r Request, v any) Result { return Result{ID: r.ID, OK: true, Command: r.Command, Data: v} }
