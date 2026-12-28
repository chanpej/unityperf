// GPU counter sampler for Mali and PowerVR phones, run from adb shell.
//
// It answers the two sdpcli commands UnityPerf uses, with the same output:
//   gpuprobe r l [-v]                         list counters
//   gpuprobe r c [-c N] -p MS -o DIR 1,2,3    sample into a CSV until SIGINT
#include <cerrno>
#include <cmath>
#include <csignal>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <ctime>
#include <memory>
#include <string>
#include <vector>

#include <unistd.h>

#include "notices.h"

namespace {

volatile sig_atomic_t stopping = 0;

double seconds() {
    timespec t{};
    clock_gettime(CLOCK_MONOTONIC, &t);
    return double(t.tv_sec) + double(t.tv_nsec) / 1e9;
}

struct Source {
    std::vector<std::string> names;
    virtual ~Source() = default;
    // Selects counters by position. Those that cannot be read together with
    // the others are removed from ids.
    virtual bool start(std::vector<size_t> &ids, std::string &error) = 0;
    // Called about every 10 ms.
    virtual void poll() {}
    virtual bool read(std::vector<double> &values) = 0;
    virtual void stop() {}
};

#ifdef GPUPROBE_DEMO
// Invented numbers, for testing the plumbing on an emulator.
struct Demo : Source {
    std::vector<size_t> ids_;
    Demo() { names = {"GPU Active Cycles / Second", "% Shader Core Utilization", "Read Total (Bytes/sec)"}; }
    bool start(std::vector<size_t> &ids, std::string &) override { ids_ = ids; return true; }
    bool read(std::vector<double> &values) override {
        double x = std::sin(seconds());
        const double all[] = {4e8 + 1e8 * x, 60 + 20 * x, 3e9 + 1e9 * x};
        values.clear();
        for (size_t id : ids_) values.push_back(all[id]);
        return true;
    }
};
std::unique_ptr<Source> open_source(std::string &) { return std::make_unique<Demo>(); }
#else

} // namespace
#include "PVRScopeStats.h"
#include "hwcpipe/counter_database.hpp"
#include "hwcpipe/gpu.hpp"
#include "hwcpipe/sampler.hpp"
namespace {

struct Mali : Source {
    struct Metric {
        const char *name;
        // GPU generations name the same thing differently: first supported wins.
        std::vector<hwcpipe_counter> counters;
        bool rate; // Totals per sample, turned into a value per second.
        // Ratios mean nothing while this is zero, and the library would
        // report 0/0 as 100%.
        hwcpipe_counter base;
    };
    struct Column {
        hwcpipe_counter counter, base;
        bool rate;
    };

    hwcpipe::gpu gpu_{0};
    std::vector<Column> all_, columns_;
    std::unique_ptr<hwcpipe::sampler<>> sampler_;
    double last_ = 0;

    static bool supported(hwcpipe::device::product_id gpu, hwcpipe_counter counter) {
        hwcpipe::sampler_config config(gpu, 0);
        return !config.add_counter(counter);
    }

    Mali() {
        if (gpu_) resolve(gpu_.get_product_id());
    }

    void resolve(hwcpipe::device::product_id gpu) {
        const std::vector<Metric> metrics = {
            {"GPU Active Cycles / Second", {MaliGPUActiveCy}, true, MaliGPUActiveCy},
            {"% Shader Core Utilization", {MaliCoreUtil}, false, MaliGPUActiveCy},
            {"% Fragment Queue Utilization", {MaliFragQueueUtil, MaliMainQueueUtil}, false, MaliGPUActiveCy},
            {"% Non-Fragment Queue Utilization", {MaliNonFragQueueUtil, MaliCompQueueUtil}, false, MaliGPUActiveCy},
            {"% Tiler Utilization", {MaliTilerUtil}, false, MaliGPUActiveCy},
            {"% Fragment Shading", {MaliFragUtil, MaliMainUtil}, false, MaliCoreActiveCy},
            {"% Non-Fragment Shading", {MaliNonFragUtil, MaliCompOrBinningUtil}, false, MaliCoreActiveCy},
            {"% Arithmetic Unit Utilization", {MaliALUUtil}, false, MaliCoreActiveCy},
            {"% Texture Unit Utilization", {MaliTexUtil}, false, MaliCoreActiveCy},
            {"% Load/Store Unit Utilization", {MaliLSUtil}, false, MaliCoreActiveCy},
            {"% Varying Unit Utilization", {MaliVarUtil}, false, MaliCoreActiveCy},
            {"% Diverged Instructions", {MaliEngDivergedInstrRate}, false, MaliCoreActiveCy},
            {"Texture Cycles / Sample", {MaliTexCPI}, false, MaliTexSample},
            {"Texture Samples / Second", {MaliTexSample}, true, MaliGPUActiveCy},
            {"Texture Memory Read BW (Bytes/Second)", {MaliSCBusTexExtRdBy}, true, MaliGPUActiveCy},
            {"Load/Store Memory Read (Bytes/Second)", {MaliSCBusLSExtRdBy}, true, MaliGPUActiveCy},
            {"Read Total (Bytes/sec)", {MaliExtBusRdBy}, true, MaliGPUActiveCy},
            {"Write Total (Bytes/sec)", {MaliExtBusWrBy}, true, MaliGPUActiveCy},
            {"% External Read Stall", {MaliExtBusRdStallRate}, false, MaliGPUActiveCy},
            {"% External Write Stall", {MaliExtBusWrStallRate}, false, MaliGPUActiveCy},
            {"% L2 Read Miss", {MaliL2CacheRdMissRate}, false, MaliL2CacheRdLookup},
            {"Input Primitives / Second", {MaliGeomTotalPrim}, true, MaliGPUActiveCy},
            {"Visible Primitives / Second", {MaliGeomVisiblePrim}, true, MaliGPUActiveCy},
            {"% Primitives Visible", {MaliGeomVisibleRate}, false, MaliGeomTotalPrim},
            {"% Primitives Culled by Sample Test", {MaliGeomSampleCullRate}, false, MaliGeomTotalPrim},
            {"Pixels / Second", {MaliGPUPix}, true, MaliGPUActiveCy},
            {"Fragment Overdraw", {MaliFragOverdraw}, false, MaliGPUPix},
            {"% Quads Killed by Early ZS", {MaliFragEZSKillRate}, false, MaliFragRastQd},
        };
        for (const auto &m : metrics)
            for (auto counter : m.counters)
                if (supported(gpu, counter) && supported(gpu, m.base)) {
                    names.emplace_back(m.name);
                    all_.push_back({counter, m.base, m.rate});
                    break;
                }
    }

    bool start(std::vector<size_t> &ids, std::string &error) override {
        hwcpipe::sampler_config config(gpu_);
        for (size_t id : ids) {
            columns_.push_back(all_[id]);
            for (auto counter : {all_[id].counter, all_[id].base})
                if (auto ec = config.add_counter(counter)) {
                    error = ec.message();
                    return false;
                }
        }
        sampler_ = std::make_unique<hwcpipe::sampler<>>(config);
        std::error_code ec = sampler_->start_sampling();
        if (ec) {
            error = ec.message();
            return false;
        }
        last_ = seconds();
        return true;
    }

    bool read(std::vector<double> &values) override {
        std::error_code ec = sampler_->sample_now();
        const double now = seconds(), elapsed = now - last_;
        last_ = now; // A failed read still consumed the counters.
        if (ec || elapsed <= 0) return false;
        values.clear();
        for (const auto &column : columns_) {
            double base = 0, value = 0;
            if (!get(column.base, base) || !get(column.counter, value)) return false;
            if (base <= 0 || !std::isfinite(value)) value = 0;
            values.push_back(column.rate ? value / elapsed : value);
        }
        return true;
    }

    bool get(hwcpipe_counter counter, double &value) const {
        hwcpipe::counter_sample sample;
        if (sampler_->get_counter_value(counter, sample)) return false;
        value = sample.type == hwcpipe::counter_sample::type::uint64 ? double(sample.value.uint64) : sample.value.float64;
        return true;
    }

    void stop() override {
        if (sampler_) (void)!sampler_->stop_sampling();
    }
};

struct PowerVR : Source {
    static constexpr unsigned always = 0xffffffff;
    SPVRScopeImplData *data_ = nullptr;
    SPVRScopeCounterDef *defs_ = nullptr;
    SPVRScopeCounterReading reading_{};
    unsigned count_ = 0, group_ = 0;
    std::vector<size_t> ids_;
    EPVRScopeInitCode code_;

    static std::string clean(const SPVRScopeCounterDef &def) {
        std::string name = def.pszName ? def.pszName : "";
        for (char &c : name)
            if (c == ',' || c == '"' || c == '\n' || c == '\r') c = ' ';
        // Same quantity, same name as on the other GPUs.
        if (name == "GPU memory read bytes per second") return "Read Total (Bytes/sec)";
        if (name == "GPU memory write bytes per second") return "Write Total (Bytes/sec)";
        const std::string per = " per second";
        if (name.size() > per.size() && name.compare(name.size() - per.size(), per.size(), per) == 0)
            name.replace(name.size() - per.size(), per.size(), " / Second");
        return def.nBoolPercentage ? "% " + name : name;
    }

    PowerVR() {
        code_ = PVRScopeInitialise(&data_);
        if (code_ != ePVRScopeInitCodeOk) {
            data_ = nullptr;
            return;
        }
        if (!PVRScopeGetCounters(data_, &count_, &defs_, &reading_)) count_ = 0;
        for (unsigned i = 0; i < count_; i++) names.push_back(clean(defs_[i]));
    }
    ~PowerVR() override {
        if (data_) PVRScopeDeInitialise(&data_, &defs_, &reading_);
    }

    bool start(std::vector<size_t> &ids, std::string &error) override {
        // The hardware measures one group at a time. Take the one that covers
        // most of the request; mixing groups would misreport the rest.
        SPVRScopeGetInfo info{};
        PVRScopeGetInfo(data_, &info);
        size_t best = 0;
        for (unsigned group = 0; group <= info.nGroupMax; group++) {
            size_t n = 0;
            for (size_t id : ids) n += defs_[id].nGroup == group;
            if (n > best) {
                best = n;
                group_ = group;
            }
        }
        std::vector<size_t> kept;
        for (size_t id : ids)
            if (defs_[id].nGroup == group_ || defs_[id].nGroup == always) kept.push_back(id);
        if (kept.empty()) {
            error = "no counter can be read";
            return false;
        }
        ids = ids_ = kept;
        PVRScopeSetGroup(data_, group_);
        // The first reading may still belong to the previous group.
        for (int i = 0; i < 20 && !stopping; i++) {
            PVRScopeReadCounters(data_, i % 10 == 9 ? &reading_ : nullptr);
            usleep(10000);
        }
        return true;
    }

    void poll() override { PVRScopeReadCounters(data_, nullptr); }

    bool read(std::vector<double> &values) override {
        if (!PVRScopeReadCounters(data_, &reading_) || reading_.nReadingActiveGroup != group_) return false;
        // Readings only contain the counters of the active group, in order.
        std::vector<double> all(count_, NAN);
        unsigned at = 0;
        for (unsigned i = 0; i < count_ && at < reading_.nValueCnt; i++)
            if (defs_[i].nGroup == group_ || defs_[i].nGroup == always) all[i] = reading_.pfValueBuf[at++];
        values.clear();
        for (size_t id : ids_) {
            if (!std::isfinite(all[id])) return false;
            values.push_back(all[id]);
        }
        return true;
    }
};

std::unique_ptr<Source> open_source(std::string &error) {
    if (access("/dev/mali0", F_OK) == 0) {
        auto mali = std::make_unique<Mali>();
        if (!mali->names.empty()) return mali;
        error = access("/dev/mali0", R_OK | W_OK) == 0 ? "Mali: unsupported GPU or driver" : std::string("Mali: ") + strerror(errno);
        return nullptr;
    }
    auto pvr = std::make_unique<PowerVR>();
    if (!pvr->names.empty()) return pvr;
    error = pvr->code_ == ePVRScopeInitCodeDriverSupportNotFound ? "No Mali or PowerVR driver" : "PowerVR: driver error " + std::to_string(pvr->code_);
    return nullptr;
}
#endif

int list(const Source &source) {
    printf("%zu metrics supported.\n\nGPU:\n===================\n", source.names.size());
    for (size_t i = 0; i < source.names.size(); i++) printf("  %zu.\t%s\n", i + 1, source.names[i].c_str());
    return 0;
}

int capture(Source &source, int period, int count, const std::string &dir, const std::string &list) {
    std::vector<size_t> ids;
    for (const char *p = list.c_str(); *p;) {
        char *end = nullptr;
        const unsigned long id = strtoul(p, &end, 10);
        if (end == p || id == 0 || id > source.names.size() || (*end && *end != ',')) {
            fprintf(stderr, "Invalid metric list\n");
            return 2;
        }
        ids.push_back(id - 1);
        p = *end ? end + 1 : end;
    }
    std::string error;
    if (ids.empty() || !source.start(ids, error)) {
        fprintf(stderr, "Could not start monitoring realtime metrics. %s\n", error.c_str());
        return 1;
    }
    FILE *out = fopen((dir + "/realtime_results_" + std::to_string(time(nullptr)) + ".csv").c_str(), "w");
    if (!out) {
        fprintf(stderr, "Cannot create the output file: %s\n", strerror(errno));
        source.stop();
        return 1;
    }
    for (size_t id : ids) fprintf(out, "%s,", source.names[id].c_str());
    fputc('\n', out);
    fflush(out);

    int failures = 0, written = 0, result = 0;
    double next = seconds();
    while (!stopping && (count == 0 || written < count)) {
        next = std::fmax(next + period / 1000.0, seconds());
        while (!stopping) {
            const double left = next - seconds();
            if (left <= 0) break;
            usleep(useconds_t(std::fmin(left, 0.01) * 1e6));
            source.poll();
        }
        if (stopping) break;
        std::vector<double> values;
        if (!source.read(values)) {
            if (++failures < 25) continue;
            fprintf(stderr, "Could not get realtime metric values.\n");
            result = 1;
            break;
        }
        failures = 0;
        written++;
        for (double v : values) fprintf(out, "%.6g,", v);
        fputc('\n', out);
        if (fflush(out) != 0) {
            result = 1;
            break;
        }
    }
    fclose(out);
    source.stop();
    return result;
}

} // namespace

int main(int argc, char **argv) {
    struct sigaction action{};
    action.sa_handler = [](int) { stopping = 1; };
    sigaction(SIGINT, &action, nullptr);
    sigaction(SIGTERM, &action, nullptr);
    sigaction(SIGHUP, &action, nullptr);

    const std::string mode = argc > 1 ? argv[1] : "", command = argc > 2 ? argv[2] : "";
    if (mode == "--licenses") {
        fputs(third_party_notices, stdout);
        return 0;
    }
    if (mode != "r" || (command != "l" && command != "c")) {
        fprintf(stderr, "usage: gpuprobe r l | r c [-c COUNT] -p MS -o DIR IDS\n");
        return 2;
    }
    int period = 1000, count = 0;
    std::string dir = ".", ids;
    for (int i = 3; i < argc; i++) {
        const std::string arg = argv[i];
        if (arg == "-v") continue;
        if ((arg == "-p" || arg == "-c" || arg == "-o") && i + 1 < argc) {
            const char *value = argv[++i];
            if (arg == "-o") dir = value;
            else (arg == "-p" ? period : count) = atoi(value);
        } else {
            ids = arg;
        }
    }
    if (period < 10 || count < 0) return 2;

    std::string error;
    auto source = open_source(error);
    if (!source) {
        fprintf(stderr, "Could not get available realtime metrics. %s\n", error.c_str());
        return 1;
    }
    return command == "l" ? list(*source) : capture(*source, period, count, dir, ids);
}
