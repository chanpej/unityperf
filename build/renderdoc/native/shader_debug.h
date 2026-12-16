#pragma once

#include <iomanip>
#include <limits>

namespace up_shader {
using rdc_replay::label;
using rdc_replay::row;

inline std::string shorten(const rdcstr &s, size_t limit = 256)
{
    return std::string(s.c_str(), std::min(s.size(), limit));
}

inline std::string value(const ShaderVariable &var)
{
    if (!var.members.empty()) return std::to_string(var.members.size()) + " 个成员";
    if (!var.rows || !var.columns) return "—";
    std::ostringstream out;
    const auto &v = var.value;
    out << std::setprecision(8);
    for (int i = 0; i < std::min(16, var.rows * var.columns); ++i)
    {
        if (i) out << (i % var.columns ? ", " : " / ");
        switch (var.type)
        {
            // DXBC temporary registers have no fixed type. Preserve exact
            // bits while also showing their float interpretation.
            case VarType::Unknown:
                out << v.f32v[i] << " (0x" << std::hex << std::setw(8) << std::setfill('0')
                    << v.u32v[i] << std::dec << ")";
                break;
            case VarType::Float: out << v.f32v[i]; break;
            case VarType::Double: out << std::setprecision(15) << v.f64v[i]; break;
            case VarType::Half: out << float(v.f16v[i]); break;
            case VarType::Bool: out << (v.u32v[i] ? "true" : "false"); break;
            case VarType::SInt: out << v.s32v[i]; break;
            case VarType::UInt: case VarType::Enum: out << v.u32v[i]; break;
            case VarType::SLong: out << v.s64v[i]; break;
            case VarType::ULong: out << v.u64v[i]; break;
            case VarType::SShort: out << v.s16v[i]; break;
            case VarType::UShort: out << v.u16v[i]; break;
            case VarType::SByte: out << int(v.s8v[i]); break;
            case VarType::UByte: out << unsigned(v.u8v[i]); break;
            case VarType::GPUPointer: out << "0x" << std::hex << v.u64v[i]; break;
            default: return label(var.type);
        }
    }
    return out.str();
}

inline void flatten(json &rows, const rdcarray<ShaderVariable> &vars,
                    const std::string &prefix = "", unsigned depth = 0)
{
    for (const auto &var : vars)
    {
        if (rows.size() >= 256) return;
        std::string name = prefix + shorten(var.name, 100);
        if (!var.members.empty() && depth < 5)
            flatten(rows, var.members, name.empty() ? "" : name + ".", depth + 1);
        else
            rows.push_back(row(name, value(var)));
    }
}

inline void describe(IReplayController *ctrl, const PipeState &pipe, ShaderStage stage,
                     const ShaderReflection &ref, json &result)
{
    const auto pipeline = stage == ShaderStage::Compute ? pipe.GetComputePipelineObject()
                                                        : pipe.GetGraphicsPipelineObject();
    const auto shader = pipe.GetShader(stage);
    const auto entry = pipe.GetShaderEntryPoint(stage);
    result["entry"] = entry.c_str();
    result["encoding"] = label(ref.encoding);
    auto &files = result["files"];
    size_t left = 512 * 1024;
    for (size_t i = 0; i < ref.debugInfo.files.size(); ++i)
    {
        const auto &file = ref.debugInfo.files[i];
        if (file.contents.empty()) continue;
        if (files.size() >= 64 || !left)
        {
            result["codeLimited"] = true;
            break;
        }
        auto text = shorten(file.contents, left);
        left -= text.size();
        if (text.size() < file.contents.size()) result["codeLimited"] = true;
        files.push_back({{"index", i}, {"name", shorten(file.filename)}, {"text", std::move(text)}});
    }
    // GL exposes the captured GLSL through debugInfo. Do not present an
    // unsupported disassembler's error message as a second source file.
    if (files.empty() || !pipe.IsCaptureGL())
    {
        const auto code = ctrl->DisassembleShader(pipeline, &ref, "");
        if (!code.empty())
        {
            if (code.size() > 512 * 1024) result["codeLimited"] = true;
            files.push_back({{"index", -1}, {"name", "反汇编"}, {"text", shorten(code, 512 * 1024)}});
        }
    }
    for (const auto &sig : ref.inputSignature)
    {
        if (result["signature"].size() >= 128) break;
        auto name = sig.varName.empty() ? shorten(sig.semanticIdxName) : shorten(sig.varName);
        if (name.empty()) name = label(sig.systemValue);
        result["signature"].push_back(row(name, label(sig.varType) +
            (sig.compCount > 1 ? " × " + std::to_string(sig.compCount) : "")));
    }
    auto &constants = result["constants"];
    for (uint32_t i = 0; i < ref.constantBlocks.size(); ++i)
    {
        if (i >= 32 || constants.size() >= 256)
        {
            result["constantsLimited"] = true;
            break;
        }
        const auto &block = ref.constantBlocks[i];
        auto desc = pipe.GetConstantBlock(stage, i, 0).descriptor;
        if (block.bufferBacked && desc.resource == ResourceId::Null()) continue;
        uint64_t bytes = desc.byteSize;
        if (block.byteSize && (!bytes || bytes > block.byteSize)) bytes = block.byteSize;
        if (block.byteSize > 1024 * 1024 || (block.bufferBacked && (!bytes || bytes > 1024 * 1024)))
        {
            result["constantsLimited"] = true;
            continue;
        }
        auto vars = ctrl->GetCBufferVariableContents(pipeline, shader, stage, entry, i,
                                                     desc.resource, desc.byteOffset, bytes);
        flatten(constants, vars, block.name.empty() ? "" : shorten(block.name) + ".");
    }
    if (constants.size() == 256) result["constantsLimited"] = true;
}

inline uint32_t number(const json &request, const char *key)
{
    if (!request.contains(key)) return 0;
    const auto &n = request.at(key);
    if (!n.is_number_integer() || n < 0 || n > UINT32_MAX)
        throw std::runtime_error("调试坐标和序号必须是非负整数");
    return n.get<uint32_t>();
}

inline ShaderDebugTrace *start(IReplayController *ctrl, const ActionDescription &action,
                               const ShaderReflection &ref, const json &request, ShaderStage stage)
{
    if (stage == ShaderStage::Pixel)
    {
        const auto x = number(request, "x"), y = number(request, "y");
        if (x > 65535 || y > 65535) throw std::runtime_error("像素坐标超出范围");
        return ctrl->DebugPixel(x, y, DebugPixelInputs());
    }
    if (stage == ShaderStage::Compute)
    {
        rdcfixedarray<uint32_t, 3> group = {number(request, "groupX"), number(request, "groupY"),
                                            number(request, "groupZ")};
        rdcfixedarray<uint32_t, 3> thread = {number(request, "threadX"), number(request, "threadY"),
                                             number(request, "threadZ")};
        for (int i = 0; i < 3; ++i)
        {
            const auto count = action.dispatchThreadsDimension[i] ? action.dispatchThreadsDimension[i]
                                                                  : ref.dispatchThreadsDimension[i];
            if (group[i] >= action.dispatchDimension[i] || thread[i] >= count)
                throw std::runtime_error("线程组或组内线程超出本次调度范围");
        }
        return ctrl->DebugThread(group, thread);
    }

    const auto vertex = number(request, "vertex"), instance = number(request, "instance");
    // A non-instanced D3D11 Draw reports numInstances == 0. Its single
    // invocation still has a valid instance ID of zero.
    const uint32_t instances = (action.flags & ActionFlags::Instanced) ? action.numInstances : 1;
    if (vertex >= action.numIndices || instance >= instances)
        throw std::runtime_error("顶点或实例序号超出本次绘制范围");
    // For non-indexed draws the replay driver applies vertexOffset itself.
    uint32_t index = vertex;
    if (action.flags & ActionFlags::Indexed)
    {
        const auto &pipe = ctrl->GetPipelineState();
        auto ib = pipe.GetIBuffer();
        auto stride = ib.byteStride;
        if ((stride != 1 && stride != 2 && stride != 4) || ib.resourceId == ResourceId::Null())
            throw std::runtime_error("当前绘制没有可读取的索引缓冲区");
        uint64_t offset = (uint64_t(action.indexOffset) + vertex) * stride;
        if (offset + stride > ib.byteSize || ib.byteOffset > UINT64_MAX - offset - stride)
            throw std::runtime_error("顶点索引超出缓冲区范围");
        auto data = ctrl->GetBufferData(ib.resourceId, ib.byteOffset + offset, stride);
        if (data.size() != stride) throw std::runtime_error("读取顶点索引失败");
        index = 0;
        std::memcpy(&index, data.data(), stride);
        if (pipe.IsRestartEnabled() && index == pipe.GetRestartIndex())
            throw std::runtime_error("此序号是图元重启标记，请选择其他顶点");
        const int64_t resolved = int64_t(index) + action.baseVertex;
        if (resolved < 0 || resolved > UINT32_MAX) throw std::runtime_error("顶点索引无效");
        index = uint32_t(resolved);
    }
    return ctrl->DebugVertex(vertex, instance, index, 0);
}

inline json encodeStep(const ShaderDebugTrace &trace, const ShaderDebugState &state)
{
    json step = {{"index", state.stepIndex}, {"instruction", state.nextInstruction},
                 {"stack", json::array()}, {"changes", json::array()}};
    if (state.flags != ShaderEvents::NoEvent) step["flags"] = label(state.flags);
    // instInfo is sparse. An entry covers all instructions up to the next entry.
    const auto &info = trace.instInfo;
    if (!info.empty())
    {
        auto it = std::upper_bound(info.begin(), info.end(), state.nextInstruction,
            [](uint32_t id, const InstructionSourceInfo &s) { return id < s.instruction; });
        if (it != info.begin())
        {
            const auto &line = (--it)->lineInfo;
            step["file"] = line.fileIndex;
            step["line"] = line.lineStart;
            step["asmLine"] = line.disassemblyLine;
        }
    }
    for (const auto &name : state.callstack)
    {
        if (step["stack"].size() >= 64) { step["limited"] = true; break; }
        step["stack"].push_back(shorten(name));
    }
    for (const auto &change : state.changes)
    {
        if (step["changes"].size() >= 64) { step["limited"] = true; break; }
        const auto &var = change.after.name.empty() ? change.before : change.after;
        step["changes"].push_back({{"name", shorten(var.name)}, {"before", value(change.before)},
                                   {"after", value(change.after)}});
    }
    return step;
}

inline void collect(IReplayController *ctrl, const ShaderDebugTrace &trace, json &result)
{
    flatten(result["inputs"], trace.inputs);
    if (result["constants"].empty()) flatten(result["constants"], trace.constantBlocks);
    auto &steps = result["steps"];
    auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(7);
    size_t budget = 4 * 1024 * 1024;
    for (;;)
    {
        if (stopping() || std::chrono::steady_clock::now() >= deadline)
        {
            result["truncated"] = true;
            return;
        }
        auto batch = ctrl->ContinueDebug(trace.debugger);
        if (batch.empty()) return;
        for (const auto &state : batch)
        {
            auto step = encodeStep(trace, state);
            size_t bytes = step.dump(-1, ' ', false, json::error_handler_t::replace).size();
            if (steps.size() >= 8192 || bytes > budget)
            {
                result["truncated"] = true;
                return;
            }
            budget -= bytes;
            steps.push_back(std::move(step));
        }
    }
}
} // namespace up_shader

inline json shaderDebug(IReplayController *ctrl, const ActionDescription &action, const json &request)
{
    const bool compute = bool(action.flags & ActionFlags::Dispatch);
    const auto stageName = request.value("stage", std::string(compute ? "compute" : "pixel"));
    if ((compute && stageName != "compute") ||
        (!compute && (!(action.flags & ActionFlags::Drawcall) ||
                      (stageName != "vertex" && stageName != "pixel"))))
        throw std::runtime_error("当前事件没有对应的着色器阶段");
    const auto stage = compute ? ShaderStage::Compute :
                       stageName == "vertex" ? ShaderStage::Vertex : ShaderStage::Pixel;
    const auto &pipe = ctrl->GetPipelineState();
    const auto *ref = pipe.GetShaderReflection(stage);
    if (!ref) throw std::runtime_error("该阶段没有可读取的着色器信息");
    json result = {{"supported", false}, {"reason", ""}, {"files", json::array()},
                   {"signature", json::array()}, {"constants", json::array()},
                   {"inputs", json::array()}, {"steps", json::array()}};
    up_shader::describe(ctrl, pipe, stage, *ref, result);
    if (!ctrl->GetAPIProperties().shaderDebugging)
    {
        result["reason"] = pipe.IsCaptureGL()
            ? "RenderDoc 1.34 不支持 OpenGL / OpenGL ES 单步调试。可查看当前着色器和输入，或使用 Vulkan 开发包重新抓帧。"
            : "当前图形 API 的回放驱动不支持着色器单步调试。";
        return result;
    }
    if (!ref->debugInfo.debuggable)
    {
        result["reason"] = ref->debugInfo.debugStatus.empty() ? "该着色器含有不支持调试的指令。"
                                                              : ref->debugInfo.debugStatus.c_str();
        return result;
    }
    result["supported"] = true;
    if (!request.value("trace", false)) return result;
    auto freeTrace = [ctrl](ShaderDebugTrace *trace) { ctrl->FreeTrace(trace); };
    std::unique_ptr<ShaderDebugTrace, decltype(freeTrace)> trace(
        up_shader::start(ctrl, action, *ref, request, stage), freeTrace);
    if (!trace || !trace->debugger)
        throw std::runtime_error(stage == ShaderStage::Pixel ?
            "该像素没有可调试的片元，请检查所选绘制和坐标。" : "此调用未返回有效的调试轨迹。");
    up_shader::collect(ctrl, *trace, result);
    if (result["steps"].empty()) throw std::runtime_error("该调用未返回任何调试步骤。");
    return result;
}
