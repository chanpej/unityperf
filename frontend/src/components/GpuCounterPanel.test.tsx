import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { formatGpuMetric, gpuMetricLabel } from '../lib/gpuCounters';
import { GpuCounterPanel, gpuTrackState, shownMetrics, type GpuCounterWindow } from './GpuCounterPanel';

const metrics = ['% Shaders Busy', 'Clocks / Second', 'GPU % Utilization'];
const recorded: GpuCounterWindow = { enabled: false, serial: 'USB1', preset: 'core', gpu: 'Adreno 616', status: '', failed: false, samples: 3,
  metrics, latest: [55, 585e6, 72.4], series: [], sampleAxis: false, historyMaxMs: 0, windowStartMs: 0 };

let chartHost: HTMLDivElement, controlHost: HTMLSpanElement;
beforeEach(() => {
  localStorage.clear();
  chartHost = document.body.appendChild(document.createElement('div'));
  controlHost = document.body.appendChild(document.createElement('span'));
});
afterEach(() => { cleanup(); chartHost.remove(); controlHost.remove(); });

function setup(view: GpuCounterWindow, replay = false) {
  const state = { view };
  const api = {
    read: vi.fn(async (_s: number, _c: number, _p: number, names: string[]) => ({
      ...state.view, series: names.map(metric => ({ metric, values: [10, 20, null] })) })),
    set: vi.fn(async (on: boolean) => { state.view = { ...state.view, enabled: on, status: on ? '采集中' : '' }; }),
    devices: vi.fn(async () => [{ serial: 'USB1', model: 'PCGM00' }]),
    presets: vi.fn(async () => [{ id: 'core', name: '综合' }, { id: 'bandwidth', name: '带宽' }]),
  };
  render(<GpuCounterPanel api={api} start={5} count={3} selected={6} range={{ start: 5, end: 7 }} onRange={vi.fn()} onSelect={vi.fn()}
    onWheel={vi.fn()} replay={replay} chartHost={chartHost} controlHost={controlHost} />);
  return api;
}
const open = async () => { await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^GPU 硬件/ })); }); };

it('shows utilization first and remembers the curves picked', async () => {
  const api = setup(recorded, true);
  await screen.findByLabelText('GPU 利用率曲线');
  await waitFor(() => expect(screen.getByText('可见选区 · 平均 15% · 峰值 20%')).toBeTruthy());
  expect(screen.queryByLabelText('GPU 频率曲线')).toBeNull();
  await open();
  expect(screen.queryByRole('button', { name: '开始采集' })).toBeNull();
  expect(screen.getByText('GPU 硬件计数器回放 · Adreno 616')).toBeTruthy();
  expect(screen.getByText('整机 · Adreno 616')).toBeTruthy();
  await act(async () => { fireEvent.click(screen.getByLabelText('GPU 频率')); });
  await screen.findByLabelText('GPU 频率曲线');
  await waitFor(() => expect(api.read).toHaveBeenLastCalledWith(5, 3, -1, ['Clocks / Second', 'GPU % Utilization']));
  cleanup();
  setup(recorded, true);
  await screen.findByLabelText('GPU 频率曲线');
});

it('starts and stops sampling with the chosen metric group', async () => {
  const api = setup({ ...recorded, samples: 0, metrics: null, latest: null });
  await open();
  await act(async () => { fireEvent.change(screen.getByLabelText('GPU 指标组'), { target: { value: 'bandwidth' } }); });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: '开始采集' })); });
  expect(api.set).toHaveBeenCalledWith(true, 'USB1', 'bandwidth');
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: '停止采集' })); });
  expect(api.set).toHaveBeenLastCalledWith(false, 'USB1', 'bandwidth');
});

it('reports failures', async () => {
  const api = setup({ ...recorded, samples: 0, metrics: null, latest: null });
  await open();
  const start = screen.getByRole('button', { name: '开始采集' }) as HTMLButtonElement;
  api.set.mockRejectedValueOnce(new Error('连接了多台手机'));
  await act(async () => { fireEvent.click(start); });
  expect(screen.getByText('连接了多台手机')).toBeTruthy();
});

it('describes the track state', () => {
  const live = { ...recorded, enabled: true };
  expect(gpuTrackState(undefined, '', false)).toEqual({ tone: 'off' });
  expect(gpuTrackState({ ...live, status: '采集中' }, '', false)).toEqual({ tone: 'live', state: '72.4%' });
  expect(gpuTrackState({ ...live, status: '正在连接手机' }, '', false).tone).toBe('wait');
  expect(gpuTrackState({ ...live, status: '已暂停' }, '', false).tone).toBe('paused');
  expect(gpuTrackState({ ...recorded, failed: true, status: 'x' }, '', false).tone).toBe('error');
  expect(gpuTrackState(recorded, '', true)).toEqual({ tone: 'data', state: '回放' });
});

it('shows a value on the button for every GPU family', () => {
  const live = { ...recorded, enabled: true, status: '采集中' };
  expect(gpuTrackState({ ...live, metrics: ['% Tiler Utilization', 'GPU Active Cycles / Second'], latest: [5, 612e6] }, '', false).state).toBe('612 MHz');
  expect(gpuTrackState({ ...live, metrics: ['% Renderer active'], latest: [0] }, '', false).state).toBe('0%');
  expect(gpuTrackState({ ...live, metrics: ['x'], latest: [1] }, '', false).state).toBe('采集中');
});

it('keeps an empty choice but falls back when nothing matches', () => {
  expect(shownMetrics(metrics, undefined)).toEqual(['GPU % Utilization']);
  expect(shownMetrics(metrics, [])).toEqual([]);
  expect(shownMetrics(metrics, ['另一组'])).toEqual(['GPU % Utilization']);
  expect(shownMetrics(['a', 'b'], undefined)).toEqual(['a']);
  expect(shownMetrics(['% Tiler Utilization', 'GPU Active Cycles / Second'], undefined)).toEqual(['GPU Active Cycles / Second']);
  expect(shownMetrics(['% Tiler active', '% Renderer active'], undefined)).toEqual(['% Renderer active']);
});

it('formats units', () => {
  expect(formatGpuMetric('Clocks / Second', 585e6)).toBe('585 MHz');
  expect(formatGpuMetric('Read Total (Bytes/sec)', 3.14e9)).toBe('3.14 GB/s');
  expect(formatGpuMetric('Vertices Shaded / Second', 2.5e6)).toBe('2.5 M/s');
  expect(formatGpuMetric('Pre-clipped Polygons/Second', 12)).toBe('12/s');
  expect(formatGpuMetric('ALU / Fragment', 8.123)).toBe('8.12');
  expect(formatGpuMetric('% Shaders Busy', null)).toBe('—');
  expect(gpuMetricLabel('Something New')).toBe('Something New');
  expect(gpuMetricLabel('% Renderer active')).toBe('渲染器忙碌');
  expect(gpuMetricLabel('Renderer active')).toBe('渲染器忙碌');
  expect(formatGpuMetric('GPU Active Cycles / Second', 612e6)).toBe('612 MHz');
  expect(formatGpuMetric('GPU memory total bytes / Second', 2e9)).toBe('2 GB/s');
  expect(formatGpuMetric('Fragment Overdraw', 2.417)).toBe('2.42');
});
