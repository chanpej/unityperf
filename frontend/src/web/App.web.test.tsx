import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { emptyFrame } from '../lib/frame';
import App from '../App';

const host = vi.hoisted(() => ({ source: '', open: (_: { path?: string; error?: string }) => {}, tick: () => {}, forbidden: vi.fn() }));
vi.mock('../lib/platform', () => ({ isWeb: true }));
vi.mock('@wailsio/runtime', () => ({ Window: { IsMaximised: async () => false }, Events: { On: () => () => {} } }));
vi.mock('../../bindings/unityperf/services/perfservice', () => ({ MemorySnapshotLibrary: async () => ({ records: [] }) }));
vi.mock('../components/ProfilerDetail', () => ({ ProfilerDetail: () => null }));
vi.mock('../components/ScreenFilmstrip', () => ({ ScreenFilmstrip: () => null }));
vi.mock('../api', () => ({
  api: {
    connectedPhones: host.forbidden, autoconnectAddresses: host.forbidden, startAutoconnect: host.forbidden, setConnectPhoneIP: host.forbidden,
    status: async () => ({ sourceFile: host.source, connected: false, recording: true, retained: host.source ? 1 : 0, totalFrames: host.source ? 1 : 0, device: {}, mode: 'profiler' }),
    onTick: (handler: () => void) => { host.tick = handler; return () => {}; }, onImportProgress: () => () => {}, onExportProgress: () => () => {}, onFilesDropped: () => () => {},
    onOpenCapture: (handler: typeof host.open) => { host.open = handler; return () => {}; },
    frames: async () => [emptyFrame({ frameIndex: 1, fps: 60 })],
    frameAt: async () => emptyFrame({ frameIndex: 1 }), frameHierarchy: async () => [],
    returnToLive: async () => { host.source = ''; },
    importCapture: async (path: string) => { host.source = path; return 1; },
  },
}));

it('网页版只保留回放功能，不访问设备', async () => {
  render(<App />);
  expect(await screen.findByRole('button', { name: '打开录制' })).toBeInTheDocument();
  for (const name of ['连接设备', '帧调试', '保存 UPAC', '关闭', '检查更新']) {
    expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name })).not.toBeInTheDocument();
  }
  fireEvent.click(screen.getByRole('button', { name: '日志' }));
  expect(screen.queryByRole('button', { name: 'ADB 日志' })).not.toBeInTheDocument();
  expect(host.forbidden).not.toHaveBeenCalled();
});

it('宿主页面发来的录制直接打开，可以关闭，失败时提示原因', async () => {
  render(<App />);
  await act(async () => host.open({ path: '/files/1/主城.upac' }));
  await within(screen.getByRole('status')).findByText('主城.upac');
  const close = screen.getByRole('button', { name: '关闭录制' });
  await waitFor(() => expect(close).toBeEnabled());
  fireEvent.click(close);
  expect(await screen.findByRole('button', { name: '打开录制' })).toBeInTheDocument();
  await act(async () => host.open({ error: '无法下载录制文件：HTTP 404' }));
  expect(screen.getByRole('alertdialog')).toHaveTextContent('HTTP 404');
});

it('连续通知时最后一次状态不会丢失', async () => {
  render(<App />);
  await screen.findByRole('button', { name: '打开录制' });
  await act(async () => host.tick());
  host.source = '/files/2/断线.upac';
  // 紧接着的通知在节流时间内，之后也没有新的通知。
  await act(async () => host.tick());
  expect(await within(screen.getByRole('status')).findByText('断线.upac')).toBeInTheDocument();
  host.source = '';
});
