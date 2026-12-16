#pragma once

#include <cmath>
#include <map>
#include <vector>

namespace upa_counters {

inline const char *unit(CounterUnit type)
{
    switch (type)
    {
        case CounterUnit::Absolute: return "";
        case CounterUnit::Seconds: return "s";
        case CounterUnit::Percentage: return "%";
        case CounterUnit::Ratio: return "比值";
        case CounterUnit::Bytes: return "B";
        case CounterUnit::Cycles: return "周期";
        case CounterUnit::Hertz: return "Hz";
        case CounterUnit::Volt: return "V";
        case CounterUnit::Celsius: return "°C";
        default: return nullptr;
    }
}

inline json readValue(const CounterDescription &desc, const CounterValue &value)
{
    // Failed GL queries are reported as all bits set, or -1 for a duration.
    // Preserve zero and do not round large integer counts through a JS double.
    if (desc.resultType == CompType::UInt)
    {
        if (desc.resultByteWidth == 4)
            return value.u32 == UINT32_MAX ? json(nullptr) : json(value.u32);
        return value.u64 == UINT64_MAX ? json(nullptr) : json(std::to_string(value.u64));
    }
    const double n = desc.resultByteWidth == 4 ? double(value.f) : value.d;
    if (!std::isfinite(n) || (desc.unit == CounterUnit::Seconds && n < 0))
        return nullptr;
    return n;
}

inline rdcarray<CounterResult> fetch(IReplayController *ctrl, uint32_t event,
                                     const rdcarray<GPUCounter> &counters)
{
    // FetchCounters may replay the entire frame several times. Restore the
    // controller before returning to the existing texture and pipeline views.
    struct Restore {
        IReplayController *ctrl;
        uint32_t event;
        ~Restore() { ctrl->SetFrameEvent(event, true); }
    } restore{ctrl, event};
    return ctrl->FetchCounters(counters);
}

} // namespace upa_counters

inline json gpuCounters(IReplayController *ctrl, const ActionDescription &action, const json &request)
{
    const auto props = ctrl->GetAPIProperties();
    json reply = {{"vendor", rdc_replay::label(props.vendor)}, {"degraded", props.degraded},
                  {"counters", json::array()}, {"rows", json::array()}};
    const auto supported = ctrl->EnumerateCounters();
    const auto ids = request.value("counterIds", json::array());
    if (!ids.is_array()) throw std::runtime_error("计数器列表格式无效");
    const bool measure = !ids.empty();
    rdcarray<GPUCounter> selected;
    std::map<GPUCounter, size_t> columns;
    std::vector<CounterDescription> descriptions;
    auto add = [&](GPUCounter counter) {
        if (columns.count(counter)) return;
        const auto desc = ctrl->DescribeCounter(counter);
        if ((desc.resultType != CompType::UInt && desc.resultType != CompType::Float) ||
            (desc.resultByteWidth != 4 && desc.resultByteWidth != 8) ||
            desc.name.empty() || !upa_counters::unit(desc.unit))
        {
            if (measure) throw std::runtime_error("当前回放设备不支持所选的计数器格式");
            return;
        }
        columns[counter] = selected.size();
        selected.push_back(counter);
        descriptions.push_back(desc);
        reply["counters"].push_back({{"id", uint32_t(counter)}, {"name", desc.name.c_str()},
                                    {"description", desc.description.c_str()},
                                    {"category", desc.category.c_str()},
                                    {"unit", upa_counters::unit(desc.unit)}});
    };
    if (!measure)
    {
        for (const auto counter : supported) add(counter);
        return reply;
    }
    for (const auto &id : ids)
    {
        if (!id.is_number_integer() || id.get<uint64_t>() > UINT32_MAX ||
            !supported.contains(GPUCounter(id.get<uint32_t>())))
            throw std::runtime_error("当前回放设备不支持所选的计数器");
        add(GPUCounter(id.get<uint32_t>()));
    }

    const auto results = upa_counters::fetch(ctrl, action.eventId, selected);
    check(ctrl->GetFatalErrorStatus(), "无法采集 GPU 计数器");
    std::map<uint32_t, std::vector<json>> values;
    for (const auto &sample : results)
    {
        const auto column = columns.find(sample.counter);
        if (column == columns.end()) continue;
        const size_t i = column->second;
        auto cell = upa_counters::readValue(descriptions[i], sample.value);
        if (cell.is_null()) continue;
        auto &row = values[sample.eventId];
        if (row.empty()) row.resize(selected.size());
        row[i] = std::move(cell);
    }
    // Only return events present in the main replay index, so every row can
    // navigate to a real action. A missing result stays null, never zero.
    const auto &file = ctrl->GetStructuredFile();
    std::vector<const ActionDescription *> stack;
    for (const auto &root : ctrl->GetRootActions()) stack.push_back(&root);
    while (!stack.empty() && !values.empty())
    {
        const auto *a = stack.back();
        stack.pop_back();
        for (const auto &child : a->children) stack.push_back(&child);
        auto row = values.find(a->eventId);
        if (row == values.end()) continue;
        const auto name = a->GetName(file);
        reply["rows"].push_back({{"eventId", a->eventId},
                                 {"name", name.empty() ? rdc_replay::label(a->flags) : std::string(name.c_str())},
                                 {"values", std::move(row->second)}});
        values.erase(row);
    }
    return reply;
}
