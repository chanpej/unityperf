import type { PhoneInfo } from '../bindings/unityperf/services/models';

// 与 Go 后端结构对应的前端类型（结构化兼容 bindings 生成的类）。

export interface FrameData {
  frameIndex: number;
  timestampMs: number;
  fps: number;
  cpuTimeMs: number;
  gpuTimeMs: number;
  mainThreadMs: number;
  renderMs: number;
  gcAllocKB: number;
  usedMemMB: number;
  reservedMB: number;
  drawCalls: number;
  setPassCalls: number;
  batches: number;
  triangles: number;
  vertices: number;
  cpuRenderingMs: number;
  cpuScriptsMs: number;
  cpuPhysicsMs: number;
  cpuAnimationMs: number;
  cpuGcMs: number;
  cpuLightingMs?: number;
  cpuVsyncMs: number;
  cpuUiMs: number;
  cpuOthersMs: number;
  gcUsedMB: number;
  gcReservedMB: number;
  gfxUsedMB: number;
  gfxReservedMB: number;
  audioUsedMB: number;
  videoUsedMB: number;
  profilerUsedMB: number;
  profilerReservedMB: number;
  systemUsedMB: number;
  /** Unity Editor Memory 模块的 committed 与资源统计。 */
  committedMemMB: number;
  textureMemMB: number;
  meshMemMB: number;
  materialCount: number;
  objectCount: number;
  textureCount: number;
  meshCount: number;
  gameObjectCount: number;
  sceneObjectCount: number;
  materialMemMB: number;
  animationClipMemMB: number;
  animationClipCount: number;
  assetCount: number;
  gcAllocationFrameCount: number;
  gcAllocatedFrameKB: number;
  /** 位掩码：当前帧由采集源实际提供的 Memory 计数器；旧采集不带该字段。 */
  memoryCounterMask?: number;
  shadowCasters: number;
  playingSources: number;
  audioVoices: number;
  activeRigidbodies: number;
  colliders: number;
  uiBatches: number;
  uiVertices: number;
}

export interface CpuThreadSamples {
  id: string;
  name: string;
  offsetMs: number;
  samples: SampleNode[];
}

export interface CpuTimelineFrame {
  frameIndex: number;
  offsetMs: number;
  durationMs: number;
  selected: boolean;
  threads: CpuThreadSamples[];
}

export interface FrameRange {
  start: number;
  end: number;
}

export interface HeavySample {
  name: string;
  category: string;
  calls: number;
  totalMs: number;
  selfMs: number;
  children?: HeavySample[];
}

export interface HeavyProfile {
  firstFrame: number;
  lastFrame: number;
  frameCount: number;
  threads: { id: string; name: string; roots: HeavySample[]; functions: HeavySample[] }[] | null;
}

export interface SampleNode {
  name: string;
  category: string;
  totalMs: number;
  selfMs: number;
  calls: number;
  gcAllocKB: number;
  /** 相对本帧起点的开始时间（ms），Timeline 用；缺省时按子节点顺序排布。 */
  startMs?: number;
  callstack?: string[];
  children?: SampleNode[];
}

export interface Stats {
  frameCount: number;
  avgFps: number;
  minFps: number;
  maxFps: number;
  avgCpuMs: number;
  p95CpuMs: number;
  maxCpuMs: number;
  avgDrawCalls: number;
  maxDrawCalls: number;
  totalGcKb: number;
  lastUsedMb: number;
}

export interface Handshake {
  deviceName: string;
  deviceModel: string;
  os: string;
  unityVersion: string;
  appVersion: string;
  profilerStreamVersion?: number;
  deepProfilerSupported?: boolean;
  managedCallstacksSupported?: boolean;
}

export interface PlayerInfo {
  ip: string;
  port: number;
  flags: number;
  guid: string;
  id: string;
  debug: boolean;
  packageName: string;
  projectName: string;
  /** "adb" USB 端口转发。 */
  transport?: string;
  serial?: string;
}

export interface Status {
  logCount?: number;
  logsDropped?: number;
  connected: boolean;
  /** 采集通道：固定为 "profiler"（Unity Editor Profiler 协议）。 */
  mode: string;
  /** "adb" 表示 USB adb forward。 */
  transport?: string;
  device: Handshake;
  totalFrames: number;
  retained: number;
  /** 检测到的 Unity 版本是否为受支持的 2022.x。 */
  unitySupported: boolean;
  /** 为 true 时写入新帧；false 表示暂停抓取。 */
  recording?: boolean;
  /** 当前数据来自的存档路径；实时采集时为空。 */
  sourceFile?: string;
  deepProfiling?: boolean;
  callStacks?: boolean;
  deepProfilerSupported?: boolean;
  managedCallstacksSupported?: boolean;
  /** 最近一次采集异常中断的原因；正常断开、自动重连或未出错时为空。 */
  lastError?: string;
  /** 正在建立用户发起的连接，断开操作会取消它。 */
  connecting?: boolean;
  /** 有实时录制还没有完整导出，新建连接会清空它。 */
  unsaved?: boolean;
  /** 当前录制所用的手机，录制时没有连接 ADB 则为空。 */
  phone?: PhoneInfo | null;
  /** 游戏把 Profiler 连接掐掉后，正在等回到前台自动重连。 */
  reconnecting?: boolean;
  /** 会话里是否有可导出的原始 Profiler 数据流。 */
  hasRaw?: boolean;
}

export interface TickEvent {
  totalFrames: number;
  retained: number;
  connected: boolean;
  recording?: boolean;
}

export interface FilesDroppedEvent {
  paths: string[] | null;
}

/** 网页版的宿主页面或链接参数要求打开一份录制。 */
export interface OpenCaptureEvent {
  path?: string;
  error?: string;
}

export interface ExportProgressEvent {
  path: string;
  percent: number;
}

export interface ImportProgressEvent {
  phase: 'read' | 'parse' | string;
  done: number;
  total: number;
  percent: number;
  fileName: string;
}

export type ProfilerModuleId =
  | 'cpu'
  | 'gpu'
  | 'rendering'
  | 'memory'
  | 'audio'
  | 'video'
  | 'physics'
  | 'ui';
