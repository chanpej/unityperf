import { expect, it } from 'vitest';
import { connectRows, type Phone, type PhoneList } from './connectTargets';

const phone = (override: Partial<Phone>): Phone => ({ serial: 'USB1', brand: 'OPPO', model: 'PCGM00', android: '11', abi: 'arm64-v8a',
  screen: '1080x2340', memory: '', ip: '192.168.1.23', endpoint: '192.168.1.23:5555', ...override });
const list = (devices: Phone[], wireless: PhoneList['wireless'] = []): PhoneList => ({ ip: '', endpoint: '', error: '', devices, wireless });

it('同一台手机的游戏只出现一次，优先用 ADB 连接', () => {
  const rows = connectRows(list([phone({})], [{ serial: '192.168.1.23:5555', online: true, phone: 'USB1' }]),
    [{ serial: 'USB1', packages: ['com.a.game', 'com.b.game'], foreground: '' }, { serial: '192.168.1.23:5555', packages: ['com.a.game'], foreground: '' }],
    [{ host: '192.168.1.23', port: 55000, name: 'A', device: 'OPPO' }, { host: '192.168.1.40', port: 55001, name: 'B', device: 'Pixel' }]);
  expect(rows.map((row) => [row.title, row.badge, row.target])).toEqual([
    ['com.a.game', 'USB', { serial: 'USB1', packageId: 'com.a.game' }],
    ['com.b.game', 'USB', { serial: 'USB1', packageId: 'com.b.game' }],
    ['B', '局域网', { host: '192.168.1.40', port: 55001 }],
  ]);
  // 断开无线 ADB 只出现一次。
  expect(rows.map((row) => row.wireless)).toEqual([['192.168.1.23:5555'], [], []]);
  expect(new Set(rows.map((row) => row.key)).size).toBe(rows.length);
});

it('不能连接的手机说明原因，并排在可连接的后面', () => {
  const phones = list([
    phone({ serial: 'IDLE', model: 'Idle', ip: '' }),
    phone({ serial: 'LAN', model: 'Lan', ip: '192.168.1.50' }),
    phone({ serial: 'NEW', model: 'New', ip: '' }),
    phone({ serial: '192.168.1.60:37001', model: 'Guess', ip: '192.168.1.60' }),
  ], [{ serial: '192.168.1.77:5555', online: false, phone: '' }]);
  const rows = connectRows(phones, [
    { serial: 'IDLE', packages: [], foreground: '' }, { serial: 'LAN', packages: [], foreground: '' },
    { serial: '192.168.1.60:37001', packages: [], foreground: 'com.front.app' },
  ], [{ host: '192.168.1.50', port: 55000, name: '', device: 'Lan' }]);
  const text = (title: string) => rows.find((row) => row.title === title)?.detail;
  expect(rows[0].target).toEqual({ host: '192.168.1.50', port: 55000 });
  expect(rows[1]).toMatchObject({ title: 'com.front.app', uncertain: true, badge: '无线 ADB' });
  expect(rows.slice(2).every((row) => !row.target)).toBe(true);
  expect(text('OPPO Idle')).toContain('打开游戏后会自动出现');
  expect(text('OPPO Lan')).toContain('局域网');
  expect(text('OPPO New')).toBe('正在查找游戏…');
  expect(rows.find((row) => row.title === '192.168.1.77:5555')).toMatchObject({ detail: expect.stringContaining('离线'), wireless: ['192.168.1.77:5555'] });
});

it('同一台电脑上的开发包标为本机', () => {
  expect(connectRows(undefined, [], [{ host: '127.0.0.1', port: 55003, name: '桌面版', device: 'PC' }])[0]).toMatchObject({ title: '桌面版', badge: '本机' });
});

it('还没有数据时返回空列表', () => expect(connectRows(undefined, [], [])).toEqual([]));
