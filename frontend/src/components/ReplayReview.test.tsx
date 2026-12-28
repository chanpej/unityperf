import { act, render, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { vi, it, expect } from 'vitest';
import { emptyFrame } from '../lib/frame';
import App from '../App';

const state = vi.hoisted(() => ({ source: '', frame: 0, connected: false }));
const returnToLive = vi.hoisted(() => vi.fn(async () => { state.source = ''; }));
const drop = vi.hoisted(() => ({ files: (_: string[]) => {} }));
const control = vi.hoisted(() => ({on:vi.fn(),off:vi.fn()}));
vi.mock('@wailsio/runtime', () => ({ Window: { IsMaximised: async () => false }, Events:{On:control.on.mockImplementation(()=>control.off)} }));
vi.mock('../lib/captureDialog', () => ({ captureDialogs: { open: async () => 'B.upac' } }));
vi.mock('./UpdateWindow', () => ({ UpdateWindow: () => null }));
vi.mock('./ConnectPage', () => ({ ConnectPage: () => null }));
vi.mock('../../bindings/unityperf/services/perfservice', () => ({
  MemorySnapshotLibrary: async () => ({ records: [] }),
}));
vi.mock('./ProfilerDetail', () => ({
  ProfilerDetail: ({frame}: {frame: {frameIndex: number} | null}) =>
    <div data-testid="review-frame">{frame?.frameIndex}</div>,
}));
vi.mock('./ScreenFilmstrip', () => ({ ScreenFilmstrip: () => null }));
vi.mock('../api', () => ({
  api: {
    returnToLive,
    setConnectPhoneIP: async () => {},
    startAutoconnect: async () => {},
    status: async () => ({
      sourceFile: state.source, connected: state.connected, recording: !state.source,
      retained: state.source ? 1 : 0, totalFrames: state.source ? 1 : 0, device: {}, mode: 'profiler',
    }),
    stats: async () => ({}),
    connectedPhones: async () => ({devices: []}),
    autoconnectAddresses: async () => [],
    onTick: () => () => {},
    onImportProgress: () => () => {},
    onFilesDropped: (handler: (paths: string[]) => void) => { drop.files = handler; return () => {}; },
    onExportProgress: () => () => {},
    frames: async () => [emptyFrame({ frameIndex: state.frame, fps: 60 })],
    frameAt: async () => emptyFrame({frameIndex:state.frame}),
    frameHierarchy: async () => [],
    openExample: async () => {
      state.source = 'Example.upac';
      state.frame = 33;
    },
    importCapture: async (path: string) => {
      state.source = path;
      state.frame = 22;
      return 1;
    },
  },
}));

it('CLI control events navigate to the selected frame and unsubscribe on exit',async()=>{
  state.source='cli.upac';
  state.frame=55;
  const view=render(<App/>);
  await within(screen.getByRole('status')).findByText('cli.upac');
  expect(control.on).toHaveBeenCalledWith('perf:control',expect.any(Function));
  const calls=control.on.mock.calls;
  const handle=calls[calls.length-1][1];
  await act(async()=>handle({data:{page:'tracks',index:0,tab:'hierarchy'}}));
  await waitFor(()=>expect(screen.getByTestId('review-frame')).toHaveTextContent('55'));
  await act(async()=>handle({data:{page:'overview',follow:true}}));
  expect(screen.getByRole('button',{name:'概览',pressed:true})).toBeVisible();
  view.unmount();
  expect(control.off).toHaveBeenCalled();
});

it('updates frame details after loading a different recording of the same length', async () => {
  state.source = 'A.upac';
  state.frame = 11;
  render(<App />);
  const status = within(screen.getByRole('status'));
  await status.findByText('A.upac');
  fireEvent.click(screen.getByRole('button', {name: '多轨'}));
  fireEvent.change(screen.getByLabelText('当前帧'), {target: {value:'1'}});
  await waitFor(() => expect(screen.getByTestId('review-frame')).toHaveTextContent('11'));
  fireEvent.click(screen.getByRole('menuitem', {name: '文件'}));
  fireEvent.click(screen.getByRole('menuitem', {name: /加载数据/}));
  await status.findByText('B.upac');
  expect(screen.getByRole('button', { name: '概览', pressed: true })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', {name: '多轨'}));
  await waitFor(() => expect(screen.getByLabelText('当前帧')).toBeEnabled());
  fireEvent.change(screen.getByLabelText('当前帧'), {target: {value:'1'}});
  await waitFor(() => expect(screen.getByTestId('review-frame').textContent).toBe('22'));
});

it('拖入 UPAC 后确认，直接加载并显示新录制', async () => {
  state.source = 'A.upac';
  render(<App />);
  const status = within(screen.getByRole('status'));
  await status.findByText('A.upac');
  await waitFor(() => expect(screen.getByRole('button', { name: '打开录制文件' })).toBeEnabled());
  await act(async () => drop.files(['D:\\录制\\C.upac']));
  expect(state.source).toBe('A.upac');
  fireEvent.click(await screen.findByRole('button', { name: '加载' }));
  await waitFor(() => expect(state.source).toBe('D:\\录制\\C.upac'));
  await status.findByText(/C\.upac/);
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('内存页保留内嵌快照列表和采集操作，移除独立窗口按钮', async () => {
  state.source = '';
  render(<App />);
  fireEvent.click(screen.getByRole('button', { name: '内存' }));
  expect(await screen.findByText('当前会话暂无快照。')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '采集 PSS' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Memory Profiler Capture' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: '独立窗口' })).not.toBeInTheDocument();
});

it('从欢迎页打开示例录制并进入概览和多轨详情', async () => {
  state.source = '';
  state.frame = 0;
  render(<App />);
  const example = screen.getByRole('button', { name: '查看示例录制' });
  await waitFor(() => expect(example).toBeEnabled());
  fireEvent.click(example);
  await within(screen.getByRole('status')).findByText('Example.upac');
  expect(await screen.findByRole('heading', { name: '平均帧率' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '查看多轨与调用树' }));
  await waitFor(() => expect(screen.getByTestId('review-frame').textContent).toBe('33'));
  fireEvent.click(screen.getByRole('button', { name: '回到实时' }));
  expect(await screen.findByRole('heading', { name: '开始性能分析' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '连接设备' })).toBeEnabled();
  expect(screen.queryByRole('button', { name: '回到实时' })).not.toBeInTheDocument();
  expect(screen.queryByText('离线回放')).not.toBeInTheDocument();
  expect(screen.queryByText('Example.upac')).not.toBeInTheDocument();
});

it('已连接时从文件回到实时概览，切换过程中禁止重复点击', async () => {
  state.source = 'A.upac';
  state.connected = true;
  let finish!: () => void;
  returnToLive.mockImplementationOnce(() => new Promise<void>(resolve => {
    finish = () => { state.source = ''; resolve(); };
  }));
  try {
    render(<App />);
    const back = await screen.findByRole('button', { name: '回到实时' });
    await waitFor(() => expect(back).toBeEnabled());
    fireEvent.click(back);
    expect(back).toBeDisabled();
    finish();
    expect(await screen.findByRole('heading', { name: '等待性能帧' })).toBeInTheDocument();
    expect(screen.getByText('正在录制')).toBeInTheDocument();
    expect(screen.queryByText('A.upac')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '回到实时' })).not.toBeInTheDocument();
  } finally {
    state.connected = false;
  }
});
