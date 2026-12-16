import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import type { ComponentProps } from 'react';
import { ProfilerView } from './ProfilerView';
import { CpuTimeline } from './CpuTimeline';
import { CpuLeftHeavy } from './CpuLeftHeavy';
import { ScreenFilmstrip } from './ScreenFilmstrip';
import { EnergyPanel } from './EnergyPanel';
import { emptyFrame } from '../lib/frame';
import { BAR_H, RULER_H, THREAD_LABEL_W } from '../lib/cpuTimeline';
import type { CpuTimelineFrame, FrameData, HeavyProfile, SampleNode } from '../types';

const noop = () => {};
const frameAt = (i: number) => emptyFrame({ frameIndex: 100 + i, fps: 60, cpuTimeMs: 16 });
const sample = { name: 'PlayerLoop', category: 'Scripts', startMs: 0, totalMs: 8, selfMs: 8, calls: 1, gcAllocKB: 0 };
const timelinePage = (frameIndex: number): CpuTimelineFrame[] => [{
  frameIndex, selected: true, offsetMs: 0, durationMs: 16,
  threads: [{ id: 'main', name: `Main Thread ${frameIndex}`, offsetMs: 0, samples: [sample] }],
}];
const lanes = () => screen.getByTestId('cpu-timeline-threads').textContent;

// 实时录制时总帧数每 200ms 增加一次，选中帧跟着最新帧走；帧摘要和线程数据都要异步读取。
describe('实时录制时 Timeline 不闪烁', () => {
  it('新帧泳道到达前保留上一帧，同一时间只发一个请求且序号与帧号一致', async () => {
    const pending: { index: number; frameIndex: number; resolve: () => void }[] = [];
    // 与后端一致：序号和帧号对不上时返回空。
    const getTimeline = vi.fn((index: number, frameIndex: number) => new Promise<CpuTimelineFrame[]>((resolve) => {
      pending.push({ index, frameIndex, resolve: () => resolve(frameIndex === 100 + index ? timelinePage(frameIndex) : []) });
    }));
    const getFrame = vi.fn(async (index: number) => frameAt(index));
    const fetchRange = vi.fn(async (offset: number, limit: number) => Array.from({ length: limit }, (_, i) => frameAt(offset + i)));
    const props: ComponentProps<typeof ProfilerView> = {
      fetchRange, getFrame, getTimeline, recording: true, connected: true,
      onClear: noop, onToggleRecord: noop, onPause: noop, onImport: noop,
    };
    const answer = async () => {
      const next = pending.shift();
      expect(next).toBeDefined();
      await act(async () => next!.resolve());
    };

    const { rerender } = render(<ProfilerView {...props} totalCount={10} revision={10} />);
    await waitFor(() => expect(getFrame).toHaveBeenLastCalledWith(9));
    await userEvent.click(screen.getByRole('tab', { name: 'Timeline' }));
    await waitFor(() => expect(pending).toHaveLength(1));
    await answer();
    expect(lanes()).toBe('Main Thread 109');

    rerender(<ProfilerView {...props} totalCount={11} revision={11} />);
    expect(lanes()).toBe('Main Thread 109');
    await waitFor(() => expect(getFrame).toHaveBeenLastCalledWith(10));
    await waitFor(() => expect(pending).toHaveLength(1));
    expect(lanes()).toBe('Main Thread 109');
    expect(screen.getByTestId('cpu-timeline-footer')).not.toHaveTextContent('此帧暂无带时间戳的 CPU 采样');

    // 请求未返回时继续刷新：不追加请求，画面保持不变。
    rerender(<ProfilerView {...props} totalCount={12} revision={12} />);
    await waitFor(() => expect(getFrame).toHaveBeenLastCalledWith(11));
    rerender(<ProfilerView {...props} totalCount={13} revision={13} />);
    await waitFor(() => expect(getFrame).toHaveBeenLastCalledWith(12));
    expect(pending).toHaveLength(1);
    expect(lanes()).toBe('Main Thread 109');

    await answer();
    expect(lanes()).toBe('Main Thread 110');
    await waitFor(() => expect(pending).toHaveLength(1));
    expect(pending[0]).toMatchObject({ index: 12, frameIndex: 112 });
    await answer();
    expect(lanes()).toBe('Main Thread 112');
    for (const [index, frameIndex] of getTimeline.mock.calls) expect(frameIndex).toBe(100 + index);
    expect(getTimeline).toHaveBeenCalledTimes(3);
  });

  it('出帧暂停时继续补读最新帧，补齐后续邻帧', async () => {
    let calls = 0;
    const getTimeline = vi.fn(async (index: number, frameIndex: number) => {
      calls++;
      return [{ ...timelinePage(frameIndex)[0], threads: [{ id: 'main', name: `Main Thread ${frameIndex} v${calls}`, offsetMs: 0, samples: [sample] }] }];
    });
    const props: ComponentProps<typeof ProfilerView> = {
      fetchRange: async (offset: number, limit: number) => Array.from({ length: Math.min(limit, 10 - offset) }, (_, i) => frameAt(offset + i)),
      getFrame: async (index: number) => frameAt(index), getTimeline, recording: true, connected: true,
      onClear: noop, onToggleRecord: noop, onPause: noop, onImport: noop,
    };
    render(<ProfilerView {...props} totalCount={10} revision={10} />);
    await waitFor(() => expect(screen.getByRole('tab', { name: 'Timeline' })).toBeInTheDocument());
    await userEvent.click(screen.getByRole('tab', { name: 'Timeline' }));
    await waitFor(() => expect(lanes()).toBe('Main Thread 109 v1'));
    await waitFor(() => expect(lanes()).toBe('Main Thread 109 v2'), { timeout: 1500 });
    for (const [index, frameIndex] of getTimeline.mock.calls) expect([index, frameIndex]).toEqual([9, 109]);
  });

  it('跟随实时切到新帧时悬停提示不消失，暂停查看时切帧仍会收起提示', () => {
    const tree: SampleNode[] = [{
      name: 'Main Thread', category: 'Internal', totalMs: 10, selfMs: 1, calls: 1, gcAllocKB: 0, startMs: 0,
      children: [{ name: 'BehaviourUpdate', category: 'Scripts', totalMs: 3, selfMs: 3, calls: 1, gcAllocKB: 0, startMs: 2 }],
    }];
    const frame = (frameIndex: number) => emptyFrame({ frameIndex, cpuTimeMs: 16.4, mainThreadMs: 14 });
    const hoverBar = () => {
      const plot = screen.getByTestId('cpu-timeline-plot');
      Object.defineProperty(plot, 'clientWidth', { configurable: true, get: () => 400 });
      Object.defineProperty(plot, 'clientHeight', { configurable: true, get: () => 180 });
      plot.getBoundingClientRect = () => ({ x: 0, y: 0, top: 0, left: 0, right: 400, bottom: 180, width: 400, height: 180, toJSON: () => ({}) });
      fireEvent.pointerMove(plot, { clientX: THREAD_LABEL_W + 50, clientY: RULER_H + 4 + BAR_H + 3 });
    };

    const live = render(<CpuTimeline frame={frame(3)} hierarchy={tree} live />);
    hoverBar();
    expect(screen.getByRole('tooltip')).toHaveTextContent('BehaviourUpdate');
    live.rerender(<CpuTimeline frame={frame(4)} hierarchy={tree} live />);
    expect(screen.getByRole('tooltip')).toHaveTextContent('BehaviourUpdate');
    live.unmount();

    const paused = render(<CpuTimeline frame={frame(3)} hierarchy={tree} />);
    hoverBar();
    expect(screen.getByRole('tooltip')).toBeInTheDocument();
    paused.rerender(<CpuTimeline frame={frame(4)} hierarchy={tree} />);
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  });
});

describe('概览读取帧窗口失败', () => {
  it('错误提示保持到下一次成功读取，刷新期间不在提示和图表之间来回切换', async () => {
    const overview = { connected: true, replay: false, busy: false, onConnect: noop, onExample: noop, onAdvanced: noop, onImport: noop };
    const pending: (() => void)[] = [];
    let fail = true;
    const fetchRange = vi.fn((offset: number, limit: number) => fail
      ? Promise.reject(new Error('offline'))
      : new Promise<FrameData[]>((resolve) => pending.push(() => resolve(Array.from({ length: limit }, (_, i) => frameAt(offset + i))))));
    const props: ComponentProps<typeof ProfilerView> = {
      overview, fetchRange, recording: true, connected: true,
      onClear: noop, onToggleRecord: noop, onPause: noop, onImport: noop,
    };
    const { rerender } = render(<ProfilerView {...props} totalCount={50} revision={50} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('暂时无法读取当前帧窗口');
    fail = false;
    rerender(<ProfilerView {...props} totalCount={51} revision={51} />);
    await waitFor(() => expect(pending).toHaveLength(1));
    expect(screen.getByRole('alert')).toHaveTextContent('暂时无法读取当前帧窗口');
    expect(screen.queryByText('正在读取性能帧…')).not.toBeInTheDocument();
    await act(async () => pending[0]());
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
});

describe('实时录制时其他面板不闪烁', () => {
  it('Left Heavy 跟随最新帧时保留上一次汇总，只发一个请求，输入中的范围不被刷新覆盖', async () => {
    const hot = { name: 'Hot.Update', category: 'Scripts', calls: 1, totalMs: 4, selfMs: 4 };
    const pending: { start: number; resolve: () => void }[] = [];
    const load = vi.fn((start: number, end: number) => new Promise<HeavyProfile>((resolve) => pending.push({ start, resolve: () => resolve({
      firstFrame: 100 + start, lastFrame: 100 + end, frameCount: end - start + 1,
      threads: [{ id: 'main', name: 'Main Thread', roots: [hot], functions: [hot] }],
    }) })));
    const props = { totalFrames: 20, load, onSelectRange: vi.fn() };
    const answer = async () => { const next = pending.shift()!; await act(async () => next.resolve()); };
    const { rerender } = render(<CpuLeftHeavy {...props} range={{ start: 9, end: 9 }} />);
    await answer();
    expect(screen.getByText(/#109–#109/)).toBeInTheDocument();

    rerender(<CpuLeftHeavy {...props} range={{ start: 10, end: 10 }} />);
    rerender(<CpuLeftHeavy {...props} range={{ start: 11, end: 11 }} />);
    expect(screen.queryByText('正在汇总采样…')).not.toBeInTheDocument();
    expect(screen.getByRole('table', { name: '函数汇总' })).toBeInTheDocument();
    expect(load).toHaveBeenCalledTimes(2);
    await answer();
    expect(screen.getByText(/#110–#110/)).toBeInTheDocument();
    expect(pending.map(({ start }) => start)).toEqual([11]);
    await answer();
    expect(screen.getByText(/#111–#111/)).toBeInTheDocument();

    const first = screen.getByRole('spinbutton', { name: '起始帧序号' });
    first.focus();
    fireEvent.change(first, { target: { value: '3' } });
    rerender(<CpuLeftHeavy {...props} range={{ start: 12, end: 12 }} />);
    expect(screen.getByRole('spinbutton', { name: '起始帧序号' })).toHaveValue(3);
    expect(screen.getByRole('spinbutton', { name: '结束帧序号' })).toHaveValue(13);
  });

  it('画面轨道跟随最新帧时，选中帧大图不会在两次取图之间消失', async () => {
    const shot = (frame: number) => ({ id: String(frame), frame, image: 'aW1hZ2U=', deltaMs: 4, captureMs: 0, streamed: true });
    const fetchStrip = vi.fn(async (_offset: number, _count: number, selected: number) => ({
      enabled: true, available: true, error: '', thumbnails: [shot(selected)], selected: shot(selected),
    }));
    const props = { fetchStrip, setCapture: vi.fn(), connected: true, start: 0, count: 20, onSelect: vi.fn(), follow: true };
    const { rerender } = render(<ScreenFilmstrip {...props} selected={12} />);
    fireEvent.click(screen.getByRole('button', { name: '画面轨道' }));
    await waitFor(() => expect(fetchStrip).toHaveBeenCalledWith(0, 20, 12));
    fireEvent.click(await screen.findByRole('button', { name: '预览选中帧' }));
    expect(screen.getByAltText('选中帧附近的手机画面')).toBeInTheDocument();
    rerender(<ScreenFilmstrip {...props} selected={13} />);
    expect(screen.getByAltText('选中帧附近的手机画面')).toBeInTheDocument();
    rerender(<ScreenFilmstrip {...props} selected={13} follow={false} />);
    expect(screen.queryByAltText('选中帧附近的手机画面')).not.toBeInTheDocument();
  });

  it('功耗读数跟随最新帧时显示最近一个有效采样', async () => {
    const bin = (value: number | null) => ({ values: [value, null], durationMs: 16, coveredMs: value == null ? 0 : 16, name: 'WeChat', pid: 7, seconds: 1, segment: 1 });
    const api = { processes: vi.fn(), set: vi.fn(), read: vi.fn().mockResolvedValue({ enabled: true, samples: 1, bins: [bin(2), bin(null), bin(null)] }) };
    const props = { api, start: 0, count: 3, selected: 2, range: null, onRange: vi.fn(), onSelect: vi.fn(), onWheel: vi.fn(), replay: false };
    const { rerender } = render(<EnergyPanel {...props} follow />);
    expect(await screen.findByText('2 分')).toBeInTheDocument();
    expect(screen.queryByText('—')).not.toBeInTheDocument();
    rerender(<EnergyPanel {...props} />);
    expect(screen.getByText('—')).toBeInTheDocument();
  });
});

describe('多轨图表随实时录制刷新', () => {
  it('窗口未满时选中线和图例读数不会在帧数据读回前消失', async () => {
    const pending: { offset: number; limit: number; resolve: () => void }[] = [];
    let total = 10;
    const chartFrame = (i: number) => emptyFrame({ frameIndex: 100 + i, fps: 60, cpuTimeMs: 16, cpuScriptsMs: 4, cpuRenderingMs: 5, mainThreadMs: 14 });
    const fetchRange = vi.fn((offset: number, limit: number) => new Promise<FrameData[]>((resolve) => {
      const count = Math.max(0, Math.min(limit, total - offset));
      pending.push({ offset, limit, resolve: () => resolve(Array.from({ length: count }, (_, i) => chartFrame(offset + i))) });
    }));
    const props: ComponentProps<typeof ProfilerView> = {
      fetchRange, getFrame: async (i: number) => chartFrame(i), recording: true, connected: true,
      onClear: noop, onToggleRecord: noop, onPause: noop, onImport: noop,
    };
    const readings = () => Array.from(screen.getByTestId('profiler-chart-cpu').querySelectorAll('.profiler-legend-val'), (el) => el.textContent);
    const answer = async () => { const next = pending.shift()!; await act(async () => next.resolve()); };
    const { rerender } = render(<ProfilerView {...props} totalCount={10} revision={10} />);
    await answer();
    const shown = readings();
    expect(shown.some((text) => text !== '—')).toBe(true);
    total = 11;
    rerender(<ProfilerView {...props} totalCount={11} revision={11} />);
    expect(readings()).toEqual(shown);
    await answer();
    expect(readings()).toEqual(shown);
  });
});
