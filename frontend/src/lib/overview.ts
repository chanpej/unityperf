import type { FrameData, SampleNode } from '../types';

export const metrics = [
  { name: '帧率', label: '平均帧率', unit: 'FPS', color: '#13ac72', read: (f: FrameData) => f.fps },
  { name: 'CPU', label: '平均 CPU 耗时', unit: 'ms', color: '#007aff', read: (f: FrameData) => f.cpuTimeMs },
  { name: 'GPU', label: '平均 GPU 耗时', unit: 'ms', color: '#8957d9', read: (f: FrameData) => f.gpuTimeMs },
  { name: '内存', label: '平均已用内存', unit: 'MB', color: '#008ba7', read: (f: FrameData) => f.usedMemMB },
  { name: '渲染', label: '平均绘制调用', unit: '次', color: '#d36f15', read: (f: FrameData) => f.drawCalls },
] as const;

export function overviewStats(frames: FrameData[], index: number, target: number) {
  const samples = frames.map(metrics[index].read).map(x =>
    Number.isFinite(x) && (x > 0 || (index === 4 && x === 0)) ? x : null);
  const values = samples.filter((x): x is number => x !== null);
  const times = frames.filter(f => f.fps > 0 && Number.isFinite(f.fps)).map(f => 1000 / f.fps).sort((a,b) => a-b);
  const duration = times.reduce((s, t) => s + t, 0);
  const fps = duration ? times.length * 1000 / duration : null;
  // 逐帧累加会产生舍入误差，避免稳定的目标帧率被误判为未达标。
  const meetsTarget = fps !== null && fps >= target * (1 - Number.EPSILON * times.length);
  const peak = Math.max(...values, 1);
  const unit = 10 ** Math.floor(Math.log10(peak / 3));
  const step = ([1, 1.5, 2, 2.5, 3, 4, 5, 6, 7, 8, 10].find(k => k * unit * 3 >= peak) ?? 10) * unit;
  return {
    samples, fps, meetsTarget, top: step * 3,
    average: index === 0 ? fps : values.length ? values.reduce((s,x) => s+x, 0) / values.length : null,
    low: times.length ? 1000 / times[times.length - 1] : null,
    mean: times.length ? duration / times.length : null,
    p95: times.length ? times[Math.ceil(times.length * .95) - 1] : null,
    slow: times.length ? 100 * times.filter(t => t > 1000 / target).length / times.length : null,
  };
}

export function hotFunctions(nodes: SampleNode[]) {
  // Flatten repeated calls, but do not count inclusive time twice in recursive stacks.
  const sums = new Map<string, SampleNode>();
  const active = new Set<string>();
  const walk = (rows: SampleNode[]) => {
    for (const node of rows) {
      const id = JSON.stringify([node.category, node.name]);
      const row = sums.get(id) ?? {name:node.name, category:node.category, calls:0, selfMs:0, totalMs:0, gcAllocKB:0};
      const nested = active.has(id);
      row.selfMs += node.selfMs;
      row.calls += node.calls;
      if (!nested) {
        row.totalMs += node.totalMs;
        row.gcAllocKB += node.gcAllocKB;
        active.add(id);
      }
      sums.set(id, row);
      if (node.children?.length) walk(node.children);
      if (!nested) active.delete(id);
    }
  };
  walk(nodes);
  return Array.from(sums.values());
}
