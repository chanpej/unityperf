import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { UpdateInfo, UpdateProgressEvent } from '../../bindings/unityperf/services/models';
import { UpdateWindow, type UpdateAPI } from './UpdateWindow';

const available = { state: 'available', current: '0.2.8', latest: '0.2.9', size: 40 * 1048576, notes: [{ version: '0.2.9', items: ['导出更快'] }] } as UpdateInfo;
const latest = { ...available, state: 'latest', latest: '0.2.8', notes: [] } as UpdateInfo;

function fake(over: Partial<UpdateAPI> = {}) {
  let report: (progress: UpdateProgressEvent) => void = () => {};
  const off = vi.fn();
  const api: UpdateAPI = { check: vi.fn(async () => available), install: vi.fn(() => new Promise<UpdateInfo>(() => {})), cancel: vi.fn(async () => {}), restart: vi.fn(async () => {}),
    onProgress: vi.fn((handler) => { report = handler; return off; }), ...over };
  return { api, off, report: (progress: UpdateProgressEvent) => act(() => report(progress)) };
}
const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const click = async (name: string) => { fireEvent.click(screen.getByRole('button', { name })); await settle(); };

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

it('启动后检查一次，有新版才弹出，并显示版本、大小和更新内容', async () => {
  const { api } = fake();
  render(<UpdateWindow api={api} request={0} unsaved={false} />);
  expect(screen.queryByRole('dialog')).toBeNull();
  await settle(3000);
  const dialog = screen.getByRole('dialog', { name: '软件更新' });
  for (const text of ['当前版本v0.2.8', '最新版本v0.2.9', '40.0 MB', '导出更快']) expect(dialog).toHaveTextContent(text);
  await settle(60_000);
  expect(api.check).toHaveBeenCalledOnce();
  expect(api.install).not.toHaveBeenCalled();
  await click('以后再说');
  expect(screen.queryByRole('dialog')).toBeNull();
});

it.each([['已是最新', async () => latest], ['断网', async () => { throw new Error('无法连接 GitHub'); }]] as const)('启动检查时%s不打扰，手动检查才显示', async (_, check) => {
  const { api } = fake({ check: vi.fn(check as () => Promise<UpdateInfo>) });
  const view = render(<UpdateWindow api={api} request={0} unsaved={false} />);
  await settle(3000);
  expect(screen.queryByRole('dialog')).toBeNull();
  view.rerender(<UpdateWindow api={api} request={1} unsaved={false} />);
  await settle();
  expect(screen.getByRole('dialog')).toHaveTextContent(/已经是最新版本|无法连接 GitHub/);
});

it('下载时显示进度，可转到后台，完成后提醒重启和保存', async () => {
  let finish!: (info: UpdateInfo) => void;
  const { api, off, report } = fake({ install: vi.fn(() => new Promise<UpdateInfo>((resolve) => { finish = resolve; })) });
  const view = render(<UpdateWindow api={api} request={1} unsaved />);
  await settle();
  await click('立即更新');
  await settle(2000);
  report({ received: 10 * 1048576, total: 40 * 1048576 });
  expect(screen.getByRole('progressbar', { name: '下载进度' })).toHaveAttribute('aria-valuenow', '25');
  expect(screen.getByRole('dialog')).toHaveTextContent('10.0 MB / 40.0 MB · 5.0 MB/s');
  await click('后台下载');
  expect(screen.queryByRole('dialog')).toBeNull();
  // 下载中再点检查更新，只是回到进度，不会重新检查。
  view.rerender(<UpdateWindow api={api} request={2} unsaved />);
  await settle();
  expect(screen.getByRole('progressbar', { name: '下载进度' })).toBeInTheDocument();
  expect(api.check).toHaveBeenCalledOnce();
  await click('后台下载');
  await act(async () => finish({ ...available, state: 'installed', notes: [] }));
  expect(screen.getByRole('dialog')).toHaveTextContent('v0.2.9 已安装，重启软件后生效');
  expect(screen.getByRole('alert')).toHaveTextContent('录制还没保存');
  expect(screen.getByRole('dialog')).toHaveTextContent('导出更快');
  expect(off).toHaveBeenCalledOnce();
});

it('取消后可以重新更新，失败时说明原因并能重试', async () => {
  const install = vi.fn().mockRejectedValueOnce(new Error('已取消更新')).mockRejectedValueOnce(new Error('下载中断')).mockResolvedValue({ ...available, state: 'installed' });
  const { api } = fake({ install });
  render(<UpdateWindow api={api} request={1} unsaved={false} />);
  await settle();
  await click('立即更新');
  expect(screen.queryByRole('alert')).toBeNull();
  await click('立即更新');
  expect(screen.getByRole('alert')).toHaveTextContent('下载中断');
  await click('重试');
  expect(screen.getByRole('status')).toHaveTextContent('已安装');
  expect(install).toHaveBeenCalledTimes(3);
});

const installed = { ...available, state: 'installed' } as UpdateInfo;

it('安装后可以立即重启或稍后重启', async () => {
  const { api } = fake({ check: vi.fn(async () => installed), restart: vi.fn(() => new Promise<void>(() => {})) });
  const view = render(<UpdateWindow api={api} request={1} unsaved={false} />);
  await settle();
  await click('稍后重启');
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(api.restart).not.toHaveBeenCalled();
  view.rerender(<UpdateWindow api={api} request={2} unsaved={false} />);
  await settle();
  expect(screen.getByRole('button', { name: '立即重启' })).toHaveFocus();
  await click('立即重启');
  expect(api.restart).toHaveBeenCalledWith(false);
  expect(screen.getByRole('status')).toHaveTextContent('正在重启');
  expect(screen.queryByRole('button', { name: '立即重启' })).toBeNull();
});

it('有未保存的录制时要明确选择不保存，默认停在稍后重启', async () => {
  const { api } = fake({ check: vi.fn(async () => installed) });
  render(<UpdateWindow api={api} request={1} unsaved />);
  await settle();
  expect(screen.getByRole('alert')).toHaveTextContent('录制还没保存');
  expect(screen.getByRole('button', { name: '稍后重启' })).toHaveFocus();
  expect(screen.queryByRole('button', { name: '立即重启' })).toBeNull();
  await click('不保存，立即重启');
  expect(api.restart).toHaveBeenCalledWith(true);
});

it('重启失败时说明原因，可以再试', async () => {
  const { api } = fake({ check: vi.fn(async () => installed), restart: vi.fn(async () => { throw new Error('当前录制还没保存，请先保存'); }) });
  render(<UpdateWindow api={api} request={1} unsaved={false} />);
  await settle();
  await click('立即重启');
  expect(screen.getByRole('alert')).toHaveTextContent('请先保存');
  expect(screen.getByRole('button', { name: '立即重启' })).toBeInTheDocument();
});
