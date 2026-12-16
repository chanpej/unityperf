import { act, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ComponentProps } from 'react';
import { ProfilerView } from './ProfilerView';
import { emptyFrame } from '../lib/frame';
import type { FrameData } from '../types';

const noop = () => {};
const frameAt = (i: number) => emptyFrame({ frameIndex: 100 + i, fps: 30, cpuTimeMs: 33.3 });
const overview = { connected: true, replay: false, busy: false, onConnect: noop, onExample: noop, onAdvanced: noop, onImport: noop };

// 实时录制时状态每 200ms 刷新一次，帧窗口要异步读取，读回来之前图表仍是上一次的数据。
describe('概览拖动条随实时录制刷新', () => {
  it('窗口未满时始终不出现，窗口已满后滑块一直停在最右侧', async () => {
    const pending: { offset: number; limit: number; resolve: (rows: FrameData[]) => void }[] = [];
    const fetchRange = vi.fn((offset: number, limit: number) => new Promise<FrameData[]>((resolve) => pending.push({ offset, limit, resolve })));
    const props: ComponentProps<typeof ProfilerView> = {
      overview, fetchRange, recording: true, connected: true,
      onClear: noop, onToggleRecord: noop, onPause: noop, onImport: noop,
    };
    const answer = async () => {
      const { offset, limit, resolve } = pending[pending.length - 1];
      await act(async () => resolve(Array.from({ length: limit }, (_, i) => frameAt(offset + i))));
    };
    const pan = () => screen.queryByLabelText('移动帧窗口');

    const { rerender } = render(<ProfilerView {...props} totalCount={100} revision={100} />);
    await answer();
    expect(pan()).not.toBeInTheDocument();
    rerender(<ProfilerView {...props} totalCount={106} revision={106} />);
    expect(pan()).not.toBeInTheDocument();
    await answer();
    expect(pan()).not.toBeInTheDocument();

    rerender(<ProfilerView {...props} totalCount={300} revision={300} />);
    await answer();
    expect(pan()).toHaveAttribute('max', '60');
    expect(pan()).toHaveValue('60');
    rerender(<ProfilerView {...props} totalCount={306} revision={306} />);
    expect(pan()).toHaveAttribute('max', '66');
    expect(pan()).toHaveValue('66');
    await answer();
    expect(pan()).toHaveValue('66');
  });
});
