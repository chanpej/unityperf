import type { ComponentProps } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { emptyFrame } from '../lib/frame';
import { PerformanceOverview } from './PerformanceOverview';

function setup(overrides: Partial<ComponentProps<typeof PerformanceOverview>> = {}) {
  const frames = [
    emptyFrame({ fps: 60, cpuTimeMs: 10, gpuTimeMs: 4, usedMemMB: 500, drawCalls: 120 }),
    emptyFrame({ fps: 30, cpuTimeMs: 20, gpuTimeMs: 8, usedMemMB: 600, drawCalls: 200 }),
  ];
  const props = {
    frames, count: frames.length, start: 0, selected: 1, nodes: [], follow: true,
    busy: false, replay: false, connected: false,
    onConnect: vi.fn(), onExample: vi.fn(), onAdvanced: vi.fn(), onImport: vi.fn(),
    onSelect: vi.fn(), onFollow: vi.fn(), onScroll: vi.fn(),
    ...overrides,
  };
  render(<PerformanceOverview {...props} />);
  return props;
}

describe('PerformanceOverview', () => {
  it('稳定 60 FPS 不因累加舍入显示低于目标', () => {
    setup({ frames: Array.from({ length: 20 }, () => emptyFrame({ fps: 60 })), count: 20 });
    expect(screen.getByText('达到目标')).toBeInTheDocument();
    expect(screen.getByText('超预算帧占比').parentElement).toHaveTextContent('0.0%');
  });

  it('切换指标时更新主数值和单位，调整目标帧率时重新计算超预算占比', () => {
    setup();
    expect(screen.getByText('低于目标')).toBeInTheDocument();
    const slow = screen.getByText('超预算帧占比').parentElement;
    expect(slow).toHaveTextContent('50.0%');
    fireEvent.change(screen.getByRole('combobox', { name: '目标帧率' }), { target: { value: '30' } });
    expect(screen.getByText('达到目标')).toBeInTheDocument();
    expect(slow).toHaveTextContent('超预算帧占比0.0%');

    const metrics = within(screen.getByRole('group', { name: '图表指标' }));
    for (const [name, label, value] of [
      ['帧率', '平均帧率', '40.0FPS'],
      ['CPU', '平均 CPU 耗时', '15.00ms'],
      ['GPU', '平均 GPU 耗时', '6.00ms'],
      ['内存', '平均已用内存', '550.0MB'],
      ['渲染', '平均绘制调用', '160.0次'],
    ]) {
      const button = metrics.getByRole('button', { name });
      fireEvent.click(button);
      expect(button).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('heading', { name: label }).parentElement).toHaveTextContent(value);
    }
  });

  it('缺失 GPU 计数器或主线程采样时显示空状态', () => {
    setup({ frames: [emptyFrame()], count: 1, selected: 0 });
    fireEvent.click(screen.getByRole('button', { name: 'GPU' }));
    expect(screen.getByText('当前窗口没有GPU数据')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '平均 GPU 耗时' }).parentElement).toHaveTextContent('—ms');
    expect(screen.getByText('当前帧没有主线程调用数据')).toBeInTheDocument();
    expect(screen.queryByText(/达到目标|低于目标/)).not.toBeInTheDocument();
  });

  it('图表点击、拖动和方向键选帧时保留窗口偏移，显示帧号从 1 开始', () => {
    const { onSelect, onScroll, onFollow } = setup({
      frames: [emptyFrame(), emptyFrame(), emptyFrame()], start: 20, selected: 21, count: 100, follow: false,
    });
    const plot = screen.getByRole('slider', { name: '选择性能帧' });
    expect(plot).toHaveAttribute('aria-valuenow', '22');
    expect(screen.getByLabelText('当前帧')).toHaveValue('22');
    const { left, width } = plot.getBoundingClientRect();
    fireEvent.pointerMove(plot, { clientX: left });
    expect(within(plot).getByText('第 21 帧')).toBeInTheDocument();
    expect(onSelect).not.toHaveBeenCalled();
    fireEvent.pointerDown(plot, { clientX: left + width / 2 });
    fireEvent.pointerMove(plot, { clientX: left + width + 1, buttons: 1 });
    fireEvent.keyDown(plot, { key: 'ArrowLeft' });
    expect(onSelect).toHaveBeenNthCalledWith(1, 21);
    expect(onSelect).toHaveBeenNthCalledWith(2, 22);
    expect(onSelect).toHaveBeenNthCalledWith(3, 20);
    fireEvent.change(screen.getByLabelText('移动帧窗口'), { target: { value: '5' } });
    expect(onScroll).toHaveBeenCalledWith(5);
    fireEvent.click(screen.getByRole('button', { name: '跟随最新帧' }));
    expect(onFollow).toHaveBeenCalledOnce();
  });

  it('实时录制锁定历史帧时显示醒目的回到实时入口，End 键同样恢复跟随', () => {
    const { onFollow } = setup({ connected: true, follow: false, selected: 0 });
    const back = screen.getByRole('button', { name: '跟随最新帧' });
    expect(back).toHaveTextContent('回到实时');
    expect(back).toHaveAttribute('aria-pressed', 'false');
    fireEvent.click(back);
    fireEvent.keyDown(screen.getByRole('slider', { name: '选择性能帧' }), { key: 'End' });
    expect(onFollow).toHaveBeenCalledTimes(2);
  });

  it('跟随中显示实时状态，离线回放显示最新帧', () => {
    setup({ connected: true, follow: true });
    expect(screen.getByRole('button', { name: '跟随最新帧' })).toHaveTextContent('实时');
    expect(screen.getByRole('button', { name: '跟随最新帧' })).not.toHaveTextContent('回到实时');
  });

  it('离线回放的入口文字为最新帧', () => {
    setup({ connected: true, replay: true, follow: false, selected: 0 });
    expect(screen.getByRole('button', { name: '跟随最新帧' })).toHaveTextContent('最新帧');
  });

  const frames30 = (n: number) => Array.from({ length: n }, () => emptyFrame({ fps: 30 }));

  it('录制未满一个窗口时不显示拖动条，帧数据晚一次刷新也不会闪现', () => {
    // 状态已经到 150 帧，图表数据还是上一次读到的 144 帧。
    setup({ frames: frames30(144), count: 150, start: 0, selected: 149, windowStart: 0, windowSize: 150 });
    expect(screen.queryByLabelText('移动帧窗口')).not.toBeInTheDocument();
  });

  it('窗口已满并跟随最新帧时，帧数据晚到也让滑块停在最右侧', () => {
    setup({ frames: frames30(240), count: 306, start: 60, selected: 305, windowStart: 66, windowSize: 240 });
    const pan = screen.getByLabelText('移动帧窗口');
    expect(pan).toHaveAttribute('max', '66');
    expect(pan).toHaveValue('66');
  });

  it('窗口滚动时刻度停在固定帧号上并随曲线平移', () => {
    const props = {
      frames: frames30(240), count: 400, start: 159, selected: 398, nodes: [], follow: true,
      busy: false, replay: false, connected: true,
      onConnect: vi.fn(), onExample: vi.fn(), onAdvanced: vi.fn(), onImport: vi.fn(),
      onSelect: vi.fn(), onFollow: vi.fn(), onScroll: vi.fn(),
    };
    const plot = () => screen.getByRole('slider', { name: '选择性能帧' });
    const tick = (n: string) => within(plot()).getAllByText(n).find((e) => e.classList.contains('x-label'))!;
    const labels = () => Array.from(plot().querySelectorAll('.x-label')).map((e) => e.textContent);
    const { rerender } = render(<PerformanceOverview {...props} />);
    expect(labels()).toEqual(['200', '250', '300', '350']);
    const before = parseFloat(tick('200').style.left);
    rerender(<PerformanceOverview {...props} start={165} />);
    expect(labels()).toEqual(['200', '250', '300', '350', '400']);
    expect(parseFloat(tick('200').style.left)).toBeLessThan(before);
  });

  it('热点来自上一帧时按该帧标注帧号并计算占比', () => {
    setup({ selected: 1, nodesAt: 0, nodesPending: true,
      nodes: [{ name: 'Update', category: 'Scripts', totalMs: 5, selfMs: 5, calls: 1, gcAllocKB: 0 }] });
    expect(screen.getByRole('heading', { name: '热点函数' }).parentElement).toHaveTextContent('第 1 帧');
    expect(screen.getAllByRole('row')[1]).toHaveTextContent('50.0%');
    expect(screen.getByLabelText('当前帧')).toHaveValue('2');
  });

  it('热点按自身耗时或总耗时排序，按所选帧 CPU 时间计算占比，搜索忽略大小写', () => {
    setup({ nodes: [{
      name: 'PlayerLoop', category: 'Internal', totalMs: 16, selfMs: 1, calls: 1, gcAllocKB: 4,
      children: [{ name: 'Update', category: 'Scripts', totalMs: 15, selfMs: 15, calls: 2, gcAllocKB: 4 }],
    }] });
    const first = () => screen.getAllByRole('row')[1];
    expect(first()).toHaveTextContent('Update');
    expect(first()).toHaveTextContent('75.0%');
    fireEvent.click(screen.getByRole('button', { name: '总耗时' }));
    expect(first()).toHaveTextContent('PlayerLoop');
    expect(first()).toHaveTextContent('80.0%');
    fireEvent.change(screen.getByRole('searchbox', { name: '筛选函数' }), { target: { value: ' update ' } });
    expect(screen.queryByText('PlayerLoop')).not.toBeInTheDocument();
    expect(first()).toHaveTextContent('Update');
  });
});
