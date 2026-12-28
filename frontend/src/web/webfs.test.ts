import { describe, expect, it, vi } from 'vitest';
import { WebFS } from './webfs';

const encode = (text: string) => new TextEncoder().encode(text);
const decode = (data: Uint8Array) => new TextDecoder().decode(data);

function setup(content = '') {
  const readBlob = vi.fn((_: Blob, start: number, end: number) => encode(content).subarray(start, end));
  const fs = new WebFS(readBlob) as any;
  const run = (name: string, ...args: unknown[]) => {
    let outcome: { error: any; value: any } | undefined;
    fs[name](...args, (error: any, value: any) => { outcome = { error, value }; });
    if (outcome!.error) throw outcome!.error;
    return outcome!.value;
  };
  const { O_RDONLY, O_RDWR, O_CREAT, O_EXCL } = fs.constants;
  return { fs, run, readBlob, READ: O_RDONLY, CREATE: O_RDWR | O_CREAT | O_EXCL };
}

describe('WebFS', () => {
  it('只读取用到的片段，支持顺序读取和指定位置读取', () => {
    const { fs, run, readBlob, READ } = setup('0123456789');
    fs.mount('/files/1/a.upac', new Blob(['0123456789']));
    const fd = run('open', '/files/1/a.upac', READ, 0);
    const buffer = new Uint8Array(4);
    expect(run('read', fd, buffer, 0, 4, null)).toBe(4);
    expect(run('read', fd, buffer, 0, 4, 7)).toBe(3);
    expect(decode(buffer.subarray(0, 3))).toBe('789');
    expect(run('read', fd, buffer, 0, 4, null)).toBe(4);
    expect(decode(buffer)).toBe('4567');
    expect(run('read', fd, buffer, 0, 4, 10)).toBe(0);
    expect(readBlob.mock.calls.map(([, start, end]) => [start, end])).toEqual([[0, 4], [7, 10], [4, 8]]);
    expect(run('fstat', fd).size).toBe(10);
  });

  it('原文件读不出来时返回 EIO，也不能被改写', () => {
    const { fs, run, readBlob, READ, CREATE } = setup();
    fs.mount('/files/1/a.upac', new Blob(['x']));
    readBlob.mockImplementation(() => { throw new Error('NotReadableError'); });
    const fd = run('open', '/files/1/a.upac', READ, 0);
    expect(() => run('read', fd, new Uint8Array(1), 0, 1, 0)).toThrow(expect.objectContaining({ code: 'EIO' }));
    expect(() => run('open', '/files/1/a.upac', fs.constants.O_RDWR, 0)).toThrow(expect.objectContaining({ code: 'EACCES' }));
    expect(() => run('open', '/files/1/a.upac', CREATE, 0)).toThrow(expect.objectContaining({ code: 'EEXIST' }));
    expect(() => run('open', '/missing', READ, 0)).toThrow(expect.objectContaining({ code: 'ENOENT' }));
  });

  it('临时文件删除后仍可读写，跨块内容保持正确', () => {
    const { run, CREATE } = setup();
    const fd = run('open', '/tmp/frames.tmp', CREATE, 0o600);
    run('unlink', '/tmp/frames.tmp');
    expect(() => run('stat', '/tmp/frames.tmp')).toThrow(expect.objectContaining({ code: 'ENOENT' }));
    const data = Uint8Array.from({ length: 3_000_000 }, (_, i) => i % 251);
    run('write', fd, data, 0, data.length, 500_000);
    expect(run('fstat', fd).size).toBe(3_500_000);
    const back = new Uint8Array(data.length);
    expect(run('read', fd, back, 0, back.length, 500_000)).toBe(data.length);
    expect(back.every((value, i) => value === i % 251)).toBe(true);
    run('ftruncate', fd, 10);
    run('ftruncate', fd, 600_000);
    run('read', fd, back, 0, 1, 500_001);
    expect(back[0]).toBe(0);
  });

  it('导出文件关闭并改名后才交给浏览器下载', async () => {
    const { fs, run, CREATE } = setup();
    const fd = run('open', '/download/.adb-log-1', CREATE, 0o600);
    run('write', fd, encode('日志'), 0, 6, null);
    expect(fs.take('/download')).toEqual([]);
    run('close', fd);
    expect(fs.take('/download')).toEqual([]);
    run('rename', '/download/.adb-log-1', '/download/unity.txt');
    const [file] = fs.take('/download');
    expect(file.name).toBe('unity.txt');
    expect(file.blob.size).toBe(6);
    expect(fs.take('/download')).toEqual([]);
  });
});
