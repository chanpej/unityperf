# unityperf · Unity 2022 真机性能分析

## AI 与命令行

Windows 原生构建同时产出 `bin/unityperf.exe` 和 `bin/unityperf-cli.exe`。用 `unityperf-cli --example slowest --limit 3` 快速体验，或运行 `unityperf-cli --pid auto --read-only stats` 读取唯一一个新版桌面实例。支持独立进程、JSON Lines 和 MCP 标准输入输出。详见 [命令行与 AI 接入指南](doc/cli.md)。

## Android GPU 抓帧

「帧调试 → Unity」保留原有的 Player 渲染事件调试。「帧调试 → RenderDoc」使用 UnityPerf 自绘界面和内置的 RenderDoc 1.34 回放核心。Windows x64 版无需另装 RenderDoc、Qt 或 Python，首次使用在 `%LOCALAPPDATA%\UnityPerf\Runtime` 展开并校验运行组件。真机抓帧需要 ADB、Android 6.0 以上和兼容的图形驱动。

1. 选择已授权的 Android 设备，读取前台游戏，或填写包名后点「检测」。仅检测目标时不会启动游戏。
2. 普通可调试开发包先在「设备连接」断开 Unity 或停止小游戏监听，再点「重启游戏并连接」。确认前保存游戏进度。RenderDoc 可能安装或更新手机端组件并调整 GPU 调试设置。若游戏已经启用 RenderDoc，点「连接已有进程」可直接连接，失败时不会自动重启。
3. 进入目标场景，等到「可抓帧」再点「抓取一帧」。同一次连接可以多次抓帧。底栏单独显示 Unity Profiler 的状态，切换页面不会断开 RenderDoc。完成后点「断开」，游戏进程会继续运行。
4. 抓帧记录包含当前会话和历史文件，保存在 `%USERPROFILE%\Documents\UnityPerf\RenderDoc`，文件夹图标可定位原件。RenderDoc 帧号和 Unity Profiler 帧号各自独立。

### 在 UnityPerf 内查看和复制 .rdc

- 点击「查看」或「打开本地 .rdc」离线回放。切换「高级分析」时保留选中的事件，也可以从抓帧记录直接打开高级分析。
- 左侧可筛选事件、折叠标记和逐条步进。可在资源列表选择纹理并放大检查。部分大纹理取较小的 mip，单次预览最多约 1678 万像素。
- 网格显示第一实例、第一视图的顶点着色器输出，最多读取 3072 个索引位置。管线页在有数据时展示着色器源码或反汇编。Python 控制台和远程回放需单独使用兼容的工具。
- 点「复制文件」或勾选多条记录后点「复制选中」。查看器内可点「复制原文件」。在支持文件粘贴的聊天窗口按 Ctrl+V 即可粘贴，粘贴完成前请保留原文件。抓帧可能含画面及应用资源，发送前请核对内容。

### 高级分析中的像素、Shader 和 GPU 计数器

1. 在「纹理」中点选图像，或在「像素历史」输入坐标，点击「查询像素历史」。坐标从左上角开始，检查 mip 0、切片 0、采样 0。可用时显示片元测试、写入前后值及着色器输出，点「调试」可带着坐标跳转到该绘制。部分 OpenGL ES 回放的片元测试可能误报剔除，颜色纹理默认用「对比颜色」逐次读取实际 RGBA。颜色相同的写入不会显示，此模式也无法判断失败原因。
2. 在「Shader 调试」选择顶点、片元或计算调用，按「开始调试」查看轨迹，用上一步、下一步或滑块查看指令、源码行、调用栈和变量变化。单次最多保留 8192 步和约 4 MiB 的轨迹，耗时较长时会截断并提示。支持范围取决于 API、着色器和调试信息。RenderDoc 1.34 不支持 OpenGL ES 单步，此时仍可查看可用源码、输入签名及常量。
3. 在「GPU 计数器」勾选所需项目，点击「采集计数器」。按列排序、筛选或点击事件进行定位。可用项目由驱动提供，缺失值显示为横线。结果衡量电脑 GPU 对抓帧的本地回放，不能用于判断手机 GPU 的实际耗时。

## iOS 日志与崩溃报告

「日志 → iOS 日志」通过 USB 直读一台已信任的 iPhone，不占用 Unity Player 连接。Windows 需 Apple 移动设备驱动和服务。复用 iPhone 能耗模块的 Python 环境，或安装 `pymobiledevice3==11.74.0` 后将 `UNITYPERF_IOS_PYTHON` 指向对应的 `python.exe`。如果 Windows 能看到手机但仍提示无设备，解锁手机并重新插入数据线，确认信任后点击「重新连接」。

- 「实时日志」显示最近 5000 条设备输出。可按进程名、PID、关键词或 Unity、微信、错误、崩溃与内存分类筛选。点击一行暂停查看，支持复制及导出筛选结果。切离实时页停止读取。清空只影响当前视图。
- 「崩溃报告」按文件名日期列出设备可访问的报告，包括 JetsamEvent。可查看异常、终止原因、崩溃线程、已有符号或模块偏移及原文。当前不解析 dSYM。iOS 的隐私遮罩和应用沙盒限制仍然适用。
- 可离线打开本机 .ips、.crash 等报告。预览和复制文本最多取开头 2 MiB。手机上的报告可点「复制原文件」后在聊天窗口按 Ctrl+V 粘贴，单份上限 128 MiB。原文件留在手机上，电脑副本使用下方日志文件的清理策略。发送前请核对个人信息。

## 日志文件

打开「日志 → 日志文件」，选择已授权的 Android 设备。文件浏览只需 ADB，不占用 Unity Profiler 连接。

- 「微信小程序」汇总微信各账号的 `wxanewfiles/*/miniprogramLog`。「微信 XLOG」读取微信本地 `MicroMsg/xlog`。二进制 XLOG 保留原样，不在工具内解码。
- 「App 日志」可填写包名，或点「前台 App」自动定位游戏的 `files/log` 等常用目录。选择「自定义目录」可打开 ADB 有权读取的 `/sdcard`、`/storage/emulated/0` 和 `/data/local/tmp` 下的文件夹。
- 单击文件名可预览 UTF-8 文本末尾 64 KiB。点「复制文件」或勾选多项点「复制选中」，等待成功提示，在支持文件粘贴的聊天窗口按 Ctrl+V。工具不会自动发送文件。也可点「从电脑选文件」直接复制本地文件。
- 手机原件保留。Windows 临时副本存放在 `%LOCALAPPDATA%\unityperf\log-copies`，下一次从手机复制时清理超过 24 小时的临时目录。复制后可点「打开所在位置」另存文件。发送前请自行核对日志中的敏感信息。

## 组合或拆分导出 UPAC

打开「保存 UPAC」，勾选性能帧、内存快照、安卓 PSS、功耗、游戏截图或 Unity 日志。默认「组合导出」保存一份文件。「独立导出」只选一次目标文件夹，每类数据各存一份。下次打开记住上次的导出方式。

在「文件预览」直接修改名称，独立导出时可逐项命名。`.upac` 后缀自动保留。切换方式或重新勾选数据后，本次编辑的名称会保留。点击名称右侧的还原按钮即可恢复自动命名。

同批文件共用本地时间戳，例如 `内存+功耗+性能帧-2026-12-17-153026.upac`。桌面端遇到重名会自动追加序号。内存缩略图随对应的内存快照或 PSS 保存，独立的画面轨道才会生成截图文件。拆分文件共享录制的 `sessionId`，供离线分析识别来源。带有此标识的录制重新导出后保留原标识。

## 随录制保存 Unity 日志

「保存 UPAC」在录到日志时默认勾选「Unity 日志」。可与性能帧、截图、内存快照、PSS 和能耗一起导出，也可只选日志。日志可能包含账号、路径、密钥等敏感信息，分享前请检查内容。取消勾选后沿用原来的存档格式。含日志的文件使用 UPAC v6，需要新版 UnityPerf 或配套离线 Skill。

重新打开后进入「日志 → Unity 日志」搜索、分页查看调用栈或导出 TXT。「历史」表示安卓连接前已有的输出，≈# 表示主机收到消息时最近解码的 Player 帧号。网络和缓冲会带来延迟，定位时还需核对前后帧。仅保存 Unity 日志，不收集其他标签的系统日志、微信文件或 iOS 崩溃报告。

实时页面显示最近 500 条。存档按接收顺序最多保留 20,000 条、16 MiB 日志正文，超限时显示丢弃数。暂停录制期间的消息只在实时页显示。暂停刷新、搜索和筛选不改变存档范围。实时页清空日志会同时移除当前录制中截至该位置的记录。

## 当前工作区

- 暂停时冻结录制和能耗，重连保留暂停状态。清空后在原连接继续采集，或暂停期间收到数据再续录时，使用 UPAC 保存已记录的帧、调用树与可用时间线。导出 Unity `.data` 需要连续原始流，建议新建一次连接后录制。
- 含能耗且未含日志的存档使用 UPAC v5，随附离线工具可读取。单独采集的内存缩略图可在导出时取消勾选。USB 和 Wi-Fi 同时连接同一手机时按硬件序列号合并显示。
- Deep Profile 需要 Unity 2022 Development Build 开启 Deep Profiling Support，未报告支持的 Player 会禁用开关。分配调用栈可以独立开关。
- 安卓画面轨道优先使用手机的 H.264 硬件编码，长边最多 640 像素，每秒约 8 张。手机仍需额外合成并编码一份画面，精确测量性能时请关闭画面采集。硬件编码不可用时改用未压缩画面（兼容模式）或逐张截图，之后会自动重试。实际采集方式显示在「画面」面板。
- 截图保留约 30 分钟。录制更久时均匀抽稀，开头的画面不会丢失。超过 1440 张截图的存档，v0.2.7 及更早版本无法打开。
- 打开含截图的录制时，多轨页默认显示缩略图，显示开关会被记住。选中帧画面停靠在图例上方，点击可放大。
- 连接设备后，顶栏显示「断开连接」。正在连接或等待游戏恢复时，同一位置可以取消连接或停止重连。已录数据会保留。新建连接会清空当前录制，有未保存的数据时会先提醒。
- 截图和功耗使用的无线 ADB 可在「设备连接 → 在线 ADB 设备」单独断开，USB 连接不受影响。已配对的无线调试设备可能会被 adb 自动重新连接，要彻底断开请在手机上关闭无线调试。
- GPU Usage 和 Rendering 的纵轴默认跟随数据，仍可拖动调整，双击恢复自动。
- H.264 解码使用 Windows 自带组件。Windows N 版需安装「媒体功能包」，否则使用兼容模式。

## v0.2.7

- 修复录制较长时保存失败并提示 `decoded frame data exceeds size limit` 的问题。已解码帧的 UPAC 不再有 2 GiB 总量上限，一次录制始终保存为一个文件。
- 打开这类存档时只载入帧摘要，调用树和时间线按需从文件读取。回放期间移动或删除原文件不影响读取，但不要改写其内容，也不要拔出所在磁盘。总量超过 2 GiB 的存档需要本版本或更新版本。
- 新增 iPhone 与安卓能耗、RenderDoc 抓帧与高级分析、iOS 日志与崩溃报告、日志文件浏览、Unity 日志存档、UPAC 组合或拆分导出，以及命令行与 AI 接入。
- 离线分析 Skill 改用 ZIP 分发。

## v0.2.6

- 修复小游戏等待连接期间清空后，帧可见却无法导出的问题。
- 原始流缺失时支持将保留帧、调用树及可用线程时间线保存为 UPAC v4，并支持重新加载和离线分析。v4 文件需要本版本或更新版本，恢复范围见存档 notes。
- Memory Profiler Capture 展示采集阶段、耗时及已接收 MiB。


**本项目改编自 librashuai 的 UnityPerfAgent。** 原项目提供了独立桌面 Profiler、Unity Player 通信与性能分析的基础。本仓库沿用其 Git 历史，侧重 Android 真机录制、团结微信小游戏接入，以及把一次采样保存为 `.upac`，交给同事或分析 Skill 离线复查。感谢上游作者和贡献者。[原项目 UnityPerfAgent](https://github.com/librashuai/UnityPerfAgent) · [本项目与上游的共同提交](https://github.com/librashuai/UnityPerfAgent/commit/8d60c534a7e558025c0512820203dd735bf920fd)

## 五分钟录一次真机卡顿

1. 在 Windows x64 电脑上打开 [unityperf.exe](bin/unityperf.exe)。准备 Android SDK Platform-Tools，确认终端能运行 `adb devices -l`。
2. 在手机上启动 **Unity 2022 Development Build**，保持游戏在前台。项目的 Android 测试版本为 Unity `2022.3.47f1`。使用 USB 时，开启 USB 调试并授权这台电脑。
3. 在 unityperf 输入游戏的 Android 包名，点击 **USB 连接**。也可以将电脑和手机接入可互通的局域网，输入手机 IP 后点击 **IP 直连**。直连依赖 Player 开放 Profiler 端口。
4. 在录制期间复现卡顿，然后暂停。在 CPU Usage 图上选中慢帧，打开 **Timeline** 查看主线程、渲染线程和工作线程的时间关系。点击采样块查看完整调用路径、自身耗时和总耗时。
5. 从 **文件** 菜单将录制保存为 `.upac`。重新打开后可继续选帧，也可以将录制交给 [UPAC 离线分析 Skill](skills/upac-performance-analysis/SKILL.md)，按同一口径比较优化前后的帧耗时。

## 可以从录制里看到什么

| 问题 | 查看位置 |
| --- | --- |
| 哪一帧超出预算，时间花在哪个方法？ | CPU Usage → Timeline / Hierarchy。结合调用次数与自身耗时区分高频调用和单次尖峰。 |
| 卡顿时是否发生了 GC 或内存增长？ | 对照同帧的 GC 分配、GC 耗时、已用和预留内存。计数器覆盖取决于 Player 实际上报的数据。 |
| 画面复杂度是否同时变化？ | Rendering 提供 Draw Calls、SetPass、Batches、三角形和顶点计数。支持 ADB 截图时，可开启画面轨道查看慢帧附近的画面及估算时间差。 |
| 两次修改能否离线复查？ | 保留原始 `.upac`，记录设备、场景、画质和目标 FPS。Skill 可按帧窗口提取调用树，并比较 P50、P95、P99 和超预算帧数。 |

## 团结微信小游戏

在基于 Unity 2022 的团结引擎中构建 Development Build，启用 **Autoconnect Profiler**，目标填采集电脑的局域网 IP，端口填 `37100`。启动 unityperf 后确认工具栏处于监听状态，再进入小游戏。已验证的团结版本为 `2022.3.62t13`。连接后可打开 **Unity 日志** 对照游戏事件。

### 团结 Connect App 走局域网

1. 在电脑上选择「小程序」。Connect App 默认允许自动连接。若之前指定过手机 IP，清空并点「应用」即可恢复自动连接；指定地址可将 Connect App 的连接限制为该手机。
2. 开启小游戏监听。在手机的 Connect App 中，将 Profiler 目标设为**电脑的局域网 IP**，端口填 `37100`，然后重新进入小游戏。
3. 电脑显示 `Autoconnected Player` 且帧数持续增加，即可录制。性能帧和小游戏内存快照可直接通过局域网采集。手机截图和前台进程 PSS 仍使用 ADB。

## 检查更新

Windows x64 桌面版从 v0.2.0 开始提供「检查更新」。点击后会读取本仓库 `main/update.json`，比较版本号；有新版时从对应 `vX.Y.Z` 标签下载 `bin/unityperf.exe`，校验 SHA-256 后替换本地程序。可先完成当前录制，再关闭并重新打开程序使用新版。更新需要当前用户对 EXE 所在目录具有写权限。

## 录制格式

- **`.upac`** 是日常保存和交换的格式，保留 Player 握手信息、原始 Profiler 数据分块和可选截图轨道，供后续解码回放。
- **`.data`** 用于在 Unity Editor Profiler 中复查。从「文件 → 导出 Unity .data」选择兼容的 Unity 或团结 2022 Editor，工具会启动 Editor 保存并验证结果。该流程需要单个 Player 会话的原始录制，帧数受 Editor 历史窗口限制。
- **`.uppc`** 用于协议对照。开发者可以用 [profilerproxy](cmd/profilerproxy) 转发 Editor 和 Player 之间的通信，保存同一会话的原始 PD3U 数据，与 Editor 导出的 `.data` 比较。

## 从源码构建

桌面后端使用 Go 1.25 和 Wails v3，前端使用 React、TypeScript 和 Vite。Windows 构建需要 Go、Node.js、npm 和 Wails CLI。以下命令从仓库根目录运行。

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.8
wails3 build
```

生成文件为 `bin/unityperf.exe`。Windows x64 版默认使用仓库内的精简 GPU 组件包。如需修改 C++ 回放或抓帧实现，参见 [原生组件构建说明](build/renderdoc/README.md)。开发时可用 `wails3 dev`。运行回归测试：

```powershell
go test ./...
npm --prefix frontend ci
npm --prefix frontend test
```

采集与解码实现位于 [internal/unityprofiler](internal/unityprofiler)，存档读写位于 [internal/upac](internal/upac)，桌面服务和界面分别位于 [services](services) 和 [frontend](frontend)。
