import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ComponentProps } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { Status } from '../types';
import { ConnectPage } from './ConnectPage';

const idle: Status = {
  connected: false, mode: 'profiler', totalFrames: 0, retained: 0, unitySupported: false,
  device: { deviceName: '', deviceModel: '', os: '', unityVersion: '', appVersion: '' },
};
const connected: Status = { ...idle, connected: true, transport: 'tcp', unitySupported: true,
  device: { deviceName: 'Pixel 7', deviceModel: 'Google Pixel 7', os: 'Android 14', unityVersion: '2022.3.47f1', appVersion: '1.0' } };
const listening: Status = { ...idle, reconnecting: true, transport: 'autoconnect' };
const oppo = { serial: 'USB1', brand: 'OPPO', model: 'PCGM00', android: '11', abi: '', screen: '', memory: '', ip: '192.168.1.23', endpoint: '192.168.1.23:5555' };
const phones = { ip: '', endpoint: '', error: '', devices: [oppo], wireless: [{ serial: '192.168.1.23:5555', online: true, phone: 'USB1' }] };

function setup(override: Partial<ComponentProps<typeof ConnectPage>> = {}) {
  const props: ComponentProps<typeof ConnectPage> = {
    status: idle, busy: false, disconnecting: false, phones, packageId: '', addresses: ['192.168.31.145', '10.0.0.8'],
    findDeviceGames: vi.fn(async () => [{ serial: 'USB1', packages: ['com.a.game'], foreground: '' }]),
    findLANGames: vi.fn(async () => [{ host: '192.168.1.40', port: 55001, name: '我的游戏', device: 'Pixel' }]),
    findIPhones: vi.fn(async () => ({ service: true, detected: false, error: '', devices: [] })), onConnectIPhone: vi.fn(),
    onConnectADB: vi.fn(), onConnectIP: vi.fn(), onListen: vi.fn(), onDisconnect: vi.fn(),
    onDisconnectWireless: vi.fn(), closingWireless: '', onConnectPhoneIP: vi.fn(async () => {}), ...override,
  };
  return { props, ...render(<ConnectPage {...props} />) };
}

beforeEach(() => localStorage.clear());
afterEach(() => vi.useRealTimers());

it('列出发现的游戏，点一下就连接，不需要包名或 IP', async () => {
  const { props } = setup();
  await userEvent.click(await screen.findByRole('button', { name: '连接 com.a.game' }));
  expect(props.onConnectADB).toHaveBeenCalledWith('USB1', 'com.a.game');
  await userEvent.click(await screen.findByRole('button', { name: '连接 我的游戏' }));
  expect(props.onConnectIP).toHaveBeenCalledWith('192.168.1.40', 55001);
  await userEvent.click(screen.getByRole('button', { name: '断开无线 ADB' }));
  expect(props.onDisconnectWireless).toHaveBeenCalledWith('192.168.1.23:5555');
});

it('持续刷新，已连接时停止查找', async () => {
  vi.useFakeTimers();
  const { props, rerender } = setup();
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(vi.mocked(props.findDeviceGames).mock.calls.length).toBeGreaterThanOrEqual(3);
  rerender(<ConnectPage {...props} status={connected} />);
  const calls = vi.mocked(props.findDeviceGames).mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(props.findDeviceGames).toHaveBeenCalledTimes(calls);
});

it('找不到时说明下一步，ADB 不可用时仍显示局域网里的游戏', async () => {
  const empty = setup({ phones: { ...phones, devices: [], wireless: [] }, findDeviceGames: async () => [], findLANGames: async () => [] });
  expect(screen.getByText('正在查找手机和游戏…')).toBeInTheDocument();
  expect(await screen.findByText(/没有找到游戏/)).toHaveTextContent('Development Build');
  empty.unmount();
  setup({ phones: undefined, findDeviceGames: async () => { throw new Error('找不到 adb'); } });
  expect(await screen.findByRole('alert')).toHaveTextContent('找不到 adb');
  expect(await screen.findByRole('button', { name: '连接 我的游戏' })).toBeEnabled();
});

it('连接中、已连接和重连时都能断开，不受其他操作影响', async () => {
  for (const [status, label] of [
    [{ ...idle, connecting: true }, '取消连接'], [connected, '断开连接'],
    [{ ...idle, reconnecting: true, transport: 'adb' }, '停止重连'],
    [{ ...connected, transport: 'autoconnect' }, '断开并停止监听'],
  ] as [Status, string][]) {
    const { props, unmount } = setup({ status, busy: true });
    await userEvent.click(within(screen.getByRole('region', { name: '当前设备' })).getByRole('button', { name: label }));
    expect(props.onDisconnect).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: /^连接 / })).toBeNull();
    expect(screen.queryByText('找不到游戏？手动输入包名或 IP')).toBeNull();
    unmount();
  }
  setup({ status: connected, disconnecting: true });
  expect(screen.getByRole('button', { name: '正在断开…' })).toBeDisabled();
});

it('已连接时显示手机信息，不停留在查找状态', () => {
  setup({ status: connected });
  expect(screen.getByText('OPPO PCGM00')).toBeInTheDocument();
  expect(screen.getByText('Android 11 · 192.168.1.23')).toBeInTheDocument();
  expect(screen.queryByText(/正在查找/)).toBeNull();
  expect(screen.getByRole('button', { name: '断开无线 ADB' })).toBeEnabled();
});

it('不支持的 Unity 版本会标出', () => {
  setup({ status: { ...connected, unitySupported: false, device: { ...connected.device, unityVersion: '2021.3.30f1' } } });
  expect(screen.getByText('Unity 2021.3.30f1')).toHaveClass('unity-unsupported');
});

it('监听小游戏时仍可连接其他游戏，并显示可复制的地址', async () => {
  const { props, unmount } = setup({ status: listening });
  expect(await screen.findByRole('button', { name: '连接 com.a.game' })).toBeEnabled();
  expect(screen.getByRole('button', { name: '复制 192.168.31.145' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '复制 10.0.0.8' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: '停止监听' }));
  expect(props.onDisconnect).toHaveBeenCalledOnce();
  unmount();
  const stopped = setup();
  await userEvent.click(screen.getByRole('button', { name: '开始监听' }));
  expect(stopped.props.onListen).toHaveBeenCalledOnce();
});

it('可以限制接收的手机，并报告失败和取消', async () => {
  const onConnectPhoneIP = vi.fn().mockRejectedValueOnce(new Error('请输入手机 Wi-Fi IPv4 地址')).mockResolvedValue(undefined);
  setup({ onConnectPhoneIP });
  const form = within(screen.getByRole('region', { name: '微信小游戏' }));
  const input = form.getByLabelText('Connect App 手机 IP');
  await userEvent.type(input, 'bad');
  await userEvent.click(form.getByText('应用'));
  expect(await form.findByRole('alert')).toHaveTextContent('IPv4');
  await userEvent.clear(input);
  await userEvent.type(input, '192.0.2.128');
  await userEvent.click(form.getByText('应用'));
  expect(await form.findByText('只接收 192.0.2.128 的连接')).toBeInTheDocument();
  await userEvent.clear(input);
  await userEvent.click(form.getByText('应用'));
  expect(await form.findByText(/已取消限制/)).toBeInTheDocument();
});

it('保留手动连接并记住上次的 IP', async () => {
  const first = setup({ packageId: 'com.saved.game' });
  expect(screen.getByLabelText('应用包名')).toHaveValue('com.saved.game');
  await userEvent.click(screen.getByText('通过 ADB 连接'));
  expect(first.props.onConnectADB).toHaveBeenCalledWith('', 'com.saved.game');
  await userEvent.type(screen.getByLabelText('手机 IP'), ' 192.168.0.42 ');
  await userEvent.click(screen.getByText('IP 直连'));
  expect(first.props.onConnectIP).toHaveBeenCalledWith('192.168.0.42', 0);
  first.unmount();
  setup();
  await waitFor(() => expect(screen.getByLabelText('手机 IP')).toHaveValue('192.168.0.42'));
});

it('插线的 iPhone 直接列出，点一下就连接', async () => {
  const { props } = setup({ findIPhones: vi.fn(async () => ({ service: true, detected: false, error: '', devices: [{ serial: 'UDID', name: '测试机', model: 'iPhone14,2', version: '17.2' }] })) });
  const button = await screen.findByRole('button', { name: '连接 测试机' });
  expect(screen.getByText('iPhone14,2 · iOS 17.2 · 先在手机上打开 Unity 2022 开发包')).toBeInTheDocument();
  expect(screen.queryByText('iPhone 插线后没有出现？')).toBeNull();
  await userEvent.click(button);
  expect(props.onConnectIPhone).toHaveBeenCalledWith('UDID');
});

it('没有 iPhone 时说明缺什么，不影响只用安卓的人', async () => {
  setup({ findIPhones: vi.fn(async () => ({ service: false, detected: false, error: '', devices: [] })) });
  expect(await screen.findByRole('button', { name: '连接 com.a.game' })).toBeInTheDocument();
  expect(screen.queryByRole('alert')).toBeNull();
  await userEvent.click(screen.getByText('iPhone 插线后没有出现？'));
  expect(screen.getByText(/安装 iTunes 或「Apple 设备」应用/)).toBeInTheDocument();
});

it.each([[true, '但 Apple 的 USB 服务没有认出它', '重新启动「Apple Mobile Device Service」'], [false, '但没有检测到 Apple 的 USB 服务', '安装 iTunes']])('Windows 认出 iPhone 而 Apple 服务没列出时说明怎么处理（服务运行：%s）', async (service, title, step) => {
  vi.useFakeTimers();
  setup({ findIPhones: vi.fn(async () => ({ service, detected: true, error: '', devices: [] })) });
  await act(() => vi.advanceTimersByTimeAsync(100));
  // 刚插线时先不提示。
  expect(screen.queryByRole('alert')).toBeNull();
  await act(() => vi.advanceTimersByTimeAsync(3100));
  expect(screen.getByRole('alert')).toHaveTextContent(title);
  expect(screen.getByRole('alert').closest('details')).toHaveAttribute('open');
  expect(screen.getByText(new RegExp(step))).toBeInTheDocument();
});
