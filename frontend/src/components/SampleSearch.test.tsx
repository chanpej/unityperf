import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ProfilerDetail } from './ProfilerDetail';
import { emptyFrame } from '../lib/frame';
import type { SampleNode } from '../types';

const sample = (name: string, startMs: number, totalMs: number, children?: SampleNode[]): SampleNode =>
  ({ name, category: 'Scripts', totalMs, selfMs: 1, calls: 1, gcAllocKB: 0, startMs, children });
const tree = [sample('Main Thread', 0, 16, [
  sample('PlayerLoop', 0, 12, [
    sample('Update', 0, 8, [sample('Enemy.Move', 0, 5, [sample('Physics.Raycast', 1, 2)]), sample('Hud.Refresh', 5, 3)]),
    sample('LateUpdate', 8, 4, [sample('Enemy.Look', 8, 3)]),
  ]),
  sample('EnemySpawner', 12, 2),
])];
const frame = emptyFrame({ frameIndex: 5, cpuTimeMs: 16 });
const names = () => [...document.querySelectorAll('.hierarchy-name')].map((name) => name.textContent);
const current = () => document.querySelector('tr.is-selected .hierarchy-name')?.textContent;

beforeEach(() => localStorage.clear());

describe('多轨函数搜索', () => {
  it('逐个跳到匹配的采样，展开收起的分支，到头后循环', async () => {
    render(<ProfilerDetail moduleId="cpu" frame={frame} hierarchy={tree} />);
    expect(names()).not.toContain('Enemy.Move');
    await userEvent.type(screen.getByRole('textbox', { name: '搜索函数' }), 'enemy');
    expect(screen.getByRole('status')).toHaveTextContent('3 处');
    const next = screen.getByRole('button', { name: '下一处' });
    await userEvent.click(next);
    expect(current()).toBe('Enemy.Move');
    expect(screen.getByRole('status')).toHaveTextContent('1 / 3');
    expect(document.querySelector('tr.is-selected mark')).toHaveTextContent('Enemy');
    await userEvent.click(next);
    expect(current()).toBe('Enemy.Look');
    await userEvent.click(next);
    expect(current()).toBe('EnemySpawner');
    await userEvent.click(next);
    expect(current()).toBe('Enemy.Move');
    await userEvent.click(screen.getByRole('button', { name: '上一处' }));
    expect(current()).toBe('EnemySpawner');
  });

  it('Enter、Shift+Enter 跳转，Esc 清空，Ctrl+F 聚焦', async () => {
    render(<ProfilerDetail moduleId="cpu" frame={frame} hierarchy={tree} />);
    fireEvent.keyDown(window, { key: 'f', ctrlKey: true });
    const box = screen.getByRole('textbox', { name: '搜索函数' });
    expect(box).toHaveFocus();
    await userEvent.keyboard('enemy{Enter}{Enter}');
    expect(current()).toBe('Enemy.Look');
    await userEvent.keyboard('{Shift>}{Enter}{/Shift}');
    expect(current()).toBe('Enemy.Move');
    fireEvent.keyDown(box, { key: 'Enter', isComposing: true });
    expect(current()).toBe('Enemy.Move');
    await userEvent.keyboard('{Escape}');
    expect(box).toHaveValue('');
    expect(document.querySelector('mark')).toBeNull();
    await userEvent.keyboard('nothing');
    expect(screen.getByRole('status')).toHaveTextContent('无匹配');
    expect(screen.getByRole('button', { name: '下一处' })).toBeDisabled();
  });

  it('切换帧和视图后保留搜索内容，Timeline 也能逐个跳转', async () => {
    const getTimeline = vi.fn(async () => [{ frameIndex: 5, offsetMs: 0, durationMs: 16, selected: true, threads: [
      { id: 'main', name: 'Main Thread', offsetMs: 0, samples: tree },
      { id: '2', name: 'Worker', offsetMs: 0, samples: [sample('EnemyJob', 2, 1)] },
    ] }] as any);
    const props = { moduleId: 'cpu' as const, hierarchy: tree, getTimeline, timelineSelection: 0, getHeavyProfile: vi.fn(), onHeavyRange: vi.fn() };
    const { rerender } = render(<ProfilerDetail {...props} frame={frame} />);
    await userEvent.type(screen.getByRole('textbox', { name: '搜索函数' }), 'enemy');
    rerender(<ProfilerDetail {...props} frame={frame} hierarchy={[]} />);
    expect(screen.getByRole('textbox', { name: '搜索函数' })).toHaveValue('enemy');
    await userEvent.click(screen.getByRole('tab', { name: 'Timeline' }));
    await waitFor(() => expect(screen.getAllByRole('status')[0]).toHaveTextContent('4 处'));
    const next = screen.getByRole('button', { name: '下一处' });
    const seen: (string | null)[] = [];
    for (let i = 0; i < 4; i++) {
      await userEvent.click(next);
      seen.push(document.querySelector('.cpu-timeline-status-name')!.textContent);
    }
    expect(seen).toEqual(['Enemy.Move', 'Enemy.Look', 'EnemySpawner', 'EnemyJob']);
    expect(screen.getAllByRole('status')[0]).toHaveTextContent('4 / 4');
  });
});

describe('Hierarchy 按住 Alt 单击', () => {
  it('展开该行下的所有层级，再次单击全部收起', () => {
    render(<ProfilerDetail moduleId="cpu" frame={frame} hierarchy={tree} />);
    const row = () => screen.getByText('Main Thread').closest('tr')!;
    fireEvent.click(row(), { altKey: true });
    expect(names()).toEqual(['Main Thread', 'PlayerLoop', 'Update', 'Enemy.Move', 'Physics.Raycast', 'Hud.Refresh', 'LateUpdate', 'Enemy.Look', 'EnemySpawner']);
    fireEvent.click(row(), { altKey: true });
    expect(names()).toEqual(['Main Thread']);
    fireEvent.click(row());
    expect(names()).toEqual(['Main Thread']);
  });

  it('单击箭头时只影响这一支，不按 Alt 只展开一层', () => {
    render(<ProfilerDetail moduleId="cpu" frame={frame} hierarchy={tree} />);
    const arrow = (name: string) => screen.getByText(name).closest('tr')!.querySelector('button')!;
    fireEvent.click(arrow('Update'));
    expect(names()).toContain('Enemy.Move');
    expect(names()).not.toContain('Physics.Raycast');
    fireEvent.click(arrow('Update'), { altKey: true });
    expect(names()).toContain('Physics.Raycast');
    expect(names()).not.toContain('Enemy.Look');
  });
});

it('行数很多时只渲染看得见的部分，跳转后目标行可见', async () => {
  const many = [sample('Main Thread', 0, 16, Array.from({ length: 3000 }, (_, i) => sample(`Func${i}`, 0, 3000 - i)))];
  const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(260);
  const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    return { height: this.tagName === 'TR' ? 26 : 0, width: 0, top: 0, left: 0, right: 0, bottom: 0, x: 0, y: 0, toJSON: () => ({}) };
  });
  try {
    render(<ProfilerDetail moduleId="cpu" frame={frame} hierarchy={many} />);
    expect(names().length).toBeLessThan(60);
    fireEvent.change(screen.getByRole('textbox', { name: '搜索函数' }), { target: { value: 'func2500' } });
    fireEvent.click(screen.getByRole('button', { name: '下一处' }));
    expect(current()).toBe('Func2500');
    expect(names().length).toBeLessThan(60);
    const scroll = screen.getByTestId('hierarchy-scroll');
    expect(scroll.scrollTop).toBe(2501 * 26 + 13 - 130);
    fireEvent.scroll(scroll, { target: { scrollTop: 0 } });
    expect(names()[0]).toBe('Main Thread');
  } finally {
    height.mockRestore();
    rect.mockRestore();
  }
});
