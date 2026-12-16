#pragma once
#include <cmath>
#include <set>

// Include after replay.h. PixelHistory and PickPixel both use top-left texture
// coordinates, including GL captures. The viewer currently samples mip/slice/sample 0.
namespace rdc_pixel {
inline json color(const PixelValue &v, CompType type)
{
    json channels = json::array();
    for (int i = 0; i < 4; ++i) {
        if (type == CompType::UInt) channels.push_back(v.uintValue[i]);
        else if (type == CompType::SInt) channels.push_back(v.intValue[i]);
        else if (std::isfinite(v.floatValue[i])) channels.push_back(v.floatValue[i]);
        else if (std::isnan(v.floatValue[i])) channels.push_back("NaN");
        else channels.push_back(v.floatValue[i] < 0 ? "-Inf" : "Inf");
    }
    return {{"rgba", std::move(channels)}};
}

inline json value(const ModificationValue &v, CompType type, bool depthOnly)
{
    if (!v.IsValid()) return nullptr;
    json result = depthOnly ? json::object() : color(v.col, type);
    if (std::isfinite(v.depth) && v.depth >= 0) result["depth"] = v.depth;
    if (v.stencil >= 0) result["stencil"] = v.stencil;
    return result.empty() ? json(nullptr) : result;
}

inline std::string reasons(const PixelModification &m)
{
    std::string text;
    auto add = [&](bool failed, const char *name) {
        if (!failed) return;
        if (!text.empty()) text += "、";
        text += name;
    };
    add(m.sampleMasked, "采样掩码");
    add(m.backfaceCulled, "背面剔除");
    add(m.depthClipped, "深度裁剪");
    add(m.depthBoundsFailed, "深度范围测试");
    add(m.viewClipped, "视口裁剪");
    add(m.scissorClipped, "剪裁矩形");
    add(m.shaderDiscarded, "着色器丢弃");
    add(m.depthTestFailed, "深度测试");
    add(m.stencilTestFailed, "模板测试");
    add(m.predicationSkipped, "条件渲染跳过");
    return text;
}

inline bool mayWrite(ResourceUsage use)
{
    using U = ResourceUsage;
    return use == U::ColorTarget || use == U::Clear || use == U::Copy ||
           use == U::CopyDst || use == U::Resolve || use == U::ResolveDst ||
           (use >= U::VS_RWResource && use <= U::All_RWResource);
}

struct Restore {
    IReplayController *ctrl;
    uint32_t event;
    ~Restore() { ctrl->SetFrameEvent(event, true); }
};

inline uint32_t number(const json &request, const char *field, uint32_t limit)
{
    auto it = request.find(field);
    if (it == request.end() || !it->is_number_integer() || *it < 0 || it->get<uint64_t>() >= limit)
        throw std::runtime_error(std::string("像素历史参数超出范围：") + field);
    return it->get<uint32_t>();
}
} // namespace rdc_pixel

inline json pixelHistory(IReplayController *ctrl, const ActionDescription &action, const json &request)
{
    const auto textureId = request.value("textureId", std::string());
    const TextureDescription *texture = nullptr;
    for (const auto &t : ctrl->GetTextures())
        if (rdc_replay::idString(t.resourceId) == textureId) { texture = &t; break; }
    if (!texture) throw std::runtime_error("请选择有效的纹理资源");
    const auto x = rdc_pixel::number(request, "x", texture->width);
    const auto y = rdc_pixel::number(request, "y", texture->height);
    const auto id = texture->resourceId;
    const auto type = texture->format.compType;
    const bool depthOnly = !!(texture->creationFlags & TextureCategory::DepthTarget) || type == CompType::Depth;
    const Subresource sub(0, 0, 0);
    const bool native = ctrl->GetAPIProperties().pixelHistory && !request.value("observe", false);
    const size_t start = request.contains("offset") ? rdc_pixel::number(request, "offset", UINT32_MAX) : 0;
    std::map<uint32_t, const ActionDescription *> actions;
    std::vector<const ActionDescription *> pending;
    for (const auto &item : ctrl->GetRootActions()) pending.push_back(&item);
    while (!pending.empty()) {
        const auto *item = pending.back();
        pending.pop_back();
        if (item->eventId <= action.eventId) actions[item->eventId] = item;
        for (const auto &child : item->children) pending.push_back(&child);
    }
    auto describe = [&](uint32_t event) {
        json row = {{"eventId", event}, {"draw", false}, {"name", ""}};
        auto it = actions.find(event);
        if (it != actions.end()) {
            const auto &a = *it->second;
            row["draw"] = !!(a.flags & ActionFlags::Drawcall);
            row["name"] = a.GetName(ctrl->GetStructuredFile()).c_str();
        }
        return row;
    };
    json rows = json::array();
    size_t checked = 0, total = 0;
    if (native) {
        const auto modifications = ctrl->PixelHistory(id, x, y, sub, CompType::Typeless);
        check(ctrl->GetFatalErrorStatus(), "读取像素历史失败");
        total = modifications.size();
        // Most recent first. Keep all fragments distinct, including repeated EIDs.
        for (size_t i = start; i < total && checked < 256; ++i, ++checked) {
            const auto &m = modifications[total - i - 1];
            auto row = describe(m.eventId);
            row["passed"] = m.Passed();
            row["reason"] = rdc_pixel::reasons(m);
            if (m.fragIndex != UINT32_MAX && !m.directShaderWrite && row["draw"].get<bool>()) {
                row["fragment"] = m.fragIndex;
                if (m.primitiveID != UINT32_MAX) row["primitive"] = m.primitiveID;
            }
            // preMod is valid only for the first fragment of a multi-fragment draw.
            if (m.fragIndex == 0 || m.fragIndex == UINT32_MAX || m.directShaderWrite)
                row["before"] = rdc_pixel::value(m.preMod, type, depthOnly);
            row["after"] = rdc_pixel::value(m.postMod, type, depthOnly);
            if (!m.unboundPS && !m.directShaderWrite && !m.shaderDiscarded && row["draw"].get<bool>())
                row["shader"] = rdc_pixel::value(m.shaderOut, type, depthOnly);
            rows.push_back(std::move(row));
        }
    } else {
        if (depthOnly)
            throw std::runtime_error("此回放设备只能观察颜色变化，请选择颜色纹理。");
        std::set<uint32_t> candidates;
        for (const auto &u : ctrl->GetUsage(id))
            if (u.eventId && u.eventId <= action.eventId && rdc_pixel::mayWrite(u.usage))
                candidates.insert(u.eventId);
        // Some GL drivers omit attachment usage for individual draws. Include
        // explicit output bindings as additional candidates, never as evidence.
        for (const auto &entry : actions) {
            const auto &a = *entry.second;
            if (a.eventId < 2) continue;
            if (a.copyDestination == id || ((a.flags & ActionFlags::Drawcall) &&
                std::find(a.outputs.begin(), a.outputs.end(), id) != a.outputs.end()))
                candidates.insert(a.eventId);
        }
        total = candidates.size();
        rdc_pixel::Restore restore{ctrl, action.eventId};
        std::map<uint32_t, json> samples;
        auto sample = [&](uint32_t eid) -> const json & {
            auto found = samples.find(eid);
            if (found != samples.end()) return found->second;
            ctrl->SetFrameEvent(eid, false);
            check(ctrl->GetFatalErrorStatus(), "回放候选事件失败");
            const auto pixel = ctrl->PickPixel(id, x, y, sub, CompType::Typeless);
            check(ctrl->GetFatalErrorStatus(), "读取颜色值失败");
            return samples.emplace(eid, rdc_pixel::color(pixel, type)).first->second;
        };
        // Compare immediately before and after each candidate. Never infer
        // test failures from unchanged colors or claim a shader contribution.
        const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(16);
        const auto count = std::min<size_t>(64, total - std::min(start, total));
        auto cursor = candidates.rbegin();
        std::advance(cursor, std::min(start, total));
        std::vector<uint32_t> batch;
        for (size_t i = 0; i < count; ++i) batch.push_back(*cursor++);
        for (auto eid : batch) {
            if (stopping()) throw std::runtime_error("已结束回放");
            if (checked && std::chrono::steady_clock::now() >= deadline) break;
            const auto &before = sample(eid - 1);
            const auto &after = sample(eid);
            ++checked;
            if (before == after) continue;
            auto row = describe(eid);
            row["before"] = before;
            row["after"] = after;
            rows.push_back(std::move(row));
        }
    }
    return {{"mode", native ? "native" : "observed"}, {"rows", std::move(rows)},
            {"total", total}, {"checked", checked}, {"truncated", start + checked < total}};
}
