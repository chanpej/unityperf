// 服务器上的解析文件（录制名加 .view）：由 unityperf-cli web-view 生成，按需分段下载。

/** 与 internal/upac/view.go 的 ViewVersion 一致，其他版本的解析文件不使用。 */
const VIEW_VERSION = 1;
const HEADER = 64;
const BLOCK = 64 << 10;
const MAX_REQUEST = 4 << 20;
const MAX_BLOCKS = 512; // 32 MiB

export interface RemoteSource { url: string; size: number }

async function fetchRange(url: string, start: number, end: number): Promise<Response> {
  // 解析文件可能被重新生成，no-cache 让浏览器先向服务器确认，再使用缓存。
  const response = await fetch(url, { headers: { Range: `bytes=${start}-${end - 1}` }, cache: 'no-cache' });
  if (response.status !== 206) {
    void response.body?.cancel();
    throw new Error(`HTTP ${response.status}`);
  }
  return response;
}

/** 解析文件可用时返回它的位置。没有、过期或服务器不支持分段下载时返回 null，改为下载整个录制。 */
export async function findView(recording: string, view: string): Promise<RemoteSource | null> {
  try {
    const [header, original] = await Promise.all([
      fetchRange(view, 0, HEADER).then((response) => response.arrayBuffer()),
      fetch(recording, { method: 'HEAD', cache: 'no-cache' }).catch(() => null),
    ]);
    const data = new DataView(header);
    if (data.byteLength !== HEADER || data.getUint32(0) !== 0x55505657 /* UPVW */ || data.getUint32(4, true) !== VIEW_VERSION) return null;
    const recorded = Number(data.getBigUint64(24, true));
    // 压缩传输时 Content-Length 不是文件大小，无法比较。
    const length = original?.ok && !original.headers.get('Content-Encoding') ? original.headers.get('Content-Length') : null;
    if (length !== null && Number(length) !== recorded) {
      console.warn('UnityPerf：录制已更新，但解析文件没有重新生成，改为下载整个录制。');
      return null;
    }
    return { url: view, size: Number(data.getBigUint64(8, true)) + data.getUint32(16, true) };
  } catch {
    return null;
  }
}

/** 按 64 KiB 分块读取并缓存。连续读取时逐步加大每次下载的量，减少请求次数。 */
export class RemoteFile {
  readonly size: number;
  private url: string;
  private blocks = new Map<number, Promise<Uint8Array>>(); // 最近使用的在最后。
  private next = -1;
  private ahead = 1;

  constructor({ url, size }: RemoteSource) { this.url = url; this.size = size; }

  async read(target: Uint8Array, position: number): Promise<number> {
    const total = Math.max(0, Math.min(target.length, this.size - position));
    for (let at = 0; at < total;) {
      // 大段内容分批取，缓存不会先于使用被淘汰。
      const length = Math.min(total - at, MAX_REQUEST - (position + at) % BLOCK);
      await this.copy(target.subarray(at, at + length), position + at);
      at += length;
    }
    return total;
  }

  private async copy(target: Uint8Array, position: number) {
    const first = Math.floor(position / BLOCK);
    const last = Math.floor((position + target.length - 1) / BLOCK);
    const parts: Promise<Uint8Array>[] = [];
    for (let index = first; index <= last; index++) {
      if (!this.blocks.has(index)) this.request(index, last);
      const block = this.blocks.get(index)!;
      this.blocks.delete(index);
      this.blocks.set(index, block);
      parts.push(block);
    }
    for (const index of this.blocks.keys()) {
      if (this.blocks.size <= MAX_BLOCKS) break;
      this.blocks.delete(index);
    }
    const blocks = await Promise.all(parts);
    blocks.forEach((block, i) => {
      const start = (first + i) * BLOCK;
      const from = Math.max(position, start);
      target.set(block.subarray(from - start, Math.min(position + target.length, start + BLOCK) - start), from - position);
    });
  }

  /** 从 index 开始下载，到 last 或预读的位置为止，遇到已有的块就停。 */
  private request(index: number, last: number) {
    this.ahead = index === this.next ? Math.min(this.ahead * 2, MAX_REQUEST / BLOCK) : 1;
    const limit = Math.min(Math.max(last + 1, index + this.ahead), Math.ceil(this.size / BLOCK));
    let end = index + 1;
    while (end < limit && !this.blocks.has(end)) end++;
    this.next = end;
    const data = this.download(index * BLOCK, Math.min(end * BLOCK, this.size));
    for (let i = index; i < end; i++) {
      const block = data.then((bytes) => bytes.subarray((i - index) * BLOCK, (i - index + 1) * BLOCK));
      // 失败的块不留在缓存里，下次读取会重新下载。预读的块可能没有人等待。
      block.catch(() => { if (this.blocks.get(i) === block) this.blocks.delete(i); });
      this.blocks.set(i, block);
    }
  }

  private async download(start: number, end: number): Promise<Uint8Array> {
    for (let retry = true; ; retry = false) {
      try {
        const bytes = new Uint8Array(await (await fetchRange(this.url, start, end)).arrayBuffer());
        if (bytes.length !== end - start) throw new Error(`应为 ${end - start} 字节，实际 ${bytes.length}`);
        return bytes;
      } catch (error) {
        if (!retry) { console.warn('UnityPerf：读取解析文件失败', error); throw error; }
      }
    }
  }
}
