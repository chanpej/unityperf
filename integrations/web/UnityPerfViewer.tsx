import { useEffect, useRef, type CSSProperties } from 'react';

interface Props {
  /** 要打开的录制：录制文件的网址，或 <input type="file"> 等得到的文件。省略时显示欢迎页。 */
  file?: string | Blob;
  /** 显示的文件名，必须带 .upac 后缀。省略时取自网址或文件本身。 */
  name?: string;
  /** 解析文件的网址，由 unityperf-cli web-view 生成。省略时为录制网址加 .view，没有时下载整个录制。 */
  view?: string;
  /** 网页版所在目录，对应网站的 public/unityperf。 */
  base?: string;
  className?: string;
  style?: CSSProperties;
}

/** 嵌入 UnityPerf 网页版。服务器上有解析文件时直接读取，否则在用户的浏览器里解析。 */
export function UnityPerfViewer({ file, name, view, base = '/unityperf/', className, style }: Props) {
  const frame = useRef<HTMLIFrameElement>(null);

  useEffect(() => {
    if (!file) return;
    const target = new URL(base, document.baseURI).origin;
    const message = typeof file === 'string'
      ? { type: 'unityperf:open', url: new URL(file, document.baseURI).href, name, view: view && new URL(view, document.baseURI).href }
      : { type: 'unityperf:open', file, name };
    const send = () => frame.current?.contentWindow?.postMessage(message, target);
    // 首次加载时等 iframe 就绪；之后更换 file 时 iframe 已就绪，直接发送即可。
    if (frame.current?.dataset.ready) send();
    const onMessage = (event: MessageEvent) => {
      if (event.source === frame.current?.contentWindow && event.data?.type === 'unityperf:ready') send();
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [file, name, view, base]);

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (frame.current && event.source === frame.current.contentWindow && event.data?.type === 'unityperf:ready') frame.current.dataset.ready = '1';
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, []);

  return (
    <iframe ref={frame} src={`${base}index.html`} title="UnityPerf" allow="clipboard-write" className={className}
      style={{ width: '100%', height: '100%', border: 0, display: 'block', ...style }} />
  );
}
