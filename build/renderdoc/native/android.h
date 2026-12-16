#pragma once

#include <chrono>
#include <filesystem>
#include <memory>
#include <stdexcept>
#include <string>
#include <thread>

namespace upa_android {
using namespace std::chrono_literals;

struct Shutdown {
    void operator()(ITargetControl *control) const { control->Shutdown(); }
    void operator()(ICaptureFile *capture) const { capture->Shutdown(); }
    void operator()(IRemoteServer *server) const {
        server->ShutdownConnection();
        // RenderDoc 1.34 resets Android capture settings on a background worker.
        std::this_thread::sleep_for(1s);
    }
};

using Control = std::unique_ptr<ITargetControl, Shutdown>;

inline Control connectTarget(const rdcstr &url, uint32_t ident, const std::string &packageID) {
    for (int attempt = 0; attempt < 10; ++attempt) {
        if (stopping())
            return {};
        // ExecuteAndInject briefly owns the slot as testConnection. Never force
        // another controller off the target, including when attaching.
        Control control(RENDERDOC_CreateTargetControl(url, ident, "UnityPerf", false));
        if (control) {
            const rdcstr owner = control->GetBusyClient();
            if (control->Connected() && owner.empty()) {
                if (control->GetTarget() != packageID.c_str())
                    throw std::runtime_error("RenderDoc 目标与所选包名不符，已取消连接");
                return control;
            }
            if (!owner.empty() && owner != "testConnection")
                throw std::runtime_error("抓帧目标正由其他 RenderDoc 客户端控制");
            control.reset();
        }
        std::this_thread::sleep_for(400ms);
    }
    throw std::runtime_error("未连接到 RenderDoc 目标，请使用「重启游戏并连接」");
}

// Match the component names validated by the Go service. The launch string
// must contain exactly one separator, supplied here rather than by the caller.
inline bool validComponent(const std::string &name, bool activity) {
    bool first = true, dotted = false;
    for (char c : name) {
        if (c == '.' && !first) {
            dotted = first = true;
            continue;
        }
        if (!((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
              (c == '_' && (activity || !first)) || (!first && c >= '0' && c <= '9')))
            return false;
        first = false;
    }
    return dotted && !first;
}

class Session {
    json state = {{"api", ""}, {"version", RENDERDOC_GetVersionString()}, {"captures", json::array()}};

    void saveCapture(const fs::path &partial, uint32_t frame, uint64_t expected) {
        std::error_code error;
        const auto actual = fs::file_size(partial, error);
        if (error || !actual || (expected && actual != expected))
            throw std::runtime_error("抓帧文件回传不完整，请检查设备连接和磁盘空间");

        std::unique_ptr<ICaptureFile, Shutdown> capture(RENDERDOC_OpenCaptureFile());
        if (!capture)
            throw std::runtime_error("无法创建 RenderDoc 文件读取器");
        check(capture->OpenFile(partial.u8string().c_str(), "", nullptr), "无法验证抓帧文件");
        const std::string driver = capture->DriverName().c_str();
        capture.reset(); // Windows must release the file before renaming it.

        auto &captures = state["captures"];
        const auto name = "frame-" + std::to_string(frame) + "-" +
                          std::to_string(captures.size() + 1) + ".rdc";
        fs::rename(partial, partial.parent_path() / name, error);
        if (error)
            throw std::runtime_error("无法保存抓帧文件，请检查目录权限和磁盘空间");
        captures.push_back({{"name", name}, {"frame", frame}, {"size", actual}, {"api", driver}});
    }

    void captureLoop(ITargetControl &control, const fs::path &output) {
        using Type = TargetControlMessageType;
        using Clock = std::chrono::steady_clock;
        const fs::path trigger = fs::u8path(jobPath("trigger"));
        const fs::path partial = output / "copy.rdc.part";
        auto deadline = Clock::now() + 90s;
        uint32_t captureID = 0, frame = 0;
        uint64_t expected = 0;
        report("waiting");
        while (!stopping()) {
            const auto msg = control.ReceiveMessage(nullptr);
            if (msg.type == Type::Disconnected || !control.Connected())
                throw std::runtime_error("游戏已退出或 RenderDoc 连接中断");
            if (msg.type == Type::RegisterAPI && msg.apiUse.presenting) {
                if (!msg.apiUse.supported)
                    throw std::runtime_error(std::string(msg.apiUse.name.c_str()) +
                                             " 不支持抓帧：" + msg.apiUse.supportMessage.c_str());
                state["api"] = msg.apiUse.name.c_str();
            } else if (msg.type == Type::Noop && state["phase"] == "waiting" && state["api"] != "") {
                // Attaching can replay old NewCapture notifications. Drain them
                // before accepting the first user-triggered frame.
                report("ready");
            } else if (msg.type == Type::NewCapture && state["phase"] == "capturing") {
                captureID = msg.newCapture.captureId;
                frame = msg.newCapture.frameNumber;
                expected = msg.newCapture.byteSize;
                report("copying");
                control.CopyCapture(captureID, partial.u8string().c_str());
            } else if (msg.type == Type::CaptureCopied && state["phase"] == "copying" &&
                       msg.newCapture.captureId == captureID) {
                saveCapture(partial, frame, expected);
                // Release only the matching remote capture after its verified
                // local copy has been closed, renamed and added to this session.
                control.DeleteCapture(captureID);
                report("ready");
            }
            if (state["phase"] == "ready" && fs::exists(trigger) && !stopping()) {
                // Acknowledge the trigger before removing it so the Go monitor
                // never sees a spurious ready state between two captures.
                report("capturing");
                if (!fs::remove(trigger))
                    throw std::runtime_error("抓帧请求已失效");
                control.TriggerCapture(1);
                deadline = Clock::now() + 120s;
            }
            if (state["phase"] != "ready" && Clock::now() > deadline)
                throw std::runtime_error("等待游戏绘制或回传超时，请确认游戏在前台并检查 ADB 连接");
            std::this_thread::sleep_for(15ms);
        }
    }

public:
    void report(const std::string &phase, const std::string &message = {}) {
        state["phase"] = phase;
        state["message"] = message;
        publish("state.json", state);
    }

    void run() {
        const json request = readJob("request.json");
        report("connecting");
        const auto serial = request.at("serial").get<std::string>();
        const auto packageID = request.at("packageId").get<std::string>();
        const auto output = fs::u8path(request.at("output").get<std::string>());
        const bool attach = request.at("attach").get<bool>();
        if (!validComponent(packageID, false))
            throw std::runtime_error("请输入完整的 Android 应用包名");
        if (!output.is_absolute() || !fs::is_directory(output))
            throw std::runtime_error("无效的抓帧输出目录");

        IDeviceProtocolController *adb = RENDERDOC_GetDeviceProtocolController("adb");
        if (!adb)
            throw std::runtime_error("RenderDoc 缺少 Android 支持组件");
        const rdcstr device(serial.c_str(), serial.size());
        const rdcstr url = ("adb://" + serial).c_str();
        for (int attempt = 0; attempt < 4; ++attempt) {
            if (stopping())
                return;
            if (!device.empty() && adb->GetDevices().contains(device))
                break;
            if (attempt == 3)
                throw std::runtime_error("RenderDoc 未找到所选的 ADB 设备，请刷新后重试");
            std::this_thread::sleep_for(1s);
        }
        if (stopping())
            return;

        if (attach) {
            // Do not start the server or relaunch the application on any
            // failure along this path.
            const auto ident = RENDERDOC_EnumerateRemoteTargets(url, 0);
            if (!ident)
                throw std::runtime_error("未发现已启用 RenderDoc 的游戏，请使用「重启游戏并连接」");
            if (auto control = connectTarget(url, ident, packageID))
                captureLoop(*control, output);
            return;
        }

        const auto activity = request.at("activity").get<std::string>();
        if (!validComponent(activity, true))
            throw std::runtime_error("未找到可用于抓帧的启动 Activity");
        const auto existing = RENDERDOC_CheckRemoteServerConnection(url);
        if (existing.code == ResultCode::NetworkRemoteBusy)
            throw std::runtime_error("手机端 RenderDoc 已被占用，请先结束其他抓帧会话");
        if (stopping())
            return;
        if (!existing.OK())
            check(adb->StartRemoteServer(url), "手机端 RenderDoc 启动失败");
        if (stopping())
            return;
        IRemoteServer *remote = nullptr;
        const auto status = RENDERDOC_CreateRemoteServerConnection(url, &remote);
        std::unique_ptr<IRemoteServer, Shutdown> server(remote);
        check(status, "无法连接手机端 RenderDoc");
        if (!server)
            throw std::runtime_error("无法连接手机端 RenderDoc");
        if (stopping())
            return;

        report("launching");
        CaptureOptions options{};
        RENDERDOC_GetDefaultCaptureOptions(&options);
        const auto app = packageID + "/" + activity;
        const auto result = server->ExecuteAndInject(app.c_str(), "", "", {}, options);
        check(result.result, "RenderDoc 无法启动目标应用");
        if (stopping())
            return;
        if (!result.ident)
            throw std::runtime_error("游戏未返回有效的 RenderDoc 连接");
        if (auto control = connectTarget(url, result.ident, packageID))
            captureLoop(*control, output);
    }
};
} // namespace upa_android

inline void runAndroid() {
    upa_android::Session session;
    try {
        session.run();
        session.report("stopped");
    } catch (const std::exception &error) {
        session.report("error", error.what());
    } catch (...) {
        session.report("error", "RenderDoc 抓帧发生未知错误");
    }
}
