import { fs } from './installfs';
import './generated/wasm_exec.js';
import { fetchModule, startEngine, type Engine } from './engine';
import { RemoteFile } from './remote';
import type { FromWorker, ToWorker } from './protocol';

const post = (message: FromWorker) => (self as unknown as Worker).postMessage(message);
let engine: Promise<Engine>;
let stopped = '';

function stop(reason: string) {
  stopped = reason;
  post({ type: 'stopped', reason });
}

self.onmessage = async ({ data }: MessageEvent<ToWorker>) => {
  if (data.type === 'start') {
    engine = startEngine((imports) => fetchModule(data.wasm, imports), (name, value) => post({ type: 'event', name, data: value }), stop);
    engine.catch((error) => { if (!stopped) stop(error instanceof Error ? error.message : String(error)); });
  } else if (data.type === 'mount') {
    fs.mount(data.path, data.file instanceof Blob ? data.file : new RemoteFile(data.file));
  } else {
    try {
      const result = await (await engine).call(data.id, data.args);
      for (const file of fs.take('/download')) post({ type: 'download', ...file });
      post({ type: 'result', call: data.call, result });
    } catch (error) {
      post({ type: 'result', call: data.call, error: error instanceof Error ? error.message : String(error) });
    }
  }
};
