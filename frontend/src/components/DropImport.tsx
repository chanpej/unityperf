import { FileDown } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { pickDroppedCapture } from '../lib/dropImport';
import { fileBaseName } from '../lib/importProgress';
import { isWeb } from '../lib/platform';
import { AppDialog } from './AppDialog';

interface Props {
  busy: boolean;
  /** 订阅后端解析出的真实文件路径，返回取消订阅函数。 */
  subscribe: (handler: (paths: string[]) => void) => () => void;
  /** 当前录制是否还没保存。 */
  checkUnsaved: () => Promise<boolean>;
  onLoad: (path: string) => void;
  onSave: () => void;
  onError: (message: string) => void;
}

/** 拖动期间 dragover 会持续触发，超过这个时间没有就认为拖动已经结束。 */
const DRAG_IDLE_MS = 1000;
const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files') ?? false;

/** 把录制文件拖进窗口：显示放置提示，确认后再加载。 */
export function DropImport(props: Props) {
  const { busy, subscribe, onLoad, onSave } = props;
  const [dragging, setDragging] = useState(false);
  const [pending, setPending] = useState<{ path: string; unsaved: boolean } | null>(null);
  const latest = useRef(props);
  latest.current = props;

  useEffect(() => {
    let idle = 0;
    const hide = () => { window.clearTimeout(idle); setDragging(false); };
    const show = (event: DragEvent) => {
      if (!hasFiles(event)) return;
      setDragging(true);
      window.clearTimeout(idle);
      idle = window.setTimeout(hide, DRAG_IDLE_MS);
    };
    // relatedTarget 为空表示拖出了窗口，在窗口内的元素之间移动时不为空。
    const leave = (event: DragEvent) => { if (event.relatedTarget === null) hide(); };
    window.addEventListener('dragenter', show);
    window.addEventListener('dragover', show);
    window.addEventListener('dragleave', leave);
    window.addEventListener('drop', hide);
    return () => {
      window.clearTimeout(idle);
      window.removeEventListener('dragenter', show);
      window.removeEventListener('dragover', show);
      window.removeEventListener('dragleave', leave);
      window.removeEventListener('drop', hide);
    };
  }, []);

  useEffect(() => {
    let request = 0;
    const off = subscribe((paths) => {
      const current = ++request;
      setDragging(false);
      const picked = pickDroppedCapture(paths);
      if ('error' in picked) { latest.current.onError(picked.error); return; }
      if (latest.current.busy) { latest.current.onError('正在处理其他操作，请完成后再拖入文件。'); return; }
      void latest.current.checkUnsaved().then((unsaved) => {
        if (current === request) setPending({ path: picked.path, unsaved });
      });
    });
    return () => { request++; off(); };
  }, [subscribe]);

  const close = () => setPending(null);
  return (
    <>
      {dragging && <div className="drop-overlay" data-testid="drop-overlay" aria-hidden>
        <div><FileDown size={34} /><strong>松开以加载录制文件</strong><span>支持 .upac、.uppc 和 .data</span></div>
      </div>}
      <AppDialog title="加载这个录制文件？" open={pending !== null} onClose={close}>
        {pending && <>
          <p className="drop-file"><strong>{fileBaseName(pending.path)}</strong>{!isWeb && <small>{pending.path}</small>}</p>
          <p>{pending.unsaved ? '当前录制还没保存，加载后会被清空。建议先保存，再重新拖入。'
            : '加载后会替换窗口中的当前数据，磁盘上的文件不受影响。'}</p>
          <div className="upac-export-actions" style={{ marginTop: 18 }}>
            <button type="button" className="btn" onClick={close}>取消</button>
            {pending.unsaved && <button type="button" className="btn" disabled={busy}
              onClick={() => { close(); onLoad(pending.path); }}>不保存，直接加载</button>}
            {pending.unsaved
              ? <button type="button" className="btn primary" autoFocus disabled={busy} onClick={() => { close(); onSave(); }}>先保存</button>
              : <button type="button" className="btn primary" autoFocus disabled={busy} onClick={() => { close(); onLoad(pending.path); }}>加载</button>}
          </div>
        </>}
      </AppDialog>
    </>
  );
}
