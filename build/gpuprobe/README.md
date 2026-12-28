# Mali / PowerVR 采集程序

`main.cpp` 编译成一个 Android arm64 命令行程序，由 UnityPerf 临时推送到手机运行。命令和 CSV 格式与 UnityPerf 用到的 `sdpcli` 子集相同，因此三家 GPU 共用后面的采集、对齐和存档流程。

- Mali：[libGPUCounters](https://github.com/ARM-software/libGPUCounters) `438edc2`，MIT。
- PowerVR：[Native_SDK](https://github.com/powervr-graphics/Native_SDK) `eadb2b7` 的 `PVRScopeStats.h` 和 `lib/Android_arm64-v8a/libPVRScopeDeveloper.a`（SHA-256 `0255b0ea6816d4720e27ce8df63e35515fd80e29dfc12f5a7d89e5553a8231ef`），仓库许可为 MIT。
- 编译器：Android NDK r29。

两个库的许可文字编译在程序里，可用 `gpuprobe --licenses` 查看。

在 Git Bash 中构建，三个目录换成本机路径：

```sh
sh build/gpuprobe/build.sh D:/Tools/android-ndk-r29 D:/src/libGPUCounters D:/src/Native_SDK
```

结果写入 `internal/gpuprobe/gpuprobe.gz`。在后面加上输出路径和 `-DGPUPROBE_DEMO` 可以编出只产生模拟数值的测试版，用于在模拟器上检查流程，不能随软件发布。
