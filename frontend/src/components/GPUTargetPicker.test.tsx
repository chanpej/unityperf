import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { GPUTarget } from '../../bindings/unityperf/services/models';
import { GPUTargetPicker } from './GPUTargetPicker';

const inspect = vi.hoisted(() => vi.fn());
vi.mock('../../bindings/unityperf/services/perfservice', () => ({InspectGPUTarget: inspect}));

const one = {serial: 'usb1', model: 'Galaxy', android: '10'};
const two = {...one, serial: 'usb2'};
const target: GPUTarget = {
  serial: one.serial, packageId: 'com.game.demo', activity: 'com.game.Main', gpu: 'Adreno 630',
  apiLevel: 29, abi: 'arm64-v8a', debuggable: true, foreground: true, running: true,
};
const onTarget = vi.fn();
const props = {phones: [one], packageId: 'com.old.demo', disabled: false, onTarget};
const device = () => screen.getByLabelText('抓帧设备');
const pkg = () => screen.getByLabelText('抓帧应用包名');

beforeEach(() => {
  vi.resetAllMocks();
  inspect.mockImplementation(async (serial, packageId) => ({...target, serial, packageId: packageId || target.packageId}));
});

describe('GPUTargetPicker', () => {
  it('reads the foreground app by default, without using a stale package or rechecking on every phone poll', async () => {
    const view = render(<GPUTargetPicker {...props}/>);
    await screen.findByText(target.packageId);
    expect(inspect).toHaveBeenCalledWith(one.serial, '');
    expect(pkg()).toHaveValue('');
    expect(onTarget).toHaveBeenLastCalledWith(target);
    for (const value of ['Adreno 630', 'API 29', '可调试', '前台运行']) expect(screen.getByText(value)).toBeVisible();
    view.rerender(<GPUTargetPicker {...props} phones={[{...one}]}/>);
    expect(inspect).toHaveBeenCalledOnce();
    view.rerender(<GPUTargetPicker {...props} disabled/>);
    for (const control of [device(), pkg(), ...screen.getAllByRole('button')]) expect(control).toBeDisabled();
    expect(onTarget).toHaveBeenLastCalledWith(target);
  });

  it('waits for an explicit choice among multiple phones and never substitutes a different device after disconnect', async () => {
    const view = render(<GPUTargetPicker {...props} phones={[]}/>);
    expect(screen.getByRole('status')).toHaveTextContent('USB 调试');
    view.rerender(<GPUTargetPicker {...props} phones={[one, two]}/>);
    expect(device()).toHaveValue('');
    expect(screen.getByText('读取前台')).toBeDisabled();
    expect(inspect).not.toHaveBeenCalled();
    fireEvent.change(device(), {target: {value: two.serial}});
    await screen.findByText(target.packageId);
    expect(onTarget).toHaveBeenLastCalledWith({...target, serial: two.serial});
    view.rerender(<GPUTargetPicker {...props}/>);
    expect(device()).toHaveValue('');
    expect(onTarget).toHaveBeenLastCalledWith(undefined);
    expect(screen.queryByText(target.packageId)).toBeNull();
    expect(inspect).toHaveBeenCalledOnce();
  });

  it('clears the previous target while editing, retains the typed package on device changes and can return to foreground', async () => {
    render(<GPUTargetPicker {...props} phones={[one, two]}/>);
    fireEvent.change(device(), {target: {value: one.serial}});
    await screen.findByText(target.packageId);
    fireEvent.change(pkg(), {target: {value: 'com.other.game'}});
    expect(onTarget).toHaveBeenLastCalledWith(undefined);
    expect(screen.queryByText(target.packageId)).toBeNull();
    fireEvent.keyDown(pkg(), {key: 'Enter'});
    await screen.findByText('com.other.game');
    expect(inspect).toHaveBeenLastCalledWith(one.serial, 'com.other.game');
    fireEvent.change(device(), {target: {value: two.serial}});
    expect(onTarget).toHaveBeenLastCalledWith(undefined);
    await screen.findByText('com.other.game');
    expect(inspect).toHaveBeenLastCalledWith(two.serial, 'com.other.game');
    fireEvent.click(screen.getByText('读取前台'));
    await screen.findByText(target.packageId);
    expect(pkg()).toHaveValue('');
    expect(inspect).toHaveBeenLastCalledWith(two.serial, '');
  });

  it('ignores late replies from the previous phone', async () => {
    let finish!: (result: GPUTarget) => void;
    inspect.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    render(<GPUTargetPicker {...props} phones={[one, two]}/>);
    fireEvent.change(device(), {target: {value: one.serial}});
    await waitFor(() => expect(inspect).toHaveBeenCalledOnce());
    fireEvent.change(device(), {target: {value: two.serial}});
    await screen.findByText(target.packageId);
    await act(async () => finish({...target, packageId: 'com.late.reply'}));
    expect(onTarget).toHaveBeenLastCalledWith({...target, serial: two.serial});
    expect(screen.queryByText('com.late.reply')).toBeNull();
  });

  it('reports errors and retries without keeping stale selection data', async () => {
    inspect.mockRejectedValueOnce(new Error('设备未授权'));
    inspect.mockResolvedValueOnce({...target, debuggable: false, running: false, foreground: false});
    render(<GPUTargetPicker {...props}/>);
    expect(await screen.findByRole('alert')).toHaveTextContent('设备未授权');
    expect(onTarget).toHaveBeenLastCalledWith(undefined);
    fireEvent.click(screen.getByText('检测'));
    await screen.findByText('不可调试');
    expect(screen.getByText('未运行')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
