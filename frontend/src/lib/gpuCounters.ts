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
};

export const gpuMetricLabel = (name: string) => labels[name] ?? name;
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
  if (name === 'Clocks / Second') return `${Math.round(value / 1e6)} MHz`;
  if (/bytes\/sec/i.test(name)) return scaled(value, ['B/s', 'KB/s', 'MB/s', 'GB/s']);
  if (/\/ ?second$/i.test(name)) return `${scaled(value, ['', 'K', 'M', 'G'])}/s`;
  return short(value);
}
