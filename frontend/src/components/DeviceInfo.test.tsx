import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import type { Status } from '../types';
import { DeviceInfo } from './DeviceInfo';

const status: Status = { connected: false, mode: 'profiler', totalFrames: 1, retained: 1, unitySupported: true, sourceFile: 'a.upac',
  device: { deviceName: '', deviceModel: 'OPPO PCGM00', os: 'Android', unityVersion: '2022.3.47f1', appVersion: '' } };

it('打开存档后可以查看录制设备，并说明信息不全的原因', async () => {
  render(<DeviceInfo status={status} />);
  await userEvent.click(screen.getByRole('button', { name: '录制设备：OPPO PCGM00' }));
  const dialog = screen.getByRole('dialog', { name: '录制设备' });
  expect(dialog).toHaveTextContent('芯片未记录');
  expect(dialog).toHaveTextContent('没有连接 ADB');
  await userEvent.keyboard('{Escape}');
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('没有录制时不显示', () => {
  const { container } = render(<DeviceInfo status={{ ...status, sourceFile: '', retained: 0 }} />);
  expect(container).toBeEmptyDOMElement();
});
