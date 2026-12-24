import type { PhoneInfo } from '../../bindings/unityperf/services/models';
import type { Status } from '../types';

const missing = '未记录';

/** 录制所用设备的简称。没有设备信息时返回空。 */
export function deviceTitle(status: Status): string {
  const { phone, device } = status;
  if (phone) return [phone.brand, phone.model].filter(Boolean).join(' ') || phone.serial;
  if (device.deviceModel) return device.deviceModel;
  return device.os === '微信小游戏' ? device.os : '';
}

/** 把 "7812345 kB" 换算成 GB。 */
export function formatPhoneMemory(value: string): string {
  const kb = /^(\d+) kB$/i.exec(value.trim());
  return kb ? `${(Number(kb[1]) / 1048576).toFixed(1)} GB` : value;
}

/** 设备信息列表。旧存档或没有连接 ADB 时缺少的项目标为未记录。 */
export function deviceRows(status: Status): [string, string][] {
  const { device } = status;
  const phone: Partial<PhoneInfo> = status.phone ?? {};
  const android = phone.android && `Android ${phone.android}${phone.sdk ? `（API ${phone.sdk}）` : ''}`;
  return ([
    ['机型', deviceTitle(status)],
    ['系统', android || device.os],
    ['芯片', phone.soc],
    ['GPU', phone.gpu],
    ['CPU 架构', phone.abi],
    ['总内存', phone.memory && formatPhoneMemory(phone.memory)],
    ['屏幕', phone.screen],
    ['Unity', device.unityVersion],
    ['项目', device.appVersion],
  ] as [string, string | undefined][]).map(([name, value]) => [name, value || missing]);
}
