import { afterEach, describe, expect, it, vi } from 'vitest';
import { findView, RemoteFile } from './remote';
import { WebFS } from './webfs';

const KB = 1024;
afterEach(() => vi.unstubAllGlobals());

/** 支持分段下载的服务器，记录每次请求的范围。 */
function serve(files: Record<string, Uint8Array>) {
  const ranges: [number, number][] = [];
  const fetch = vi.fn(async (url: string, options: RequestInit = {}) => {
    const file = files[url];
    if (!file) return new Response('', { status: 404 });
    if (options.method === 'HEAD') return new Response(null, { headers: { 'Content-Length': String(file.length) } });
    const [, from, to] = /^bytes=(\d+)-(\d+)$/.exec((options.headers as Record<string, string>).Range)!;
    ranges.push([Number(from), Number(to) + 1]);
    return new Response(file.slice(Number(from), Number(to) + 1) as BodyInit, { status: 206 });
  });
  vi.stubGlobal('fetch', fetch);
  return { ranges, fetch };
}

function header({ version = 1, source = 10 } = {}) {
  const bytes = new Uint8Array(64);
  const data = new DataView(bytes.buffer);
  bytes.set(new TextEncoder().encode('UPVW'));
  data.setUint32(4, version, true);
  data.setBigUint64(8, 1000n, true);
  data.setUint32(16, 234, true);
  data.setBigUint64(24, BigInt(source), true);
  return bytes;
}

describe('findView', () => {
  const original = new Uint8Array(10);

  it('解析文件与录制相符时使用，原录制已删除时也可以使用', async () => {
    serve({ '/a.upac': original, '/a.upac.view': header() });
    expect(await findView('/a.upac', '/a.upac.view')).toEqual({ url: '/a.upac.view', size: 1234 });
    serve({ '/a.upac.view': header() });
    expect(await findView('/a.upac', '/a.upac.view')).toEqual({ url: '/a.upac.view', size: 1234 });
  });

  it('没有、过期、版本不同或服务器不支持分段下载时改为下载整个录制', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    for (const view of [undefined, header({ source: 11 }), header({ version: 2 }), new Uint8Array(64), new Uint8Array(5)]) {
      serve({ '/a.upac': original, ...(view && { '/a.upac.view': view }) });
      expect(await findView('/a.upac', '/a.upac.view')).toBeNull();
    }
    vi.stubGlobal('fetch', async () => new Response('<!doctype html>'));
    expect(await findView('/a.upac', '/a.upac.view')).toBeNull();
    vi.stubGlobal('fetch', async () => { throw new TypeError('Failed to fetch'); });
    expect(await findView('/a.upac', '/a.upac.view')).toBeNull();
  });
});

describe('RemoteFile', () => {
  const content = Uint8Array.from({ length: 10_000 * KB + 7 }, (_, i) => (i * 31 + (i >> 9)) % 251);
  const open = () => ({ ...serve({ '/v': content }), file: new RemoteFile({ url: '/v', size: content.length }) });
  const same = (bytes: Uint8Array, start: number) => bytes.every((value, i) => value === content[start + i]);

  it('只下载用到的部分，读过的不再下载', async () => {
    const { file, ranges } = open();
    const buffer = new Uint8Array(100);
    expect(await file.read(buffer, 500 * KB)).toBe(100);
    expect(same(buffer, 500 * KB)).toBe(true);
    expect(ranges).toEqual([[448 * KB, 512 * KB]]);
    await file.read(buffer, 450 * KB);
    expect(ranges).toHaveLength(1);
    expect(await file.read(buffer, content.length - 5)).toBe(5);
    expect(same(buffer.subarray(0, 5), content.length - 5)).toBe(true);
    expect(await file.read(buffer, content.length)).toBe(0);
  });

  it('并发读取共用一次下载，连续读取会合并请求', async () => {
    const { file, ranges } = open();
    await Promise.all([1, 2, 3].map((at) => file.read(new Uint8Array(10), at)));
    expect(ranges).toHaveLength(1);
    for (let at = 0; at < content.length; at += 20 * KB) {
      const buffer = new Uint8Array(20 * KB);
      const count = await file.read(buffer, at);
      expect(same(buffer.subarray(0, count), at)).toBe(true);
    }
    expect(ranges.length).toBeLessThan(12);
    // 每个字节只下载一次。
    expect(ranges.reduce((sum, [from, to]) => sum + to - from, 0)).toBe(content.length);
  });

  it('一次读取全部内容时分批下载', async () => {
    const { file, ranges } = open();
    const buffer = new Uint8Array(content.length);
    expect(await file.read(buffer, 0)).toBe(content.length);
    expect(same(buffer, 0)).toBe(true);
    expect(Math.max(...ranges.map(([from, to]) => to - from))).toBeLessThanOrEqual(4096 * KB);
  });

  it('下载失败重试一次，仍失败则报错，之后可以恢复', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { file, fetch } = open();
    fetch.mockRejectedValueOnce(new TypeError('offline'));
    expect(await file.read(new Uint8Array(4), 0)).toBe(4);
    fetch.mockRejectedValueOnce(new TypeError('offline')).mockRejectedValueOnce(new TypeError('offline'));
    await expect(file.read(new Uint8Array(4), 900 * KB)).rejects.toThrow('offline');
    expect(await file.read(new Uint8Array(4), 900 * KB)).toBe(4);
  });

  it('挂载到 WebFS 后可以顺序或按位置读取，失败时返回 EIO', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { file, fetch } = open();
    const fs = new WebFS(() => { throw new Error('不应读取 Blob'); });
    fs.mount('/files/1/a.upac', file);
    const run = (name: 'open' | 'read' | 'fstat', ...args: any[]) => new Promise<any>((resolve, reject) =>
      (fs[name] as any)(...args, (error: any, value: any) => error ? reject(error) : resolve(value)));
    const fd = await run('open', '/files/1/a.upac', 0, 0);
    expect((await run('fstat', fd)).size).toBe(content.length);
    const buffer = new Uint8Array(12);
    expect(await run('read', fd, buffer, 2, 5, null)).toBe(5);
    expect(await run('read', fd, buffer, 7, 5, null)).toBe(5);
    expect(same(buffer.subarray(2), 0)).toBe(true);
    await expect(run('open', '/files/1/a.upac', 2, 0)).rejects.toMatchObject({ code: 'EACCES' });
    fetch.mockRejectedValue(new TypeError('offline'));
    await expect(run('read', fd, buffer, 0, 5, 5000 * KB)).rejects.toMatchObject({ code: 'EIO' });
    expect(fs.take('/files/1')).toEqual([]);
  });
});
