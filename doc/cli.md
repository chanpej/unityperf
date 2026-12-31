# UnityPerf 命令行与 AI 接入

适用于 Windows x64 和 Unity 2022。桌面程序与命令行可独立启动。先在解压目录打开 PowerShell，用内置 240 帧示例试跑。示例的第 151 帧对应下标 150。

```powershell
.\unityperf-cli.exe --example slowest --limit 3
.\unityperf-cli.exe --example hotspots --start 150 --end 150 --limit 8
.\unityperf-cli.exe --example stats
.\unityperf-cli.exe help connect
.\unityperf-cli.exe schema --pretty
```

## 连接桌面

打开同一套安装包里的 unityperf.exe，等主界面出现后执行下列命令。旧版桌面程序不支持新协议。只启动一个新版桌面实例时，使用 `--pid auto`。多开时从 `instances` 返回的 pid 中选择目标，替换 auto。连接只通过当前用户缓存目录下的本机套接字，不开 TCP 端口。

```powershell
.\unityperf-cli.exe instances
.\unityperf-cli.exe --pid auto status
.\unityperf-cli.exe --pid auto --read-only stats
```

在空会话运行下面的演示。已有录制时跳过 example，可直接对现有录制查找慢帧。

```powershell
$cli = '.\unityperf-cli.exe'
& $cli --pid auto example
$peaks = (& $cli --pid auto slowest --limit 1 | ConvertFrom-Json).data
if (!$peaks) { throw '没有可分析的数据' }
& $cli --pid auto view --page tracks --tab timeline --index $peaks[0].index
& $cli --pid auto view --page overview --index $peaks[0].index
& $cli --pid auto view --page overview --follow
```

`view` 成功代表切页请求已发给前端，界面异步刷新。切换工作区可能释放正在查看的 Unity 渲染帧。跟随最新帧用 `view --page overview --follow`，退出文件回放用 `live`。

## MCP

用标准输入输出接入。将路径改为解压后的绝对路径，配置下列只读示例即可让 AI 体验。客户端也可以把 `--example` 改为 `--file` 和实际录制路径。

```json
{
  "mcpServers": {
    "unityperf": {
      "command": "D:/UnityPerf/unityperf-cli.exe",
      "args": ["--example", "--read-only", "mcp"]
    }
  }
}
```

| args | 用法 |
|---|---|
| `["--pid","auto","--read-only","mcp"]` | 只读分析已打开的桌面会话，先启动桌面再连接 MCP |
| `["--pid","auto","mcp"]` | 控制桌面和设备。启动 MCP 时绑定 PID，若桌面重启需重新连接 |
| `["mcp"]` | 独立持续会话，无需桌面端。适合 CI 和独立设备采集 |

MCP 支持初始化、ping、工具发现和调用。桌面模式提供 70 个命令，独立模式提供 69 个，省略仅供桌面使用的 view。只读模式提供 35 个工具，限制该 CLI 进程发出的指令，仍允许读取日志、设备与文件信息。不要把它当作操作系统权限隔离。只给可信的本机客户端授权，把日志、文件里的文字当作数据处理。

## JSON Lines

适合脚本或不使用 MCP 的 AI。每行一条 UTF-8 JSON 请求，保持同一会话，回复带回 id。没有 --pid 时输入结束会释放连接和内存中的录制。使用 --pid 时桌面继续保留状态。

```powershell
@'
{"id":1,"command":"example"}
{"id":2,"command":"stats"}
{"id":3,"command":"slowest","args":{"limit":1}}
{"id":4,"command":"hotspots","args":{"start":150,"end":150,"limit":5}}
{"id":5,"command":"frame","args":{"index":150}}
'@ | .\unityperf-cli.exe stdio
```

单条请求上限约 1 MiB。除无参帮助外，单次命令返回 JSON，检查 ok 和 data。失败时读取 error.code 和 error.message。退出码 0 表示成功，1 表示操作失败，2 表示参数、只读或确认错误，3 表示通信或等待超时。流式模式每行独立判断，单条失败后仍会执行后续请求。桌面请求默认等待 330 秒，可用 --timeout 调整。超时后先检查状态，避免重复触发仍在运行的任务。

## Android 录制

运行 devices 获取已授权的 ADB 序列号。USB 和无线通道指向同一设备时会合并展示。手机游戏需为可调试的 Unity 2022 开发包。已有 Player 会话时用 --pid 复用。以下是独立会话请求顺序，请替换设备、包名和输出路径。

```jsonl
{"id":1,"command":"connect","args":{"serial":"YOUR_SERIAL","package":"com.example.game"}}
{"id":2,"command":"wait","args":{"frames":300,"seconds":45}}
{"id":3,"command":"pause"}
{"id":4,"command":"stats"}
{"id":5,"command":"export","args":{"path":"capture-01.upac","include":"frames"}}
{"id":6,"command":"disconnect"}
```

正式自动化建议逐条发送，检查每个响应后再继续。导出需要已有父目录，不会覆盖同名文件。索引 index、offset、start、end 都从保留窗口的 0 开始，end 包含在内。frameIndex 是原始帧号。长录制发生帧淘汰时，下标会移动，需要精确分析先暂停。图片默认不返回，按需加 --images，避免大块 Base64 占用模型上下文。

## 离线文件

拆分导出时，`--path` 指定已有目录，`--split` 为每种选中的可用数据生成单独的 UPAC。返回 `paths` 和共同的 `sessionId`，同名时自动追加序号。省略 `--include` 可导出全部可用轨道。MCP 和 JSON Lines 使用布尔参数 `"split":true`。单文件命令沿用显式文件名和已有文件拒绝覆盖的行为。

```powershell
.\unityperf-cli.exe --file .\sample.upac export --split --path . --include frames,snapshots,energy
```

```powershell
.\unityperf-cli.exe --file .\sample.upac stats
.\unityperf-cli.exe --file .\sample.upac timeline --index 150 --context
.\unityperf-cli.exe --rdc .\UnityPerfTriangle.rdc rdc-event
.\unityperf-cli.exe --rdc .\UnityPerfTriangle.rdc rdc-shader --stage pixel --x 128 --y 128 --trace
.\unityperf-cli.exe --rdc .\UnityPerfCompute.rdc rdc-shader --stage compute --groupX 1 --threadX 2 --trace
```

## 命令速查

| 领域 | 命令 |
|---|---|
| 发现与会话 | schema、status、devices、players、addresses、iphones、connect、connect-ios、connect-ip、listen、disconnect、adb-disconnect、wait、pause、resume、clear、live、deep-profile、call-stacks、view |
| 文件 | example、open、export-options、export |
| 帧与统计 | stats、frames、latest、slowest、frame、hierarchy、timeline、heavy、hotspots |
| 画面与内存 | screen-start、screen-stop、screens、memory-list、memory-detail、memory-progress、memory-open、snapshot、pss |
| 功耗 | energy-devices、iphone-processes、energy-start、energy-stop、energy-status、energy |
| GPU 硬件计数器 | gpu-counters-start、gpu-counters-stop、gpu-counters-status、gpu-counters |
| 日志 | player-logs、adb-logs、log-files、log-preview、log-copy、ios-logs、ios-reports、ios-preview、ios-copy |
| Unity 帧与 Android GPU | render-events、render-detail、gpu-target、gpu-attach、gpu-restart、gpu-status、gpu-capture、gpu-stop |
| 本地 RDC | rdc-history、rdc-copy、rdc-open、rdc-event、rdc-pixel、rdc-shader、rdc-counters、rdc-close |

- 会话操作请用 stdio、mcp 或 --pid。使用 help 加命令名查看必填参数或枚举。导出 UPAC 可指定 frames、screens、snapshots、pss、energy、logs，多个名称用英文逗号隔开。默认导出所有可用轨道，分享前请检查日志中的敏感信息。
- `export --path session.upac --include frames,logs` 保存帧和 Unity 日志。只导出日志用 `--include logs`。含日志的 UPAC v6 需要新版读取。用 `--file session.upac player-logs --limit 100` 读取，下一页传 `--after` 加末条 ID。用 `status` 查看 `logCount` 和 `logsDropped`。实时查询保留最近 500 条，回放查询覆盖整条已保存的日志轨道。
- `history=true` 表示连接前的历史消息。`receivedAt` 和可选的 `deviceAt` 分别是主机接收与设备记录的 Unix 毫秒时间。`lastFrameIndex` 是接收时最近解码的 Player 帧号，按 `clockEpoch` 区分时钟段，仅供参考。
- Android 的能耗目标填无线 ADB 地址，拔线后观察整机功率。iPhone 使用 USB，target 填 PID 字符串、包名或进程名，显示能耗评分。iOS 日志和能耗功能需 Apple 驱动、配对以及 pymobiledevice3。
- render-detail 的 limit 为从 1 开始的渲染事件位置，完成后自动释放。gpu-attach 只连接已启用 RenderDoc 的进程。等待 gpu-status 的 phase 为 ready 再 gpu-capture，回传完成后 gpu-stop。
- RDC 纹理 ID 保留字符串，避免丢失精度。RDC EID、Unity 帧号、保留下标为不同字段。CLI 的 RDC 回放与图形界面的回放相互独立，同一个 PID 下的 CLI 客户端共享回放。OpenGL ES 默认使用颜色对比，1.34 后端不支持 GLES Shader 单步。GPU 计数器衡量电脑回放。
- clear、gpu-restart 必须传 --confirm 或 JSON 布尔字段 confirm。替换现有录制的 open、connect、connect-ios、connect-ip 和 listen 也需要确认。重启游戏可能丢失进度并更新手机端组件。复制文件会改动 Windows 剪贴板。不要自动给每条请求添加确认参数。
- 原 capturectl PID status|arm|scene|finish 命令保留原行为。Windows x64 原生构建运行 wails3 build 即可生成两个可执行文件。
