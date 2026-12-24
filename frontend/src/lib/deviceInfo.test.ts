import { expect, it } from 'vitest';
import type { Status } from '../types';
import { deviceRows, deviceTitle, formatPhoneMemory } from './deviceInfo';

const status: Status = { connected: false, mode: 'profiler', totalFrames: 1, retained: 1, unitySupported: true,
  device: { deviceName: 'AndroidPlayer(11,OPPO_PCGM00@1)', deviceModel: 'OPPO PCGM00', os: 'Android', unityVersion: '2022.3.47f1', appVersion: 'Game' } };
const phone = { serial: 'S1', brand: 'OPPO', model: 'PCGM00', android: '11', sdk: '30', abi: 'arm64-v8a', soc: 'Qualcomm SDM710',
  gpu: 'Qualcomm Adreno 616', screen: '1080x2340', memory: '7812345 kB', ip: '', endpoint: '' };

it('列出 ADB 读取的完整信息', () => {
  expect(Object.fromEntries(deviceRows({ ...status, phone }))).toEqual({
    机型: 'OPPO PCGM00', 系统: 'Android 11（API 30）', 芯片: 'Qualcomm SDM710', GPU: 'Qualcomm Adreno 616', 'CPU 架构': 'arm64-v8a',
    总内存: '7.5 GB', 屏幕: '1080x2340', Unity: '2022.3.47f1', 项目: 'Game',
  });
});

it('旧存档和没有 ADB 的录制用游戏上报的信息，缺少的标为未记录', () => {
  const old = Object.fromEntries(deviceRows({ ...status, phone: { ...phone, soc: '', gpu: '' } }));
  expect([old.芯片, old.GPU, old.屏幕]).toEqual(['未记录', '未记录', '1080x2340']);
  const lan = Object.fromEntries(deviceRows({ ...status, phone: null }));
  expect([lan.机型, lan.系统, lan.总内存]).toEqual(['OPPO PCGM00', 'Android', '未记录']);
});

it('没有设备信息时不显示标题', () => {
  expect(deviceTitle({ ...status, device: { ...status.device, deviceModel: '' } })).toBe('');
  expect(deviceTitle({ ...status, device: { ...status.device, deviceModel: '', os: '微信小游戏' } })).toBe('微信小游戏');
  expect(formatPhoneMemory('8 GB')).toBe('8 GB');
});
