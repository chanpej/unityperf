// Go 的 js/wasm 运行时通过 Node 风格的 globalThis.fs 访问文件。这里实现其中用到的部分：
// 用户选择的录制按需从 Blob 读取，服务器上的解析文件按需下载，都不整份载入；临时文件和导出文件保存在内存里。

import { RemoteFile } from './remote';

type Callback<T = unknown> = (error: Error | null, value?: T) => void;
export type ReadBlob = (blob: Blob, start: number, end: number) => Uint8Array;

// 只在 Worker 中存在，DOM 类型库没有声明。
declare class FileReaderSync { readAsArrayBuffer(blob: Blob): ArrayBuffer }

const CHUNK = 1 << 20;
const S_IFDIR = 0o040000;
const S_IFREG = 0o100000;

const readInWorker: ReadBlob = (blob, start, end) =>
  new Uint8Array(new FileReaderSync().readAsArrayBuffer(blob.slice(start, end)));

/** 分块保存，追加写入时不必反复搬动已有内容。 */
class MemoryFile {
  size = 0;
  private chunks: Uint8Array[] = [];

  read(target: Uint8Array, position: number): number {
    const total = Math.max(0, Math.min(target.length, this.size - position));
    this.walk(position, total, (chunk, from, at, length) => target.set(chunk.subarray(from, from + length), at));
    return total;
  }
  write(source: Uint8Array, position: number): number {
    this.resize(Math.max(this.size, position + source.length));
    this.walk(position, source.length, (chunk, from, at, length) => chunk.set(source.subarray(at, at + length), from));
    return source.length;
  }
  resize(size: number) {
    if (size < this.size) {
      this.chunks.length = Math.ceil(size / CHUNK);
      if (size % CHUNK) this.chunks[this.chunks.length - 1].fill(0, size % CHUNK);
    }
    while (this.chunks.length * CHUNK < size) this.chunks.push(new Uint8Array(CHUNK));
    this.size = size;
  }
  toBlob(): Blob {
    return new Blob(this.chunks.map((chunk, i) => chunk.subarray(0, Math.min(CHUNK, this.size - i * CHUNK))) as BlobPart[]);
  }
  private walk(position: number, total: number, visit: (chunk: Uint8Array, from: number, at: number, length: number) => void) {
    for (let at = 0; at < total;) {
      const from = (position + at) % CHUNK;
      const length = Math.min(CHUNK - from, total - at);
      visit(this.chunks[Math.floor((position + at) / CHUNK)], from, at, length);
      at += length;
    }
  }
}

type Entry = Blob | RemoteFile | MemoryFile;
interface Handle { entry: Entry | null; path: string; position: number; append: boolean }

function failure(code: string, path = ''): Error {
  return Object.assign(new Error(`${code} ${path}`.trim()), { code });
}

export class WebFS {
  readonly constants = { O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 0o100, O_EXCL: 0o200, O_TRUNC: 0o1000, O_APPEND: 0o2000, O_DIRECTORY: 0o200000 };
  private files = new Map<string, Entry>();
  private directories = new Set(['/', '/tmp', '/files', '/download']);
  private handles = new Map<number, Handle>();
  private nextHandle = 3;
  private output = '';
  private decoder = new TextDecoder();

  constructor(private readBlob: ReadBlob = readInWorker) {}

  /** 登记一个用户选择的文件，之后 Go 可以按路径打开它。 */
  mount(path: string, file: Blob | RemoteFile) { this.files.set(path, file); }

  /** 取走 directory 下已经写完的文件，点开头的是尚未改名的临时文件。 */
  take(directory: string): { name: string; blob: Blob }[] {
    const done: { name: string; blob: Blob }[] = [];
    for (const [path, entry] of this.files) {
      if (!path.startsWith(`${directory}/`) || path.startsWith(`${directory}/.`) || !(entry instanceof MemoryFile)) continue;
      if ([...this.handles.values()].some((handle) => handle.entry === entry)) continue;
      this.files.delete(path);
      done.push({ name: path.slice(directory.length + 1), blob: entry.toBlob() });
    }
    return done;
  }

  writeSync = (_fd: number, data: Uint8Array): number => {
    this.output += this.decoder.decode(data, { stream: true });
    const end = this.output.lastIndexOf('\n');
    if (end >= 0) {
      console.log(this.output.slice(0, end));
      this.output = this.output.slice(end + 1);
    }
    return data.length;
  };

  open = (path: string, flags: number, _mode: number, done: Callback<number>) => this.answer(done, () => {
    path = clean(path);
    let entry: Entry | null = this.files.get(path) ?? null;
    if (this.directories.has(path)) {
      if (flags & 3) throw failure('EISDIR', path);
    } else if (flags & this.constants.O_DIRECTORY) {
      throw failure(entry ? 'ENOTDIR' : 'ENOENT', path);
    } else if (!entry) {
      if (!(flags & this.constants.O_CREAT) || !this.directories.has(parent(path))) throw failure('ENOENT', path);
      entry = new MemoryFile();
      this.files.set(path, entry);
    } else if (flags & this.constants.O_CREAT && flags & this.constants.O_EXCL) {
      throw failure('EEXIST', path);
    } else if (!(entry instanceof MemoryFile) && flags & 3) {
      throw failure('EACCES', path);
    } else if (flags & this.constants.O_TRUNC && entry instanceof MemoryFile) {
      entry.resize(0);
    }
    this.handles.set(this.nextHandle, { entry, path, position: 0, append: !!(flags & this.constants.O_APPEND) });
    return this.nextHandle++;
  });

  read = (fd: number, buffer: Uint8Array, offset: number, length: number, position: number | null, done: Callback<number>) => {
    const remote = this.handles.get(fd);
    if (remote?.entry instanceof RemoteFile) {
      remote.entry.read(buffer.subarray(offset, offset + length), position ?? remote.position).then((count) => {
        if (position === null) remote.position += count;
        done(null, count);
      }, () => done(failure('EIO', remote.path)));
      return;
    }
    this.answer(done, () => this.readLocal(this.handle(fd), buffer, offset, length, position));
  };

  private readLocal(handle: Handle, buffer: Uint8Array, offset: number, length: number, position: number | null): number {
    if (!handle.entry) throw failure('EISDIR', handle.path);
    const at = position ?? handle.position;
    const target = buffer.subarray(offset, offset + length);
    let count: number;
    if (handle.entry instanceof MemoryFile) {
      count = handle.entry.read(target, at);
    } else {
      const blob = handle.entry as Blob;
      const end = Math.min(blob.size, at + length);
      count = Math.max(0, end - at);
      if (count) {
        try { target.set(this.readBlob(blob, at, end)); }
        catch { throw failure('EIO', handle.path); } // 原文件被移动、修改或删除。
      }
    }
    if (position === null) handle.position += count;
    return count;
  }

  write = (fd: number, buffer: Uint8Array, offset: number, length: number, position: number | null, done: Callback<number>) => this.answer(done, () => {
    const source = buffer.subarray(offset, offset + length);
    if (fd === 1 || fd === 2) return this.writeSync(fd, source);
    const handle = this.handle(fd);
    if (!(handle.entry instanceof MemoryFile)) throw failure('EBADF', handle.path);
    const at = position ?? (handle.append ? handle.entry.size : handle.position);
    const count = handle.entry.write(source, at);
    if (position === null) handle.position = at + count;
    return count;
  });

  close = (fd: number, done: Callback) => this.answer(done, () => { this.handle(fd); this.handles.delete(fd); });
  fstat = (fd: number, done: Callback) => this.answer(done, () => describe(this.handle(fd).entry));
  stat = (path: string, done: Callback) => this.answer(done, () => {
    path = clean(path);
    const entry = this.files.get(path);
    if (!entry && !this.directories.has(path)) throw failure('ENOENT', path);
    return describe(entry ?? null);
  });
  lstat = this.stat;
  ftruncate = (fd: number, size: number, done: Callback) => this.answer(done, () => {
    const { entry, path } = this.handle(fd);
    if (!(entry instanceof MemoryFile)) throw failure('EBADF', path);
    entry.resize(size);
  });
  rename = (from: string, to: string, done: Callback) => this.answer(done, () => {
    const entry = this.files.get(clean(from));
    if (!entry || !this.directories.has(parent(clean(to)))) throw failure('ENOENT', from);
    this.files.delete(clean(from));
    this.files.set(clean(to), entry);
  });
  // 已打开的句柄仍持有内容，与 Unix 一致：创建后立即删除的临时文件照常可用。
  unlink = (path: string, done: Callback) => this.answer(done, () => {
    if (!this.files.delete(clean(path))) throw failure('ENOENT', path);
  });
  mkdir = (path: string, _mode: number, done: Callback) => this.answer(done, () => {
    path = clean(path);
    if (this.directories.has(path) || this.files.has(path)) throw failure('EEXIST', path);
    if (!this.directories.has(parent(path))) throw failure('ENOENT', path);
    this.directories.add(path);
  });
  rmdir = (path: string, done: Callback) => this.answer(done, () => {
    path = clean(path);
    if (!this.directories.has(path)) throw failure(this.files.has(path) ? 'ENOTDIR' : 'ENOENT', path);
    if (this.names(path).length) throw failure('ENOTEMPTY', path);
    this.directories.delete(path);
  });
  readdir = (path: string, done: Callback<string[]>) => this.answer(done, () => {
    path = clean(path);
    if (!this.directories.has(path)) throw failure('ENOENT', path);
    return this.names(path);
  });
  fsync = (_fd: number, done: Callback) => done(null);
  chmod = (_path: string, _mode: number, done: Callback) => done(null);
  fchmod = (_fd: number, _mode: number, done: Callback) => done(null);
  utimes = (_path: string, _atime: number, _mtime: number, done: Callback) => done(null);
  chown = (_path: string, _uid: number, _gid: number, done: Callback) => done(null);
  fchown = (_fd: number, _uid: number, _gid: number, done: Callback) => done(null);
  lchown = (_path: string, _uid: number, _gid: number, done: Callback) => done(null);
  link = (_from: string, _to: string, done: Callback) => done(failure('ENOSYS'));
  symlink = (_from: string, _to: string, done: Callback) => done(failure('ENOSYS'));
  readlink = (_path: string, done: Callback) => done(failure('EINVAL'));
  truncate = (_path: string, _size: number, done: Callback) => done(failure('ENOSYS'));

  private names(directory: string): string[] {
    return [...this.files.keys(), ...this.directories].filter((path) => path !== '/' && parent(path) === directory)
      .map((path) => path.slice(path.lastIndexOf('/') + 1));
  }
  private handle(fd: number): Handle {
    const handle = this.handles.get(fd);
    if (!handle) throw failure('EBADF');
    return handle;
  }
  private answer<T>(done: Callback<T>, action: () => T) {
    let value: T;
    try { value = action(); } catch (error) {
      done('code' in (error as object) ? error as Error : failure('EIO', String(error)));
      return;
    }
    done(null, value);
  }
}

function clean(path: string): string {
  const parts: string[] = [];
  for (const part of path.split('/')) {
    if (part === '..') parts.pop();
    else if (part && part !== '.') parts.push(part);
  }
  return `/${parts.join('/')}`;
}

function parent(path: string): string { return path.slice(0, path.lastIndexOf('/')) || '/'; }

function describe(entry: Entry | null) {
  const directory = entry === null;
  const size = entry?.size ?? 0;
  return {
    dev: 0, ino: 0, mode: directory ? S_IFDIR | 0o700 : S_IFREG | 0o600, nlink: 1, uid: 0, gid: 0, rdev: 0,
    size, blksize: 4096, blocks: Math.ceil(size / 512), atimeMs: 0, mtimeMs: 0, ctimeMs: 0,
    isDirectory: () => directory,
  };
}
