import type { RemoteSource } from './remote';

/** 页面与解析线程之间的消息。 */
export type ToWorker =
  | { type: 'start'; wasm: string }
  | { type: 'mount'; path: string; file: Blob | RemoteSource }
  | { type: 'call'; call: number; id: number; args: string };

export type FromWorker =
  | { type: 'result'; call: number; error?: string; result?: string }
  | { type: 'event'; name: string; data: string }
  | { type: 'download'; name: string; blob: Blob }
  | { type: 'stopped'; reason: string };
