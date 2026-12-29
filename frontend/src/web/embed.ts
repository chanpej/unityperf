import { findView, type RemoteSource } from './remote';
import { emit, mount } from './runtime';

const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files') ?? false;

function open(file: Blob | RemoteSource, name: string) { emit('perf:open-capture', { path: mount(file, name) }); }

let opening = 0;

/** 优先使用服务器上已经解析好的文件，view 省略时为录制地址加 .view。 */
async function openURL(address: string, name: string, view: string) {
  const current = ++opening; // 下载期间又打开了另一份时，放弃较早的一份。
  try {
    const url = new URL(address, document.baseURI);
    name ||= decodeURIComponent(url.pathname.split('/').pop() ?? '') || 'capture.upac';
    const parsed = new URL(view || url, document.baseURI);
    if (!view) parsed.pathname += '.view';
    const remote = await findView(url.href, parsed.href);
    if (current !== opening) return;
    if (remote) { open(remote, name); return; }
    const response = await fetch(url);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const blob = await response.blob();
    if (current === opening) open(blob, name);
  } catch (error) {
    if (current !== opening) return;
    emit('perf:open-capture', { error: `无法下载录制文件：${error instanceof Error ? error.message : String(error)}` });
  }
}

/** 接收拖入的文件、?file= 参数和宿主页面发来的录制。 */
export function startEmbedding() {
  window.addEventListener('dragover', (event) => {
    if (!hasFiles(event)) return;
    event.preventDefault();
    event.dataTransfer!.dropEffect = 'copy';
  });
  window.addEventListener('drop', (event) => {
    if (!hasFiles(event)) return;
    event.preventDefault();
    emit('perf:files-dropped', { paths: [...event.dataTransfer!.files].map((file) => mount(file, file.name)) });
  });

  const parameters = new URLSearchParams(location.search);
  const address = parameters.get('file');
  if (address) void openURL(address, parameters.get('name') ?? '', parameters.get('view') ?? '');

  if (window.parent === window) return;
  window.addEventListener('message', ({ source, data }) => {
    if (source !== window.parent || data?.type !== 'unityperf:open') return;
    if (data.file instanceof Blob) { opening++; open(data.file, String(data.name ?? (data.file as File).name ?? 'capture.upac')); }
    else if (typeof data.url === 'string') void openURL(data.url, String(data.name ?? ''), String(data.view ?? ''));
  });
  window.parent.postMessage({ type: 'unityperf:ready' }, '*');
}
