import { describe, expect, it } from 'vitest';
import { emptyFrame } from './frame';
import { hotFunctions, overviewStats } from './overview';

describe('overviewStats', () => {
  it.each([30, 60, 90, 120])('恰好 %i FPS 时达标，实际略低时不达标', target => {
    const steady = (fps: number) => Array.from({ length: 20 }, () => emptyFrame({ fps }));
    expect(overviewStats(steady(target), 0, target)).toMatchObject({ meetsTarget: true, slow: 0 });
    expect(overviewStats(steady(target - 0.001), 0, target)).toMatchObject({ meetsTarget: false, slow: 100 });
  });

  it('按总时长计算帧率，按帧耗时排序取 P95，恰好达到目标的帧不算超预算', () => {
    // 20 个有效帧共 250 ms，耗时依次为 50、20 和 18 个 10 ms。
    const frames = [20, 50, ...Array(18).fill(100), 0, -1, NaN, Infinity]
      .map(fps => emptyFrame({ fps }));
    const stats = overviewStats(frames, 0, 50);
    expect(stats).toMatchObject({ fps: 80, average: 80, low: 20, mean: 12.5, p95: 20, slow: 5 });
    expect(stats.samples.slice(-4)).toEqual([null, null, null, null]);
    expect(stats.top).toBeGreaterThanOrEqual(100);
    expect(overviewStats(frames, 0, 60).slow).toBe(10);
  });

  it('保留缺失采样的位置，均值只计算有效值，绘制调用允许为零', () => {
    const frames = [
      emptyFrame({ gpuTimeMs: 4, drawCalls: 0 }),
      emptyFrame({ gpuTimeMs: 0, drawCalls: -1 }),
      emptyFrame({ gpuTimeMs: 8, drawCalls: 20 }),
    ];
    expect(overviewStats(frames, 2, 60)).toMatchObject({ samples: [4, null, 8], average: 6 });
    expect(overviewStats(frames, 4, 60)).toMatchObject({ samples: [0, null, 20], average: 10 });
  });

  it('没有有效数据时统计为空，图表仍有可用的纵轴范围', () => {
    for (const frames of [[], [emptyFrame()]]) {
      const stats = overviewStats(frames, 0, 60);
      expect(stats).toMatchObject({ fps: null, average: null, low: null, mean: null, p95: null, slow: null });
      expect(stats.top).toBeGreaterThan(0);
      expect(Number.isFinite(stats.top)).toBe(true);
    }
  });
});

describe('hotFunctions', () => {
  it('递归调用累加自身耗时和次数，总耗时与 GC 只计最外层，独立分支仍累加', () => {
    const visit = { name: 'Visit', category: 'Scripts', calls: 1, totalMs: 2, selfMs: 2, gcAllocKB: 1 };
    const rows = hotFunctions([
      {
        ...visit, totalMs: 8, selfMs: 1, gcAllocKB: 4,
        children: [
          { ...visit, name: 'Walk', totalMs: 5, selfMs: 3, gcAllocKB: 2, children: [visit] },
          visit,
        ],
      },
      visit,
      { ...visit, category: 'Physics' },
    ]);
    expect(rows).toHaveLength(3);
    expect(rows).toContainEqual({ ...visit, calls: 4, totalMs: 10, selfMs: 7, gcAllocKB: 5 });
    expect(rows).toContainEqual({ ...visit, name: 'Walk', totalMs: 5, selfMs: 3, gcAllocKB: 2 });
    expect(rows).toContainEqual({ ...visit, category: 'Physics' });
  });
});
