// @ts-ignore 项目没有安装 Node 类型。
import { existsSync, readFileSync } from 'node:fs';
// @ts-ignore
import { gunzipSync } from 'node:zlib';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import type { FrameData } from '../types';
import { RemoteFile } from './remote';
import { WebFS } from './webfs';
import { startEngine, type Engine } from './engine';

// 测试从 frontend 目录运行。
const generated = 'src/web/generated/';
const built = existsSync(`${generated}unityperf.bin`);
const source = readFileSync('bindings/unityperf/services/perfservice.ts', 'utf8');

// 运行真正的解析程序。先执行 node build/web/build.mjs --engine-only，否则跳过。
describe.skipIf(!built)('网页版解析程序', () => {
  let engine: Engine;
  let fs: WebFS;
  const events: { name: string; data: any }[] = [];
  const call = async (method: string, ...args: unknown[]) => {
    const id = new RegExp(`function ${method}\\([^]*?ByID\\((\\d+)`).exec(source)![1];
    return JSON.parse(await engine.call(Number(id), JSON.stringify(args)));
  };

  beforeAll(async () => {
    fs = new WebFS((blob, start, end) => (blob as any).data.subarray(start, end));
    vi.stubGlobal('fs', fs);
    const script = readFileSync(`${generated}wasm_exec.js`, 'utf8');
    new Function(script)();
    const bytes = gunzipSync(readFileSync(`${generated}unityperf.bin`));
    engine = await startEngine(
      async (imports) => (await WebAssembly.instantiate(bytes, imports)).instance,
      (name, data) => events.push({ name, data: JSON.parse(data) }), () => {},
    );
  }, 60_000);

  it('打开示例、导出再按文件重新加载，帧和调用树一致', async () => {
    const count = await call('OpenExample');
    expect(count).toBeGreaterThan(0);
    // 其余字段含解码时刻和求和顺序带来的末位误差，每次加载略有不同。
    const read = async () => [(await call('Frames', 0, count)).map(({ frameIndex, cpuTimeMs, batches, usedMemMB }: FrameData) => ({ frameIndex, cpuTimeMs, batches, usedMemMB })), await call('FrameHierarchy', 0)];
    const before = await read();
    expect(before[1].length).toBeGreaterThan(0);

    await call('ExportCapture', '/download/示例.upac');
    const [file] = fs.take('/download');
    expect(file.name).toBe('示例.upac');
    const blob = Object.assign(file.blob, { data: new Uint8Array(await file.blob.arrayBuffer()) });
    fs.mount('/files/1/示例.upac', blob);
    expect(await call('ImportCapture', '/files/1/示例.upac')).toBe(count);
    expect(await call('Status')).toMatchObject({ connected: false, retained: count, sourceFile: '/files/1/示例.upac' });
    expect(await read()).toEqual(before);
    expect(events.some(({ name, data }) => name === 'perf:import-progress' && data.fileName === '示例.upac')).toBe(true);
  }, 60_000);

  it('可以从服务器分段读取', async () => {
    const count = await call('OpenExample').catch(() => call('FrameCount'));
    const hierarchy = await call('FrameHierarchy', 3);
    await call('ExportCapture', '/download/remote.upac');
    const bytes = new Uint8Array(await fs.take('/download')[0].blob.arrayBuffer());
    vi.stubGlobal('fetch', async (_: string, { headers }: { headers: { Range: string } }) => {
      const [from, to] = headers.Range.slice(6).split('-').map(Number);
      return new Response(bytes.slice(from, to + 1), { status: 206 });
    });
    fs.mount('/files/3/remote.upac', new RemoteFile({ url: '/remote', size: bytes.length }));
    expect(await call('ImportCapture', '/files/3/remote.upac')).toBe(count);
    expect(await call('FrameHierarchy', 3)).toEqual(hierarchy);
  }, 60_000);

  it('损坏的文件和桌面专用功能返回可读的错误', async () => {
    fs.mount('/files/2/bad.upac', Object.assign(new Blob(['bad!']), { data: new TextEncoder().encode('bad!') }));
    await expect(call('ImportCapture', '/files/2/bad.upac')).rejects.toThrow('UPAC');
    await expect(call('ShowMemoryWindow')).rejects.toThrow('桌面版');
  });
});
