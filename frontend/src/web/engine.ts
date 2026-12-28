import type { WebFS } from './webfs';

/** Go 程序启动后在宿主对象上登记的入口，见 cmd/unityperf-web。 */
export interface Engine {
  call(id: number, args: string): Promise<string>;
}

type GoRuntime = { importObject: WebAssembly.Imports; run(instance: WebAssembly.Instance): Promise<void> };
type Host = {
  emit(name: string, data: string): void;
  ready(): void;
  call?(id: number, args: string, done: (error: string | null, result: string | null) => void): void;
};

/** 需要先加载 wasm_exec.js，且 globalThis.fs 已经是 WebFS。 */
export async function startEngine(
  load: (imports: WebAssembly.Imports) => Promise<WebAssembly.Instance>,
  emit: Host['emit'], stopped: (reason: string) => void,
): Promise<Engine> {
  const scope = globalThis as unknown as { Go: new () => GoRuntime; unityperfHost: Host; fs: WebFS };
  const go = new scope.Go();
  const instance = await load(go.importObject);
  await new Promise<void>((resolve, reject) => {
    scope.unityperfHost = { emit, ready: resolve };
    const end = (reason: string) => { reject(new Error(reason)); stopped(reason); };
    go.run(instance).then(() => end('解析程序已退出，可能是内存不足。请刷新页面。'), (error) => end(String(error)));
  });
  const { call } = scope.unityperfHost;
  return {
    call: (id, args) => new Promise((resolve, reject) => {
      call!(id, args, (error, result) => error !== null ? reject(new Error(error)) : resolve(result ?? 'null'));
    }),
  };
}

/** 解压后再编译，不依赖网站是否为 .wasm 配置了压缩和 MIME 类型。 */
export async function fetchModule(url: string, imports: WebAssembly.Imports): Promise<WebAssembly.Instance> {
  const response = await fetch(url);
  if (!response.ok || !response.body) throw new Error(`无法下载解析程序（HTTP ${response.status}）`);
  const module = new Response(response.body.pipeThrough(new DecompressionStream('gzip')), { headers: { 'Content-Type': 'application/wasm' } });
  return (await WebAssembly.instantiateStreaming(module, imports)).instance;
}
