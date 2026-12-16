// UnityPerf's isolated GPU worker. RenderDoc 1.34 public replay API, no Qt.
#include <filesystem>
#include <fstream>
#include <thread>
#include <chrono>
#include <stdexcept>
#include <nlohmann/json.hpp>
#include "renderdoc_replay.h"
REPLAY_PROGRAM_MARKER()
namespace fs=std::filesystem;
using json=nlohmann::json;
static fs::path job;
std::string jobPath(const std::string& name) { return (job/name).u8string(); }
json readJob(const std::string& name) {
    std::ifstream in(job/name,std::ios::binary);
    return json::parse(in);
}
bool stopping() { return fs::exists(job/"stop") || !fs::exists(job); }
void publish(const std::string& name,const json& obj) {
    fs::path src=job/(name+".tmp");
    std::ofstream out(src,std::ios::binary);
    out.exceptions(std::ios::failbit|std::ios::badbit);
    out<<obj.dump(-1,' ',false,json::error_handler_t::replace);
    out.close();
    for(int i=0;i<10;++i) {
        std::error_code ec;
        fs::rename(src,job/name,ec);
        if(!ec) return;
        std::this_thread::sleep_for(std::chrono::milliseconds(20));
    }
    throw std::runtime_error("无法保存 GPU 分析结果");
}
void check(ResultDetails result,const std::string& op);
void addExtra(IReplayController*,const ActionDescription&,json&);
json analyzeDraw(IReplayController*,const ActionDescription&,const json&);
#include "replay.h"
#include "android.h"
#include "pixel_history.h"
#include "shader_debug.h"
#include "gpu_counters.h"

json analyzeDraw(IReplayController* ctrl,const ActionDescription& action,const json& request) {
    const auto tool=request.at("tool").get<std::string>();
    if(tool=="pixel") return pixelHistory(ctrl,action,request);
    if(tool=="shader") return shaderDebug(ctrl,action,request);
    if(tool=="counters") return gpuCounters(ctrl,action,request);
    throw std::runtime_error("未知 GPU 分析工具");
}
void check(ResultDetails result,const std::string& op) {
    if(!result.OK()) throw std::runtime_error(op+"："+result.Message().c_str());
}

void addExtra(IReplayController* ctrl,const ActionDescription& a,json& result) {
    const auto& file=ctrl->GetStructuredFile();
    for(const auto& e:a.events) {
        if(e.chunkIndex>=file.chunks.size()) continue;
        const auto* chunk=file.chunks[e.chunkIndex];
        result["apiEvents"].push_back({{"name",std::to_string(e.eventId)},{"value",chunk->name.c_str()}});
    }
    if(!(a.flags & (ActionFlags::Drawcall | ActionFlags::Dispatch))) return;
    const auto& pipe=ctrl->GetPipelineState();
    for(auto stage:{ShaderStage::Vertex,ShaderStage::Pixel,ShaderStage::Compute}) {
        if((stage==ShaderStage::Compute)!=bool(a.flags & ActionFlags::Dispatch)) continue;
        const auto* reflection=pipe.GetShaderReflection(stage);
        if(!reflection) continue;
        std::string text;
        for(const auto& src:reflection->debugInfo.files) {
            text+=src.contents.c_str();
            if(text.size()>512*1024) break;
        }
        if(text.empty()){
            auto pipeline=stage==ShaderStage::Compute?pipe.GetComputePipelineObject():pipe.GetGraphicsPipelineObject();
            text=ctrl->DisassembleShader(pipeline,reflection,"").c_str();
        }
        if(!text.empty()) result["shaders"].push_back({{"name",rdc_replay::label(stage)},{"value",text.substr(0,512*1024)}});
    }
    if(!(a.flags & ActionFlags::Drawcall) || !a.numIndices) return;
    const auto data=ctrl->GetPostVSData(0,0,MeshDataStage::VSOut);
    if(data.vertexResourceId==ResourceId() || data.vertexByteStride<16) return;
    result["meshTopology"]=rdc_replay::label(data.topology);
    const uint32_t count=std::min(data.numIndices,3072u);
    if(count==0) return;
    std::vector<uint32_t> ids;
    const auto stride=data.indexByteStride;
    if(stride && data.indexResourceId!=ResourceId()){
        if(stride!=1 && stride!=2 && stride!=4) return;
        auto indices=ctrl->GetBufferData(data.indexResourceId,data.indexByteOffset,count*stride);
        for(uint32_t i=0;i<count && (i+1)*stride<=indices.size();++i) {
            uint32_t id=0;
            std::memcpy(&id,indices.data()+i*stride,stride);
            int64_t vertex=int64_t(id)+data.baseVertex;
            if(vertex<0 || vertex>0xffffffffLL) return;
            ids.push_back(uint32_t(vertex));
        }
    } else for(uint32_t i=0;i<count;++i) ids.push_back(i);
    if(ids.empty()) return;
    uint64_t length=(uint64_t(*std::max_element(ids.begin(),ids.end()))+1)*data.vertexByteStride;
    if(length>32*1024*1024) return;
    auto buf=ctrl->GetBufferData(data.vertexResourceId,data.vertexByteOffset,length);
    for(auto id:ids){
        uint64_t offset=uint64_t(id)*data.vertexByteStride;
        if(offset+16>buf.size()) break;
        float pos[4];
        std::memcpy(pos,buf.data()+offset,16);
        if(!std::all_of(pos,pos+4,[](float v){return std::isfinite(v);})) break;
        result["mesh"].push_back({{"index",id},{"x",pos[0]},{"y",pos[1]},{"z",pos[2]},{"w",pos[3]}});
    }
}

int wmain(int argc,wchar_t** argv){
    if(argc!=3) return 2;
    job=argv[2];
    const bool android=std::wstring(argv[1])==L"capture";
    GlobalEnvironment env{};
    RENDERDOC_InitialiseReplay(env,{});
    int code=0;
    try {
        if(android) runAndroid(); else runReplay();
    } catch(const std::exception& e) {
        publish(android?"state.json":"index.json",{{"error",e.what()},{"message",e.what()},{"phase","error"}});
        code=1;
    }
    RENDERDOC_ShutdownReplay();
    return code;
}
