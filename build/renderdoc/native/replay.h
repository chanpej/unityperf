#pragma once

#include <algorithm>
#include <chrono>
#include <cstring>
#include <map>
#include <memory>
#include <sstream>
#include <thread>
#include <utility>
#include <vector>

// RenderDoc ships PipeState's implementation and the public enum labels
// as single-translation-unit includes. Supply the integer formatter they use.
template <> inline rdcstr DoStringise(const uint32_t &n)
{
    return rdcstr(std::to_string(n).c_str());
}
#include "renderdoc_tostr.inl"
#include "pipestate.inl"

namespace rdc_replay {

inline std::string idString(ResourceId id)
{
    // RenderDoc 1.34 stores an opaque uint64. Never round-trip it as a JS number.
    uint64_t bits = 0;
    static_assert(sizeof(id) == sizeof(bits), "Unexpected RenderDoc ResourceId ABI");
    std::memcpy(&bits, &id, sizeof(bits));
    return std::to_string(bits);
}

template <typename T> std::string label(T value)
{
    return ToStr(value).c_str();
}

inline std::string kind(ActionFlags flags)
{
    if (flags & ActionFlags::Drawcall) return "draw";
    if (flags & ActionFlags::Dispatch) return "dispatch";
    if (flags & ActionFlags::Clear) return "clear";
    if (flags & ActionFlags::Copy) return "copy";
    if (flags & ActionFlags::Resolve) return "resolve";
    if (flags & ActionFlags::Present) return "present";
    if (flags & (ActionFlags::PushMarker | ActionFlags::SetMarker | ActionFlags::PopMarker))
        return "marker";
    return "other";
}

inline json row(const std::string &name, const std::string &value)
{
    return {{"name", name}, {"value", value}};
}

inline void group(json &groups, const char *name, json rows)
{
    if (!rows.empty())
        groups.push_back({{"name", name}, {"rows", std::move(rows)}});
}

inline void savePreview(IReplayController *ctrl, const TextureDescription &tex)
{
    TextureSave save;
    save.resourceId = tex.resourceId;
    save.destType = FileType::PNG;
    save.alpha = AlphaMapping::Discard;
    save.slice.sliceIndex = 0;
    save.mip = 0;
    uint32_t width = tex.width, height = tex.height;
    while ((width > 2048 || height > 2048) && uint32_t(save.mip + 1) < tex.mips)
    {
        width = width > 1 ? width / 2 : 1;
        height = height > 1 ? height / 2 : 1;
        ++save.mip;
    }
    if (uint64_t(width) * height > 16777216)
        throw std::runtime_error("纹理过大，无法生成预览");
    if (tex.creationFlags & TextureCategory::DepthTarget)
        save.channelExtract = 0;
    const auto name = jobPath("texture.png");
    const auto file = fs::u8path(name);
    fs::remove(file);
    check(ctrl->SaveTexture(save, name.c_str()), "无法导出纹理");
    if (!fs::is_regular_file(file) || fs::file_size(file) == 0)
        throw std::runtime_error("未生成纹理预览");
}

class Replay
{
    IReplayController *ctrl;
    std::map<ResourceId, std::string> names;
    std::map<std::string, const TextureDescription *> textures;
    std::map<uint32_t, const ActionDescription *> events;
    uint32_t defaultEvent = 0;
    const ActionDescription *current = nullptr;

    std::string resource(ResourceId id) const
    {
        auto it = names.find(id);
        return it == names.end() ? "Resource " + idString(id) : it->second;
    }

    void targets(const ActionDescription &a, const PipeState &pipe, json &reply) const
    {
        auto &outputs = reply["outputs"];
        json rows = json::array();
        auto add = [&](const std::string &name, ResourceId id) {
            if (id == ResourceId::Null()) return;
            auto key = idString(id);
            auto it = textures.find(key);
            if (it == textures.end() || std::find(outputs.begin(), outputs.end(), key) != outputs.end())
                return;
            const auto &t = *it->second;
            outputs.push_back(key);
            rows.push_back(row(name, resource(id) + " · " + std::to_string(t.width) + " × " +
                               std::to_string(t.height) + " · " + t.format.Name().c_str()));
        };
        add("目标", a.copyDestination);
        for (size_t i = 0; i < a.outputs.size(); ++i)
            add("颜色 " + std::to_string(i), a.outputs[i]);
        if (outputs.empty() && (a.flags & ActionFlags::Drawcall))
        {
            size_t i = 0;
            for (const auto &target : pipe.GetOutputTargets())
                add("颜色 " + std::to_string(i++), target.resource);
        }
        add("深度", a.depthOut);
        if (a.flags & ActionFlags::Drawcall)
            add("深度", pipe.GetDepthTarget().resource);
        group(reply["groups"], "渲染输出", std::move(rows));
    }

    void shader(json &groups, const PipeState &pipe, ShaderStage stage, const char *title) const
    {
        const auto id = pipe.GetShader(stage);
        if (id == ResourceId::Null()) return;
        const auto entry = pipe.GetShaderEntryPoint(stage);
        json rows = json::array({row("着色器", resource(id)),
                                row("入口", entry.empty() ? "—" : entry.c_str())});
        if (const auto *ref = pipe.GetShaderReflection(stage))
        {
            rows.push_back(row("编码", label(ref->encoding)));
            rows.push_back(row("输入 / 输出", std::to_string(ref->inputSignature.size()) + " / " +
                               std::to_string(ref->outputSignature.size())));
            auto bindings = [&](const auto &used, const auto &declared, const char *fallback) {
                for (const auto &item : used)
                {
                    const auto res = item.descriptor.resource;
                    if (res == ResourceId::Null()) continue;
                    size_t i = item.access.index;
                    const char *name = i < declared.size() && !declared[i].name.empty()
                                         ? declared[i].name.c_str() : fallback;
                    rows.push_back(row(name, resource(res)));
                }
            };
            bindings(pipe.GetConstantBlocks(stage, true), ref->constantBlocks, "常量缓冲区");
            bindings(pipe.GetReadOnlyResources(stage, true), ref->readOnlyResources, "只读资源");
            bindings(pipe.GetReadWriteResources(stage, true), ref->readWriteResources, "读写资源");
        }
        group(groups, title, std::move(rows));
    }

    void raster(json &groups, const PipeState &pipe) const
    {
        auto view = pipe.GetViewport(0);
        std::ostringstream size;
        size << view.width << " × " << view.height << " @ " << view.x << ", " << view.y;
        json rows = json::array({row("视口", size.str())});
        auto state = [&](const auto &raster, CompareFunction depth, bool test, bool write) {
            rows.push_back(row("剔除", label(raster.cullMode)));
            rows.push_back(row("正面", raster.frontCCW ? "逆时针" : "顺时针"));
            rows.push_back(row("深度测试", test ? label(depth) : "关闭"));
            rows.push_back(row("深度写入", write ? "开启" : "关闭"));
        };
        if (auto gl = ctrl->GetGLPipelineState())
        {
            const auto &d = gl->depthState;
            state(gl->rasterizer.state, d.depthFunction, d.depthEnable, d.depthWrites);
        }
        else if (auto vk = ctrl->GetVulkanPipelineState())
        {
            const auto &d = vk->depthStencil;
            state(vk->rasterizer, d.depthFunction, d.depthTestEnable, d.depthWriteEnable);
        }
        const auto blends = pipe.GetColorBlends();
        if (!blends.empty())
        {
            const auto &b = blends[0].colorBlend;
            rows.push_back(row("混合 0", blends[0].enabled
                ? label(b.operation) + " · " + label(b.source) + " / " + label(b.destination)
                : "关闭"));
        }
        group(groups, "光栅化与深度", std::move(rows));
    }

    void details(json &groups, const ActionDescription &a, const PipeState &pipe) const
    {
        json rows = json::array({row("事件", std::to_string(a.eventId)), row("标记", label(a.flags))});
        if (a.flags & ActionFlags::Drawcall)
        {
            const bool indexed = !!(a.flags & ActionFlags::Indexed);
            rows.push_back(row("拓扑", label(pipe.GetPrimitiveTopology())));
            rows.push_back(row(indexed ? "索引数" : "顶点数", std::to_string(a.numIndices)));
            rows.push_back(row("实例数", std::to_string(a.numInstances)));
            rows.push_back(row(indexed ? "起始索引" : "起始顶点",
                               std::to_string(indexed ? a.indexOffset : a.vertexOffset)));
        }
        if (a.flags & ActionFlags::Dispatch)
        {
            const auto &dim = a.dispatchDimension;
            rows.push_back(row("线程组", std::to_string(dim[0]) + " × " + std::to_string(dim[1]) +
                               " × " + std::to_string(dim[2])));
        }
        if (a.copySource != ResourceId::Null())
            rows.push_back(row("源资源", resource(a.copySource)));
        group(groups, "事件详情", std::move(rows));
        if (a.flags & ActionFlags::Drawcall)
        {
            auto inputs = json::array();
            for (const auto &v : pipe.GetVertexInputs())
                if (v.used)
                    inputs.push_back(row(v.name.empty() ? "属性" : v.name.c_str(),
                        std::string(v.format.Name().c_str()) + " · 槽 " + std::to_string(v.vertexBuffer) +
                        " +" + std::to_string(v.byteOffset)));
            group(groups, "顶点输入", std::move(inputs));
            raster(groups, pipe);
            shader(groups, pipe, ShaderStage::Vertex, "顶点着色器");
            shader(groups, pipe, ShaderStage::Hull, "曲面细分控制着色器");
            shader(groups, pipe, ShaderStage::Domain, "曲面细分求值着色器");
            shader(groups, pipe, ShaderStage::Geometry, "几何着色器");
            shader(groups, pipe, ShaderStage::Pixel, "片元着色器");
        }
        if (a.flags & ActionFlags::Dispatch)
            shader(groups, pipe, ShaderStage::Compute, "计算着色器");
    }

public:
    explicit Replay(IReplayController *controller) : ctrl(controller) {}

    json index(const std::string &api)
    {
        for (const auto &r : ctrl->GetResources())
            if (!r.name.empty()) names[r.resourceId] = r.name.c_str();
        auto resources = json::array();
        for (const auto &t : ctrl->GetTextures())
        {
            const auto key = idString(t.resourceId);
            textures[key] = &t;
            resources.push_back({{"id", key}, {"name", resource(t.resourceId)}, {"width", t.width},
                                 {"height", t.height}, {"format", t.format.Name().c_str()}});
        }

        const auto &structured = ctrl->GetStructuredFile();
        std::vector<std::pair<const ActionDescription *, uint32_t>> stack;
        auto push = [&](const auto &actions, uint32_t depth) {
            for (size_t i = actions.size(); i > 0; --i)
                stack.emplace_back(&actions[i - 1], depth);
        };
        push(ctrl->GetRootActions(), 0);
        json actions = json::array();
        uint32_t lastDraw = 0, lastDispatch = 0, lastEvent = 0;
        while (!stack.empty())
        {
            const auto [a, depth] = stack.back();
            stack.pop_back();
            push(a->children, depth + 1);
            events[a->eventId] = a;
            lastEvent = a->eventId;
            if (a->flags & ActionFlags::Dispatch) lastDispatch = a->eventId;
            const auto name = a->GetName(structured);
            actions.push_back({{"eventId", a->eventId}, {"depth", depth}, {"kind", kind(a->flags)},
                               {"name", name.empty() ? label(a->flags) : std::string(name.c_str())},
                               {"vertices", a->numIndices}, {"instances", a->numInstances}});
            if (a->flags & ActionFlags::Drawcall)
            {
                lastDraw = a->eventId;
                for (const auto id : a->outputs)
                    if (id != ResourceId::Null() && textures.count(idString(id)))
                    {
                        defaultEvent = lastDraw;
                        break;
                    }
            }
        }
        if (!defaultEvent) defaultEvent = lastDraw ? lastDraw : (lastDispatch ? lastDispatch : lastEvent);
        return {{"api", api}, {"version", RENDERDOC_GetVersionString()},
                {"frame", ctrl->GetFrameInfo().frameNumber}, {"defaultEvent", defaultEvent},
                {"actions", std::move(actions)}, {"textures", std::move(resources)}, {"error", ""}};
    }

    json query(const json& request)
    {
        auto eventId = request.value("eventId", 0u);
        if (!eventId) eventId = defaultEvent;
        auto it = events.find(eventId);
        if (it == events.end()) throw std::runtime_error("该帧中没有对应事件");
        const auto &action = *it->second;
        if (current != &action)
        {
            ctrl->SetFrameEvent(eventId, true);
            check(ctrl->GetFatalErrorStatus(), "回放事件失败");
            current = &action;
        }
        if (request.contains("tool"))
        {
            // Counters and history may replay other events. Invalidate the
            // cache even on exceptions so subsequent reads always reselect.
            current = nullptr;
            auto analysis = analyzeDraw(ctrl, action, request);
            check(ctrl->GetFatalErrorStatus(), "GPU 分析失败");
            return {{"data", std::move(analysis)}};
        }
        auto texture = request.value("textureId", std::string());
        const auto &pipe = ctrl->GetPipelineState();
        json reply = {{"eventId", eventId}, {"hasImage", false}, {"image", ""},
                      {"outputs", json::array()}, {"groups", json::array()},
                      {"message", ""}, {"error", ""}};
        targets(action, pipe, reply);
        details(reply["groups"], action, pipe);
        if (texture.empty() && !reply["outputs"].empty())
            texture = reply["outputs"].front().get<std::string>();
        reply["textureId"] = texture;
        if (texture.empty())
            reply["message"] = "此事件没有可预览的输出，可在纹理列表中选择资源";
        else
        {
            auto tex = textures.find(texture);
            if (tex == textures.end()) throw std::runtime_error("该帧中没有对应纹理");
            try
            {
                savePreview(ctrl, *tex->second);
                reply["hasImage"] = true;
            }
            catch (const std::exception &e)
            {
                // Keep the event and pipeline usable when a driver cannot export this format.
                reply["message"] = std::string("纹理预览不可用：") + e.what();
            }
        }
        addExtra(ctrl, action, reply);
        return reply;
    }
};

struct Shutdown
{
    template <typename T> void operator()(T *object) const { object->Shutdown(); }
};

} // namespace rdc_replay

inline void runReplay()
{
    const auto path = readJob("request.json").at("path").get<std::string>();
    std::unique_ptr<ICaptureFile, rdc_replay::Shutdown> file(RENDERDOC_OpenCaptureFile());
    if (!file) throw std::runtime_error("无法初始化 RenderDoc 回放");
    check(file->OpenFile(path.c_str(), "", nullptr), "无法读取抓帧文件");
    // SuggestRemote is common for Android captures that can replay on desktop.
    auto opened = file->OpenCapture(ReplayOptions(), nullptr);
    std::unique_ptr<IReplayController, rdc_replay::Shutdown> controller(opened.second);
    check(opened.first, "本机无法回放此抓帧");
    if (!controller) throw std::runtime_error("RenderDoc 未能创建回放控制器");
    rdc_replay::Replay replay(controller.get());
    publish("index.json", replay.index(file->DriverName().c_str()));
    const auto query = fs::u8path(jobPath("query.json"));
    using Clock = std::chrono::steady_clock;
    const auto idle = std::chrono::minutes(30);
    auto deadline = Clock::now() + idle;
    while (!stopping() && Clock::now() < deadline)
    {
        if (!fs::exists(query))
        {
            std::this_thread::sleep_for(std::chrono::milliseconds(35));
            continue;
        }
        json reply;
        uint64_t seq = 0;
        try
        {
            auto request = readJob("query.json");
            seq = request.at("seq").get<uint64_t>();
            fs::remove(query);
            reply = replay.query(request);
        }
        catch (const std::exception &e)
        {
            std::error_code ignored;
            fs::remove(query, ignored);
            reply = {{"error", e.what()}, {"hasImage", false}};
        }
        reply["seq"] = seq;
        publish("reply.json", reply);
        deadline = Clock::now() + idle;
    }
}
