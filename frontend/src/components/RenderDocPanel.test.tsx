import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { GPUTarget, RenderDocState } from '../../bindings/unityperf/services/models';
import { RenderDocPanel } from './RenderDocPanel';

const api = vi.hoisted(() => ({
  RenderDocHistory: vi.fn(), CopyRenderDocFiles: vi.fn(), OpenRenderDocReplay: vi.fn(), CloseRenderDocReplay: vi.fn(),
  RenderDocTools: vi.fn(), InspectGPUTarget: vi.fn(), OpenRenderDoc: vi.fn(), RevealExport: vi.fn(),
  StartRenderDoc: vi.fn(), StopRenderDoc: vi.fn(), TriggerRenderDoc: vi.fn(), RenderDocStatus: vi.fn(),
}));
const openFile = vi.hoisted(() => vi.fn());
vi.mock('../../bindings/unityperf/services/perfservice', () => api);
vi.mock('@wailsio/runtime', () => ({Dialogs: {OpenFile: openFile}}));

const exe = 'C:/Tools/RenderDoc/qrenderdoc.exe';
const target: GPUTarget = {
  packageId: 'com.example.game', serial: 'USB1', activity: 'com.example.Main', foreground: true,
  running: true, debuggable: true, abi: 'arm64-v8a', gpu: 'Adreno 630', apiLevel: 29,
};
const props = {
  phones: [{serial: target.serial, model: 'Galaxy', android: '10'}],
  packageId: '', unityBusy: false, onDevices: vi.fn(),
};
const idle: RenderDocState = {
  active: false, phase: 'idle', packageId: '', serial: '', version: '', api: '', message: '', captures: null,
};
const ready = {...idle, active: true, phase: 'ready', packageId: target.packageId, serial: target.serial, api: 'Vulkan', version: '1.34'};
const capture = {path: 'D:/captures/f1.rdc', name: 'f1.rdc', frame: 41, size: 5242880, api: 'Vulkan'};
const button = (name: string) => screen.getByRole('button', {name});
const restart = () => button('重启游戏并连接');

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  api.RenderDocHistory.mockResolvedValue([]);
  api.OpenRenderDocReplay.mockResolvedValue({actions:[], session:'session1', api:'OpenGLES', frame:41});
  api.CloseRenderDocReplay.mockResolvedValue(undefined);
  api.InspectGPUTarget.mockResolvedValue(target);
  api.RenderDocTools.mockResolvedValue({standard: exe, meta: ''});
  api.RenderDocStatus.mockResolvedValue(idle);
});
afterEach(() => {
  vi.useRealTimers();
  localStorage.clear();
});

describe('RenderDocPanel', () => {
  it('uses the built-in replay for advanced analysis and ignores obsolete external paths', async () => {
    localStorage.setItem('upa.renderdoc.executable', exe);
    api.RenderDocTools.mockResolvedValue({standard: 'builtin', bundled: '1.34', meta: ''});
    api.RenderDocHistory.mockResolvedValue([capture]);
    render(<RenderDocPanel {...props}/>);
    await screen.findByText('内置 RenderDoc 1.34');
    expect(screen.queryByText(exe)).toBeNull();
    expect(screen.queryByText('打开工具')).toBeNull();
    expect(screen.queryByText('选择程序…')).toBeNull();
    expect(screen.queryByRole('button', {name: /外部打开/})).toBeNull();
    fireEvent.click(button('高级分析'));
    await waitFor(() => expect(api.OpenRenderDocReplay).toHaveBeenCalledWith('builtin', capture.path));
    expect(button('快速查看')).toBeVisible();
    fireEvent.click(button('复制原文件'));
    await screen.findByText(/Ctrl\+V/);
    expect(api.CopyRenderDocFiles).toHaveBeenCalledWith([capture.path]);
    fireEvent.click(button('返回'));
    await screen.findByText(target.packageId);
    fireEvent.click(button('连接已有进程'));
    await waitFor(() => expect(api.StartRenderDoc).toHaveBeenCalledWith('builtin', target.serial, target.packageId, true));
    expect(api.OpenRenderDoc).not.toHaveBeenCalled();
  });

  it('shows the selected phone, package and risks before restarting and does nothing on cancellation', async () => {
    render(<RenderDocPanel {...props}/>);
    await screen.findByText(target.packageId);
    fireEvent.click(restart());
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Galaxy · USB1');
    expect(dialog).toHaveTextContent(target.packageId);
    expect(dialog).toHaveTextContent('进度可能丢失');
    expect(dialog).toHaveTextContent('安装或更新组件');
    expect(dialog).toHaveTextContent('GPU 调试设置');
    fireEvent.click(within(dialog).getByText('取消'));
    expect(api.StartRenderDoc).not.toHaveBeenCalled();
    expect(api.OpenRenderDoc).not.toHaveBeenCalled();
    fireEvent.click(restart());
    api.RenderDocStatus.mockResolvedValue({...ready, phase: 'launching'});
    fireEvent.click(button('确认重启'));
    await screen.findByText('正在启动游戏');
    expect(api.StartRenderDoc).toHaveBeenCalledExactlyOnceWith(exe, target.serial, target.packageId, false);
    expect(button('抓取一帧')).toBeDisabled();
  });

  it('invalidates restart confirmation when the device disappears or Unity connects', async () => {
    const view = render(<RenderDocPanel {...props}/>);
    await screen.findByText(target.packageId);
    fireEvent.click(restart());
    view.rerender(<RenderDocPanel {...props} unityBusy/>);
    expect(button('确认重启')).toBeDisabled();
    view.rerender(<RenderDocPanel {...props} phones={[]}/>);
    expect(button('确认重启')).toBeDisabled();
    expect(api.StartRenderDoc).not.toHaveBeenCalled();
  });

  it.each([
    [{apiLevel: 22}, false, 'Android 6.0'],
    [{activity: ''}, true, '启动入口'],
    [{debuggable: false}, true, '开发包'],
  ] as const)('matches the launch restrictions for %j', async (change, attach, hint) => {
    api.InspectGPUTarget.mockResolvedValue({...target, ...change});
    render(<RenderDocPanel {...props}/>);
    await screen.findByText(target.packageId);
    expect(restart()).toBeDisabled();
    expect(button('连接已有进程').hasAttribute('disabled')).toBe(!attach);
    expect(screen.getByText(new RegExp(hint))).toBeVisible();
  });

  it('blocks restarts while Unity is connected and never falls back to a restart on an attach error', async () => {
    api.StartRenderDoc.mockRejectedValue(new Error('未发现已启用 RenderDoc 的游戏'));
    render(<RenderDocPanel {...props} unityBusy/>);
    await screen.findByText(target.packageId);
    expect(restart()).toBeDisabled();
    fireEvent.click(button('前往设备页'));
    expect(props.onDevices).toHaveBeenCalledOnce();
    fireEvent.click(button('连接已有进程'));
    expect(await screen.findByRole('alert')).toHaveTextContent('未发现已启用 RenderDoc 的游戏');
    expect(api.StartRenderDoc).toHaveBeenCalledExactlyOnceWith(exe, target.serial, target.packageId, true);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('keeps the backend target when remounted, supports repeated captures and leaves the files accessible after disconnect', async () => {
    vi.useFakeTimers();
    api.RenderDocStatus.mockResolvedValue({...ready, serial: 'OTHER'});
    let view!: ReturnType<typeof render>;
    await act(async () => { view = render(<RenderDocPanel {...props}/>); });
    expect(screen.getByText('OTHER')).toBeVisible();
    expect(api.InspectGPUTarget).not.toHaveBeenCalled();
    view.unmount();
    expect(api.StopRenderDoc).not.toHaveBeenCalled();
    await act(async () => { render(<RenderDocPanel {...props}/>); });
    expect(screen.getByText('OTHER')).toBeVisible();
    api.RenderDocStatus.mockResolvedValue({...ready, phase: 'capturing'});
    await act(async () => { fireEvent.click(button('抓取一帧')); });
    expect(button('抓取一帧')).toBeDisabled();
    api.RenderDocStatus.mockResolvedValue({...ready, captures: [capture]});
    await act(async () => { await vi.advanceTimersByTimeAsync(600); });
    expect(screen.getByText('5.0 MB')).toBeVisible();
    expect(screen.getByText('帧 #41')).toBeVisible();
    await act(async () => { fireEvent.click(button('抓取一帧')); });
    expect(api.TriggerRenderDoc).toHaveBeenCalledTimes(2);
    api.RenderDocStatus.mockResolvedValue({...idle, phase: 'stopped', captures: [capture]});
    await act(async () => { fireEvent.click(button('断开')); });
    expect(api.StopRenderDoc).toHaveBeenCalledOnce();
    expect(screen.getByText('已断开')).toBeVisible();
    await act(async () => { fireEvent.click(button('外部打开 f1.rdc')); });
    expect(api.OpenRenderDoc).toHaveBeenCalledWith(exe, capture.path);
    await act(async () => { fireEvent.click(button('定位 f1.rdc')); });
    expect(api.RevealExport).toHaveBeenCalledWith(capture.path);
  });

  it('shows history offline, merges active records by path, and copies original files on demand', async()=>{
    const another = {...capture, name:'second.rdc', path:'D:/captures/second.rdc'};
    api.RenderDocHistory.mockResolvedValue([{...capture,packageId:'com.test.saved'},another]);
    api.RenderDocStatus.mockResolvedValue({...idle,captures:[capture]});
    render(<RenderDocPanel {...props} phones={[]}/>);
    await screen.findByText('com.test.saved');
    expect(screen.getAllByText('f1.rdc')).toHaveLength(1);
    fireEvent.click(screen.getAllByText('复制文件')[0]);
    await screen.findByText(/已复制 1 个文件/);
    expect(api.CopyRenderDocFiles).toHaveBeenCalledWith([capture.path]);
    fireEvent.click(screen.getByLabelText('选择 f1.rdc'));
    fireEvent.click(screen.getByLabelText('选择 second.rdc'));
    fireEvent.click(button('复制选中（2）'));
    await screen.findByText(/已复制 2 个文件/);
    expect(api.CopyRenderDocFiles).toHaveBeenLastCalledWith([capture.path,another.path]);
    api.CopyRenderDocFiles.mockRejectedValueOnce(new Error('文件已移走'));
    fireEvent.click(screen.getAllByText('复制文件')[1]);
    expect(await screen.findByText('文件已移走')).toBeVisible();
    expect(screen.queryByText(/已复制 2 个文件/)).toBeNull();
    fireEvent.click(screen.getAllByText('查看')[0]);
    await waitFor(()=>expect(api.OpenRenderDocReplay).toHaveBeenCalledWith(exe, capture.path));
  });

  it('ignores late polls that predate the last action', async () => {
    vi.useFakeTimers();
    let finish!: (state: RenderDocState) => void;
    api.RenderDocStatus.mockResolvedValueOnce(ready).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    await act(async () => { render(<RenderDocPanel {...props}/>); });
    await act(async () => { await vi.advanceTimersByTimeAsync(600); });
    await act(async () => { fireEvent.click(button('断开')); });
    await act(async () => { finish(ready); });
    expect(screen.queryByText('抓取一帧')).toBeNull();
    expect(screen.getByText('未连接')).toBeVisible();
  });

  it('does not treat Quest as the Android tool, remembers a selected tool and opens local files without a device', async () => {
    api.RenderDocTools.mockResolvedValue({standard: '', meta: 'D:/Quest/qrenderdoc.exe'});
    const view = render(<RenderDocPanel {...props} phones={[]}/>);
    await screen.findByText(/仅检测到 Meta Quest/);
    expect(button('打开本地 .rdc')).toBeDisabled();
    openFile.mockResolvedValueOnce('C:/wrong.exe').mockResolvedValueOnce(exe).mockResolvedValueOnce([capture.path]);
    fireEvent.click(button('选择程序…'));
    expect(await screen.findByRole('alert')).toHaveTextContent('请选择 qrenderdoc.exe');
    fireEvent.click(button('选择程序…'));
    await screen.findByText(exe);
    view.unmount();
    render(<RenderDocPanel {...props} phones={[]}/>);
    await screen.findByText('未连接');
    expect(screen.getByText(exe)).toBeVisible();
    fireEvent.click(button('打开本地 .rdc'));
    await waitFor(() => expect(api.OpenRenderDocReplay).toHaveBeenCalledWith(exe, capture.path));
    expect(api.OpenRenderDoc).not.toHaveBeenCalled();
    fireEvent.click(button('返回'));
    expect(api.CloseRenderDocReplay).toHaveBeenCalledWith('session1');
    fireEvent.click(button('打开工具'));
    await waitFor(() => expect(api.OpenRenderDoc).toHaveBeenCalledWith(exe, ''));
    fireEvent.click(button('恢复自动检测'));
    expect(button('打开工具')).toBeDisabled();
    expect(api.StartRenderDoc).not.toHaveBeenCalled();
  });
});
