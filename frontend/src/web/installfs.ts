import { WebFS } from './webfs';

// 必须先于 wasm_exec.js 执行，它只在没有 fs 时才安装自己的空实现。
export const fs = new WebFS();
(globalThis as unknown as { fs: WebFS }).fs = fs;
