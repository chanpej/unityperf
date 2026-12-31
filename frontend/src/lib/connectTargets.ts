import type { DeviceGames, IPhone, LANGame, WirelessLink } from '../../bindings/unityperf/services/models';

export interface Phone {
  serial: string; model: string; brand: string; android: string; abi: string;
  screen: string; memory: string; ip: string; endpoint: string; soc?: string; gpu?: string;
}
export interface PhoneList {
  ip: string; endpoint: string; error: string; devices: Phone[]; wireless?: WirelessLink[] | null;
}

export interface ConnectRow {
  key: string;
  title: string;
  detail: string;
  badge: string;
  /** 可以直接连接的目标。没有时说明原因写在 detail。 */
  target?: { serial: string; packageId: string } | { host: string; port: number } | { iphone: string };
  /** 目标是猜测的，按钮文案要说明。 */
  uncertain?: boolean;
  /** 这台手机正在使用的无线 ADB 连接，可单独断开。 */
  wireless: string[];
  tooltip?: string;
}

/** 无线 ADB 的序列号是 IP:端口，或已配对设备的服务名。 */
export const isWirelessSerial = (serial: string) => /^\d+(\.\d+){3}:\d+$/.test(serial) || serial.includes('._adb-tls-connect.');

export const phoneName = (phone: Phone) => [phone.brand, phone.model].filter(Boolean).join(' ') || phone.serial;

/** 已连接时不再查找游戏，只列出手机。 */
export function phoneRows(phones: PhoneList | undefined): ConnectRow[] {
  return connectRows(phones, [], []).map((row) => {
    const phone = phones?.devices.find((item) => item.serial === row.key);
    return phone ? { ...row, detail: [phone.android && `Android ${phone.android}`, phone.soc, phone.gpu, phone.ip].filter(Boolean).join(' · ') } : row;
  });
}

/** 把 ADB 手机、手机上的游戏、插线的 iPhone 和局域网宣告合并成一个列表，同一个游戏只出现一次。 */
export function connectRows(phones: PhoneList | undefined, games: DeviceGames[], lan: LANGame[], iphones: IPhone[] = []): ConnectRow[] {
  const rows: ConnectRow[] = [];
  const onADB = new Set<string>();
  const announced = new Set(lan.map((game) => game.host));
  const links = phones?.wireless ?? [];
  for (const phone of phones?.devices ?? []) {
    const wireless = links.filter((link) => link.phone === phone.serial).map((link) => link.serial);
    const found = games.find((item) => item.serial === phone.serial);
    const device = [phoneName(phone), phone.android && `Android ${phone.android}`].filter(Boolean).join(' · ');
    const base = {
      badge: isWirelessSerial(phone.serial) ? '无线 ADB' : 'USB',
      tooltip: [phone.serial, phone.ip, phone.soc, phone.gpu, phone.screen, phone.memory, phone.abi].filter(Boolean).join('\n'),
    };
    const packages = found?.packages ?? [];
    packages.forEach((packageId, index) => rows.push({
      ...base, key: `${phone.serial}/${packageId}`, title: packageId, detail: device,
      target: { serial: phone.serial, packageId }, wireless: index === 0 ? wireless : [],
    }));
    if (packages.length) {
      if (phone.ip) onADB.add(phone.ip);
      continue;
    }
    rows.push(found?.foreground
      ? { ...base, key: phone.serial, title: found.foreground, detail: `${device} · 手机不允许读取游戏列表，这是当前前台应用`,
          target: { serial: phone.serial, packageId: found.foreground }, uncertain: true, wireless }
      : { ...base, key: phone.serial, title: phoneName(phone), wireless,
          detail: !found ? '正在查找游戏…' : announced.has(phone.ip) ? '可以通过局域网连接这台手机上的游戏' : '没有正在运行的 Unity 开发包，打开游戏后会自动出现' });
  }
  for (const link of links) {
    if (!link.phone) rows.push({ key: link.serial, title: link.serial, detail: link.online ? '未读到设备信息' : '离线或未授权，请在手机上允许调试，或断开后重连', badge: '无线 ADB', wireless: [link.serial] });
  }
  // 无法事先知道 iPhone 上有没有游戏，连接时才查找。
  for (const { serial, name, model, version } of iphones) {
    rows.push({ key: `ios/${serial}`, title: name || 'iPhone', badge: 'USB', wireless: [], uncertain: true, tooltip: serial, target: { iphone: serial },
      detail: [model, version && `iOS ${version}`, name ? '先在手机上打开 Unity 2022 开发包' : '请解锁手机并点「信任」'].filter(Boolean).join(' · ') });
  }
  for (const game of lan) {
    if (onADB.has(game.host)) continue;
    rows.push({ key: `${game.host}:${game.port}`, title: game.name || game.device, badge: game.host.startsWith('127.') ? '本机' : '局域网', wireless: [],
      detail: [game.name && game.device, `${game.host}:${game.port}`].filter(Boolean).join(' · '), target: { host: game.host, port: game.port } });
  }
  // 能直接连接的排在前面。
  return rows.sort((left, right) => rank(left) - rank(right));
}

const rank = (row: ConnectRow) => (!row.target ? 2 : row.uncertain ? 1 : 0);
