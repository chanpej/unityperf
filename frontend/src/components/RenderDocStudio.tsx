import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ArrowLeft, ClipboardCopy, ExternalLink, Loader2, PanelsTopLeft } from 'lucide-react';
import { CloseRenderDocStudio, CopyRenderDocFiles, OpenRenderDoc, OpenRenderDocStudio, RenderDocStudioUpdate } from '../../bindings/unityperf/services/perfservice';
import type { RenderDocStudioStatus } from '../../bindings/unityperf/services/models';
import { fileBaseName } from '../lib/importProgress';
import { formatErrorMessage } from '../lib/userCancel';
import './RenderDocStudio.css';

const panels = [
  ['texture','纹理'], ['mesh','网格'], ['pipeline','管线'], ['resources','资源'], ['api','API 调用'],
  ['events','事件浏览器'], ['timeline','时间线'], ['stats','帧统计'], ['counters','性能计数器'],
  ['messages','调试消息'], ['comments','注释'], ['diagnostics','诊断日志'], ['python','Python 控制台'],
] as const;

interface Props {
  tool: string;
  path: string;
  eventId: number;
  onBack: (eventId: number) => void;
}

export function RenderDocStudio({tool, path, eventId, onBack}: Props) {
  const bar = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<RenderDocStudioStatus>();
  const [error, setError] = useState('');
  const [note, setNote] = useState('');
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);

  const session = useRef('');
  const active = state?.phase === 'ready';
  const file = active ? state.path : path;
  const back = () => onBack(active && state.path === path ? state.eventId : eventId);

  useEffect(() => {
    let disposed = false;
    let id = '';
    let pollTimer = 0;
    let resize = true;
    const ratio = () => ((bar.current?.getBoundingClientRect().bottom || 85) / window.innerHeight);
    function resized() {resize = true;}
    window.addEventListener('resize', resized);
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(resized) : null;
    if (bar.current) observer?.observe(bar.current);
    setState(undefined);
    setError('');
    async function poll() {
      if (disposed) return;
      try {
        const top = resize ? ratio() : 0;
        resize = false;
        const current = await RenderDocStudioUpdate(id, top, '');
        if (disposed) return;
        setState(current);
        if (current.phase === 'error') setError(current.message);
        if (current.phase === 'ready' || current.phase === 'loading') {
          pollTimer = window.setTimeout(poll, current.phase === 'loading' ? 180 : 400);
        }
      } catch (e) { if (!disposed) setError(formatErrorMessage(e)); }
    }
    queueMicrotask(async () => {
      if (disposed) return;
      try {
        const start = await OpenRenderDocStudio(tool, path, eventId, ratio());
        id = start.session;
        if (disposed) { await CloseRenderDocStudio(id); return; }
        session.current = id;
        setState(start);
        void poll();
      } catch (e) { if (!disposed) setError(formatErrorMessage(e)); }
    });
    return () => {
      disposed = true;
      window.clearTimeout(pollTimer);
      window.removeEventListener('resize', resized);
      observer?.disconnect();
      session.current = '';
      if (id) void CloseRenderDocStudio(id).catch(()=>{});
    };
  }, [tool, path, eventId, revision]);

  useEffect(() => {
    if (!note) return;
    const timer = window.setTimeout(()=>setNote(''), 4000);
    return () => window.clearTimeout(timer);
  }, [note]);

  async function run(action:()=>Promise<unknown>) {
    setBusy(true);
    try { await action(); } catch (e) {setNote(formatErrorMessage(e));}
    finally {setBusy(false);}
  }
  function show(panel: string) {
    if (!active || !session.current || !panel) return;
    void run(async()=>{
      await RenderDocStudioUpdate(session.current, 0, panel);
    });
  }
  const ended = state?.phase === 'detached' || state?.phase === 'closed';
  return createPortal(<section className="rd-studio" aria-label="RenderDoc 高级分析">
    <div className="rds-bar" ref={bar}>
      <button className="btn" onClick={back} title={state?.modified ? '未保存的修改将保留在独立窗口' : '返回 UnityPerf'}>
        <ArrowLeft size={15}/>返回</button>
      <strong title={file}>{file ? fileBaseName(file) : 'RenderDoc'}</strong>
      {active && !!state.eventId && <span className="rds-eid">事件 #{state.eventId}</span>}
      <div className="switcher">
        {panels.slice(0,5).map(([key,title])=><button key={key} disabled={!active || busy}
          aria-pressed={state?.panel===key} onClick={()=>show(key)}>{title}</button>)}
      </div>
      <select aria-label="更多分析工具" value="" disabled={!active || busy} onChange={e=>show(e.target.value)}>
        <option value="" disabled>更多工具</option>
        {panels.slice(5).map(([key,title])=><option value={key} key={key}>{title}</option>)}
      </select>
      <button className="btn" disabled={!file || busy} onClick={()=>run(async()=>{
        await CopyRenderDocFiles([file]); setNote('已复制原文件，按 Ctrl+V 粘贴');
      })}><ClipboardCopy size={14}/>复制文件</button>
      <button className="btn" disabled={!active || busy} onClick={()=>show('detach')}
        title="将当前工作区移到独立窗口，保留选择与修改"><ExternalLink size={14}/>独立窗口</button>
      {(note || (active && state.message)) && <div role="status" className="rds-notice">{note || state?.message}</div>}
    </div>
    {!active && <div className="rds-load">
      {error ? <><strong>高级分析加载失败</strong><p role="alert">{error}</p>
        <div><button className="btn" onClick={()=>setRevision(r=>r+1)}>重试</button>
        <button className="btn" onClick={()=>run(()=>OpenRenderDoc(tool,path))}>外部打开</button></div></>
        : ended ? <><PanelsTopLeft size={28}/><strong>{state.phase==='detached' ? '已在独立窗口继续分析' : '工作区已关闭'}</strong>
          <button className="btn" onClick={back}>返回 UnityPerf</button></>
        : <><Loader2 className="progress-popup-spin" size={24}/><p role="status">正在加载 RenderDoc 高级分析…</p></>}
    </div>}
  </section>,document.body);
}
