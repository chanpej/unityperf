/** 手机上报的英文指标名 → 界面名称。没有列出的指标直接显示原名。 */
const labels: Record<string, string> = {
  'GPU % Utilization': 'GPU 利用率',
  'Clocks / Second': 'GPU 频率',
  '% Shaders Busy': '着色器忙碌',
  '% Shaders Stalled': '着色器停顿',
  '% Shader ALU Capacity Utilized': 'ALU 容量利用率',
  '% Time ALUs Working': 'ALU 工作时间',
  '% Time EFUs Working': 'EFU 工作时间',
  '% Time Shading Fragments': '片元着色占比',
  '% Time Shading Vertices': '顶点着色占比',
  'ALU / Fragment': '每片元 ALU 指令',
  '% Instruction Cache Miss': '指令缓存未命中',
  '% Texture Fetch Stall': '纹理读取停顿',
  '% Texture L1 Miss': '纹理 L1 未命中',
  '% Texture L2 Miss': '纹理 L2 未命中',
  '% Texture Pipes Busy': '纹理管线忙碌',
  'Textures / Fragment': '每片元纹理采样',
  'Texture Memory Read BW (Bytes/Second)': '纹理读带宽',
  '% Non-Base Level Textures': '非 0 级 Mip 占比',
  '% Stalled on System Memory': '等待内存停顿',
  'GPU % Bus Busy': 'GPU 总线忙碌',
  'Read Total (Bytes/sec)': '总读带宽',
  'Write Total (Bytes/sec)': '总写带宽',
  'Vertex Memory Read (Bytes/Second)': '顶点读带宽',
  'SP Memory Read (Bytes/Second)': '着色器读带宽',
  'Vertices Shaded / Second': '着色顶点数',
  'Fragments Shaded / Second': '着色片元数',
  'Pre-clipped Polygons/Second': '提交三角形数',
  '% Prims Trivially Rejected': '图元剔除率',
  '% Prims Clipped': '图元裁剪率',
  'Average Polygon Area': '平均三角形面积',
  '% Vertex Fetch Stall': '顶点读取停顿',
  // Mali。百分比以 GPU 工作期间为分母，空闲时为 0。
  'GPU Active Cycles / Second': 'GPU 活动时钟',
  '% Shader Core Utilization': '着色核心利用率',
  '% Fragment Queue Utilization': '片元队列利用率',
  '% Non-Fragment Queue Utilization': '顶点/计算队列利用率',
  '% Tiler Utilization': 'Tiler 利用率',
  '% Fragment Shading': '片元着色时间',
  '% Non-Fragment Shading': '顶点/计算着色时间',
  '% Arithmetic Unit Utilization': '算术单元利用率',
  '% Texture Unit Utilization': '纹理单元利用率',
  '% Load/Store Unit Utilization': '读写单元利用率',
  '% Varying Unit Utilization': '插值单元利用率',
  '% Diverged Instructions': '分支发散指令',
  'Texture Cycles / Sample': '每次采样纹理周期',
  'Texture Samples / Second': '纹理采样数',
  'Load/Store Memory Read (Bytes/Second)': '读写单元读带宽',
  '% External Read Stall': '外部读停顿',
  '% External Write Stall': '外部写停顿',
  '% L2 Read Miss': 'L2 读未命中',
  'Input Primitives / Second': '输入图元数',
  'Visible Primitives / Second': '可见图元数',
  '% Primitives Visible': '可见图元占比',
  '% Primitives Culled by Sample Test': '过小图元剔除率',
  'Pixels / Second': '像素数',
  'Fragment Overdraw': '片元重绘倍数',
  '% Quads Killed by Early ZS': 'Early ZS 剔除率',
  // PowerVR。百分比在手机端加了“% ”前缀，查表时会去掉。
  'Renderer active': '渲染器忙碌',
  'Tiler active': 'Tiler 忙碌',
  'Geometry active': '几何忙碌',
  'Compute active': '计算忙碌',
  '2D active': '2D 忙碌',
  'Shader processing load': '着色器负载',
  'Processing load: pixel': '像素着色负载',
  'Processing load: vertex': '顶点着色负载',
  'Processing load: compute': '计算着色负载',
  'Register overload': '寄存器过载',
  'GPU memory interface load': 'GPU 内存接口负载',
  'Texturing active': '纹理单元忙碌',
  'Texture filter load': '纹理过滤负载',
  'Texture filter input load': '纹理过滤输入负载',
  'Texture overload': '纹理过载',
  'Tiler triangle load': 'Tiler 三角形负载',
  'ISP triangle load': 'ISP 三角形负载',
  'Triangles input / Second': '输入三角形数',
  'Triangles output / Second': '输出三角形数',
  'Shaded vertices / Second': '着色顶点数',
  'Shaded pixels / Second': '着色像素数',
  'Output pixels / Second': '输出像素数',
  // iPhone。利用率沿用上面的名称。
  'GPU Memory (Bytes)': 'GPU 内存占用',
  'Display Frames / Second': '屏幕刷新率',
};

/** 各家 GPU 默认显示、并写在轨道按钮上的指标，按顺序取第一个有的。 */
export const primaryMetrics = ['GPU % Utilization', 'GPU Active Cycles / Second', '% Renderer active', 'Renderer active'];

export const gpuMetricLabel = (name: string) => labels[name] ?? labels[name.replace(/^% /, '')] ?? name;
export const isPercent = (name: string) => name.includes('%');

const short = (value: number) => Number(value.toPrecision(3)).toString();

function scaled(value: number, units: string[]) {
  let at = 0;
  while (Math.abs(value) >= 1000 && at < units.length - 1) { value /= 1000; at++; }
  return `${short(value)} ${units[at]}`.trim();
}

export function formatGpuMetric(name: string, value: number | null | undefined): string {
  if (value == null) return '—';
  if (isPercent(name)) return `${short(value)}%`;
  if (name === 'Clocks / Second' || name === 'GPU Active Cycles / Second') return `${Math.round(value / 1e6)} MHz`;
  if (name === 'GPU Memory (Bytes)') return `${(value / 1048576).toFixed(0)} MB`;
  if (name === 'Display Frames / Second') return `${short(value)} FPS`;
  if (/bytes ?\/ ?sec/i.test(name)) return scaled(value, ['B/s', 'KB/s', 'MB/s', 'GB/s']);
  if (/\/ ?second$/i.test(name)) return `${scaled(value, ['', 'K', 'M', 'G'])}/s`;
  return short(value);
}
