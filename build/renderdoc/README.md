# UnityPerf 原生 GPU 模块

Windows x64 构建通过 Go embed 嵌入 `internal/rdpack/assets/runtime.zip` 和 SHA-256 清单。普通 `wails3 build` 无需下载第三方包或安装 C++ 工具链。解压时使用版本和清单哈希隔离不同版本，逐文件检查并修复损坏的缓存。

## 组成与许可

- `native/main.cpp`、`native/replay.h`、`native/android.h` 使用 [RenderDoc 1.34 开源回放接口](https://github.com/baldurk/renderdoc/tree/v1.34/renderdoc/api/replay)，生成隔离的 `UnityPerfGPU.exe`。回放、设备控制和图形驱动调用由这个进程负责。
- 打包白名单保留官方原版 `renderdoc.dll`、用于崩溃处理的 `renderdoccmd.exe`、Android arm32 与 arm64 组件以及 MIT 许可证。Windows 需有兼容的显卡驱动和 Microsoft Visual C++ x64 运行库。ADB 沿用 UnityPerf 已有的系统配置。
- JSON 使用 [nlohmann/json 3.11.3](https://github.com/nlohmann/json/tree/v3.11.3) 单头文件。两个项目的许可文件均保留在运行包内。

## 重新生成

像素历史、Shader 轨迹和计数器分别在 `native/pixel_history.h`、`native/shader_debug.h` 和 `native/gpu_counters.h` 实现。它们通过同一回放进程的查询队列执行。将 `UNITYPERF_TEST_GPU_TOOLS` 设为带调试信息、最后一次绘制覆盖中心像素的测试帧路径，运行 `go test ./services -run TestAdvancedReplayLocal -count=1 -v` 可验证完整调用。对纯计算抓帧，可使用包含至少两个 X 方向线程组、每组至少三个线程的样本。

使用 VS 2022 x64 Developer PowerShell、Windows 10 SDK、Go 1.25。准备 [RenderDoc 1.34 源码](https://github.com/baldurk/renderdoc/archive/refs/tags/v1.34.tar.gz)、[官方 Windows x64 ZIP](https://renderdoc.org/stable/1.34/RenderDoc_1.34_64.zip) 和 [json.hpp](https://raw.githubusercontent.com/nlohmann/json/v3.11.3/single_include/nlohmann/json.hpp)。将头文件放在 `include/nlohmann/json.hpp`。从项目根目录运行下列命令，替换为对应的文件路径。

```powershell
./build/renderdoc/rebuild.ps1 -SourceRoot D:/deps/renderdoc-1.34 -ReleaseZip D:/deps/RenderDoc_1.34_64.zip -JsonInclude D:/deps/include
go test ./internal/rdpack ./services
wails3 build
```

脚本核验 ZIP 和 JSON 头文件摘要，从 DLL 的公开导出表构建导入库，编译上述原生进程，然后只提取白名单文件。源码修改后请同时提交运行包及清单。使用 `UNITYPERF_TEST_RDC_FILE` 指定可回放的本地抓帧运行 `go test ./services -run TestRenderDocReplayLocal -count=1 -v`。对含有可读网格和着色器的场景，可额外设置 `UNITYPERF_EXPECT_NATIVE=1` 验证高级数据。
