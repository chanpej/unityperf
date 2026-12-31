import { expect, it } from 'vitest';
import { formatGpuMetric, gpuMetricLabel, primaryMetrics } from './gpuCounters';
import { memoryRowLabel, memorySourceLabel } from './memorySource';

it('iPhone 的 GPU 指标有中文名和单位', () => {
  expect(primaryMetrics).toContain('GPU % Utilization');
  expect(['GPU % Utilization', '% Renderer active', '% Tiler active', 'GPU Memory (Bytes)', 'Display Frames / Second'].map(gpuMetricLabel))
    .toEqual(['GPU 利用率', '渲染器忙碌', 'Tiler 忙碌', 'GPU 内存占用', '屏幕刷新率']);
  expect(formatGpuMetric('GPU Memory (Bytes)', 256 * 1048576)).toBe('256 MB');
  expect(formatGpuMetric('Display Frames / Second', 30)).toBe('30 FPS');
});

it('区分 iPhone 和安卓的进程内存', () => {
  expect(memorySourceLabel({ source: 'pss', target: 'iPhone · com.a.game PID 41' })).toBe('iPhone 进程内存');
  expect(memorySourceLabel({ source: 'pss', target: 'com.a.game PID 41' })).toBe('Android PSS');
  expect(memorySourceLabel({ source: 'snap', target: 'Memory' })).toBe('Unity 快照');
  expect(memoryRowLabel('Footprint')).toContain('内存占用');
  expect(memoryRowLabel('Java Heap')).toBe('Java Heap');
});
