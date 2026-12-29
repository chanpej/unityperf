// 网页构建用它替换 @wailsio/runtime，界面和自动生成的绑定不需要改动。
import wasm from './generated/unityperf.bin?url';
import type { FromWorker, ToWorker } from './protocol';
import type { RemoteSource } from './remote';

type Handler = (event: { name: string; data: any }) => void;
type Filter = { DisplayName?: string; Pattern?: string };

const worker = new Worker(new URL('./worker.ts', import.meta.url), { type: 'module', name: 'unityperf' });
const send = (message: ToWorker) => worker.postMessage(message);
const pending = new Map<number, { resolve: (value: any) => void; reject: (error: Error) => void }>();
const handlers = new Map<string, Set<Handler>>();
const waiting = new Map<string, () => void>();
let calls = 0;
let mounts = 0;
let stopped = '';

function stop(reason: string) {
  stopped ||= reason;
  for (const { reject } of pending.values()) reject(new Error(stopped));
  pending.clear();
}

worker.onmessage = ({ data }: MessageEvent<FromWorker>) => {
  if (data.type === 'event') {
    emit(data.name, JSON.parse(data.data));
  } else if (data.type === 'download') {
    download(data.name, data.blob);
  } else if (data.type === 'stopped') {
    stop(data.reason);
  } else {
    const call = pending.get(data.call);
    pending.delete(data.call);
    if (data.error !== undefined) call?.reject(new Error(data.error));
    else call?.resolve(JSON.parse(data.result ?? 'null'));
  }
};
worker.onerror = (event) => stop(event.message || '无法启动解析线程，请刷新页面');
send({ type: 'start', wasm: new URL(wasm, document.baseURI).href });

function download(name: string, blob: Blob) {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(blob);
  link.download = name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 60_000);
}

export function emit(name: string, data: unknown) {
  handlers.get(name)?.forEach((handler) => handler({ name, data }));
}

/** 界面开始监听 name 之后完成，用来避免丢失最早的事件。 */
export function listening(name: string): Promise<void> {
  return new Promise((resolve) => { if (handlers.get(name)?.size) resolve(); else waiting.set(name, resolve); });
}

/** 把浏览器里的文件或服务器上的解析文件交给解析线程，返回可用于加载的路径。 */
export function mount(file: Blob | RemoteSource, name: string): string {
  const path = `/files/${++mounts}/${name.replace(/[\\/]/g, '_')}`;
  send({ type: 'mount', path, file });
  return path;
}

export const Call = {
  ByID: (id: number, ...args: unknown[]) => new Promise<any>((resolve, reject) => {
    if (stopped) { reject(new Error(stopped)); return; }
    pending.set(++calls, { resolve, reject });
    send({ type: 'call', call: calls, id, args: JSON.stringify(args.map((arg) => arg ?? null)) });
  }),
};

export const Events = {
  On(name: string, handler: Handler) {
    if (!handlers.has(name)) handlers.set(name, new Set());
    handlers.get(name)!.add(handler);
    waiting.get(name)?.();
    waiting.delete(name);
    return () => { handlers.get(name)?.delete(handler); };
  },
};

export const Dialogs = {
  OpenFile: ({ Filters }: { Filters?: Filter[] }) => new Promise<string>((resolve) => {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = (Filters ?? []).flatMap((filter) => (filter.Pattern ?? '').split(';')).map((pattern) => pattern.replace('*', '')).join(',');
    input.onchange = () => resolve(input.files?.[0] ? mount(input.files[0], input.files[0].name) : '');
    input.oncancel = () => resolve('');
    input.click();
  }),
  /** 写到这个目录的文件会由浏览器下载。 */
  SaveFile: async ({ Filename }: { Filename?: string }) => `/download/${(Filename || 'unityperf').replace(/[\\/]/g, '_')}`,
};

export const Window = {
  Minimise: async () => {}, ToggleMaximise: async () => {}, Close: async () => {}, IsMaximised: async () => false,
};

export const CancellablePromise = Promise;
export const Create = { Events: {} };
