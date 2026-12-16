import { useCallback, useEffect, useRef, useState } from 'react';
import { Dialogs } from '@wailsio/runtime';
import { Box, Camera, ExternalLink, FolderOpen, Layers, Link2, RotateCw, Smartphone, Unplug, ClipboardCopy, CheckCircle2, RefreshCw } from 'lucide-react';
import {
  OpenRenderDoc, CopyRenderDocFiles, RenderDocHistory, RenderDocStatus, RenderDocTools, RevealExport,
  StartRenderDoc, StopRenderDoc, TriggerRenderDoc,
} from '../../bindings/unityperf/services/perfservice';
import { RenderDocViewer } from './RenderDocViewer';
import { RenderDocStudio } from './RenderDocStudio';
import type { GPUTarget, RenderDocCapture } from '../../bindings/unityperf/services/models';
import { formatErrorMessage, isUserCancelled } from '../lib/userCancel';
import { AppDialog } from './AppDialog';
import { GPUTargetPicker } from './GPUTargetPicker';
import './RenderDocPanel.css';

interface Props {
  phones: {serial: string; model: string; android: string}[];
  packageId: string;
  unityBusy: boolean;
  onDevices: () => void;
}

type Session = Awaited<ReturnType<typeof RenderDocStatus>>;
const pathKey = 'upa.renderdoc.executable';
const phases: Record<string, string> = {
  idle: '未连接', connecting: '正在连接', launching: '正在启动游戏', waiting: '等待游戏绘制',
  ready: '可抓帧', capturing: '正在抓帧', copying: '正在回传文件', stopping: '正在断开',
  stopped: '已断开', error: '连接异常',
};

function savedPath() {
  try { return localStorage.getItem(pathKey) || ''; } catch { return ''; }
}

async function pickFile(executable: boolean) {
  const file = await Dialogs.OpenFile({
    Title: executable ? '选择通用版 RenderDoc 的 qrenderdoc.exe' : '打开 RenderDoc 抓帧文件',
    Filters: [executable ? {DisplayName: 'qrenderdoc.exe', Pattern: '*.exe'}
      : {DisplayName: 'RenderDoc (*.rdc)', Pattern: '*.rdc'}],
    CanChooseFiles: true,
  });
  return Array.isArray(file) ? file[0] : file;
}

function fileSize(size: number) {
  if (size < 1024) return size + ' B';
  if (size < 1024 ** 2) return (size / 1024).toFixed(1) + ' KB';
  if (size < 1024 ** 3) return (size / 1024 ** 2).toFixed(1) + ' MB';
  return (size / 1024 ** 3).toFixed(2) + ' GB';
}

export function RenderDocPanel({phones, packageId, unityBusy, onDevices}: Props) {
  const [target, setTarget] = useState<GPUTarget>();
  const [confirm, setConfirm] = useState<GPUTarget>();
  const [tools, setTools] = useState<Awaited<ReturnType<typeof RenderDocTools>>>();
  const [override, setOverride] = useState(savedPath);
  const [viewer, setViewer] = useState('');
  const [studio, setStudio] = useState('');
  const [history, setHistory] = useState<RenderDocCapture[]>([]);
  const [historyRevision, setHistoryRevision] = useState(0);
  const [selected, setSelected] = useState<string[]>([]);
  const [copied, setCopied] = useState(0);
  const [session, setSession] = useState<Session>();
  const [pollError, setPollError] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const mounted = useRef(false);
  const request = useRef(0);
  const timer = useRef<number>();
  const locked = useRef(false);

  // Refresh after each action immediately. Discard older in-flight polls so
  // they cannot re-enable capture or show the wrong session after a restart.
  const refresh = useCallback(async function poll() {
    if (!mounted.current) return;
    window.clearTimeout(timer.current);
    const token = ++request.current;
    let again = true;
    try {
      const result = await RenderDocStatus();
      if (request.current !== token) return;
      setSession(result);
      setPollError('');
      again = result.active;
    } catch (reason) {
      if (request.current === token) setPollError(formatErrorMessage(reason));
    } finally {
      if (again && request.current === token) timer.current = window.setTimeout(poll, 600);
    }
  }, []);

  useEffect(() => {
    mounted.current = true;
    const update = () => { void refresh(); };
    window.addEventListener('unityperf-gpu-refresh',update);
    void refresh();
    RenderDocTools().then(setTools).catch(reason => setError(formatErrorMessage(reason)));
    return () => {
      window.removeEventListener('unityperf-gpu-refresh',update);
      mounted.current = false;
      request.current++;
      window.clearTimeout(timer.current);
    };
  }, [refresh]);

  async function run(action: () => Promise<void>, update = false) {
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError('');
    try { await action(); }
    catch (reason) { if (!isUserCancelled(reason)) setError(formatErrorMessage(reason)); }
    finally {
      if (update) await refresh();
      locked.current = false;
      setBusy(false);
    }
  }

  function saveTool(path: string) {
    setOverride(path);
    setError('');
    try {
      if (path) localStorage.setItem(pathKey, path);
      else localStorage.removeItem(pathKey);
    } catch { /* Keep the chosen tool for this panel if storage is disabled. */ }
  }

  // A path saved by an older build may refer to another machine or the Quest fork.
  const builtin = tools?.standard === 'builtin';
  const tool = builtin ? 'builtin' : tools ? override || tools.standard : '';
  const phase = session?.phase || 'idle';
  const active = !!session?.active;
  const liveFiles = session?.captures ?? [];
  const latestPath = liveFiles[liveFiles.length - 1]?.path;
  useEffect(() => {
    let current = true;
    if (viewer || studio) return;
    RenderDocHistory().then(files => {
      if (current) setHistory(files ?? []);
    }).catch(reason => {
      if (current) setError(formatErrorMessage(reason));
    });
    return () => { current = false; };
  }, [latestPath, historyRevision, viewer, studio]);
  useEffect(() => {
    if (!copied) return;
    const id = window.setTimeout(() => setCopied(0), 4500);
    return () => window.clearTimeout(id);
  }, [copied]);
  const byPath = new Map(history.map(file => [file.path, file]));
  const captures = [...liveFiles].reverse().map(file => {
    const metadata = byPath.get(file.path);
    byPath.delete(file.path);
    return {...metadata, ...file};
  }).concat([...byPath.values()]);
  const copy = (paths: string[]) => run(async () => {
    setCopied(0);
    await CopyRenderDocFiles(paths);
    setCopied(paths.length);
  });
  const message = error || pollError || session?.message;
  const model = (serial: string) => [phones.find(p => p.serial === serial)?.model, serial].filter(Boolean).join(' · ');
  const hasLauncher = !!target?.activity && !target.activity.includes('$');
  const canConnect = !!tool && !!target && target.apiLevel >= 23 && !busy && !active && !pollError && !!session;
  const canRestart = canConnect && !unityBusy && !!target?.debuggable && hasLauncher;
  const start = (attach: boolean) => {
    if (!target || (attach ? !canConnect || !target.running : !canRestart || target !== confirm)) return;
    setConfirm(undefined);
    void run(() => StartRenderDoc(tool, target.serial, target.packageId, attach), true);
  };

  if (studio && !builtin) return <RenderDocStudio tool={tool} path={studio} eventId={0} onBack={()=>setStudio('')}/>;
  if (studio) return <RenderDocViewer initialAdvanced tool={tool} path={studio} onBack={()=>setStudio('')}/>;
  if (viewer) return <RenderDocViewer tool={tool} path={viewer} onBack={()=>setViewer('')}/>;
  return <section className="rd-panel" data-builtin={builtin} aria-label="RenderDoc 抓帧">
    <div className="rd-session">
      <div className="rd-heading">
        <Smartphone size={17} aria-hidden/><h2>{active ? '已选应用' : '抓帧目标'}</h2>
        <span className="rd-phase" data-phase={phase} role="status">{session ? phases[phase] || phase : '正在读取状态'}</span>
      </div>
      {active && session ? <div className="rd-live">
        <div className="rd-identity">
          <strong>{session.packageId}</strong>
          <span>{model(session.serial)}</span>
          {session.api && <span>{session.api}</span>}
          {session.version && <span>RenderDoc {session.version}</span>}
        </div>
        <button className="btn" disabled={busy || phase === 'stopping'} onClick={() => run(StopRenderDoc, true)}>
          <Unplug size={15} aria-hidden/>断开
        </button>
        <button className="btn primary" disabled={busy || phase !== 'ready' || !!pollError} onClick={() => run(TriggerRenderDoc, true)}>
          <Camera size={16} aria-hidden/>抓取一帧
        </button>
      </div> : session && <>
        <GPUTargetPicker phones={phones} packageId={packageId} disabled={busy || !!confirm} onTarget={setTarget}/>
        <div className="rd-launch">
          <div className="rd-hint">
            {target && target.apiLevel < 23 ? 'RenderDoc 需要 Android 6.0 或更高版本。'
              : unityBusy ? <>重启前请先断开 Unity 连接。<button className="detail-link" onClick={onDevices}>前往设备页</button></>
              : !phones.length ? <button className="detail-link" onClick={onDevices}>查看设备连接</button>
              : target && !target.debuggable ? '重启抓帧需要可调试的 Android 开发包。'
              : target && !hasLauncher ? '未找到可用的启动入口，只能连接已启用 RenderDoc 的进程。'
              : '已有进程需提前启用 RenderDoc，连接时不会重启游戏。'}
          </div>
          <button className="btn" disabled={!canConnect || !target?.running || !!confirm} onClick={() => start(true)}
            title="仅连接已经启用 RenderDoc 的进程，不会重启游戏"><Link2 size={15} aria-hidden/>连接已有进程</button>
          <button className="btn primary" disabled={!canRestart || !!confirm} onClick={() => setConfirm(target)}>
            <RotateCw size={14} aria-hidden/>重启游戏并连接
          </button>
        </div>
      </>}
      {message && <p className="rd-message" role={error || pollError || phase === 'error' ? 'alert' : 'status'}>{message}</p>}
    </div>
    <div className="rd-heading rd-library">
      <h2>抓帧记录</h2>{!!captures.length && <span>{captures.length}</span>}
      <button className="tool-icon" disabled={busy || !!confirm} title="刷新抓帧记录" aria-label="刷新抓帧记录"
        onClick={()=>{setHistoryRevision(value=>value+1);setSelected([]);setError('');}}><RefreshCw size={15}/></button>
      {copied > 0 && <span className="rd-copied" role="status"><CheckCircle2 size={14}/>已复制 {copied} 个文件，在聊天窗口按 Ctrl+V 粘贴。</span>}
      <div className="rd-space"/>
      {selected.length>0 && <button className="btn" disabled={busy || !!confirm} onClick={()=>copy(selected)}>
        <ClipboardCopy size={14}/>复制选中（{selected.length}）</button>}
      <button className="btn" disabled={!tool || busy || !!confirm} onClick={() => run(async () => {
        const file = await pickFile(false);
        if (file) setViewer(file);
      })}><FolderOpen size={15} aria-hidden/>打开本地 .rdc</button>
    </div>
    {captures.length > 0 ? <div className="rd-list">
      {captures.map(file => <div key={file.path} className="rd-file">
        <input type="checkbox" aria-label={'选择 '+file.name} checked={selected.includes(file.path)} disabled={busy || !!confirm}
          onChange={e=>setSelected(e.target.checked ? [...selected,file.path] : selected.filter(path=>path!==file.path))}/>
        <Box size={18} aria-hidden/>
        <div className="rd-file-name" title={file.path}><strong>{file.name}</strong>
          {file.packageId && <small>{file.packageId}</small>}</div>
        <span>帧 #{file.frame}{file.api && <small>{file.api}</small>}</span>
        <span>{fileSize(file.size)}{file.savedAt && <small>{new Date(file.savedAt).toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})}</small>}</span>
        <button className="btn" disabled={!tool || busy || !!confirm} title={file.path} onClick={()=>setViewer(file.path)}>查看</button>
        <button className="btn" disabled={!tool || busy || !!confirm} onClick={()=>setStudio(file.path)}>高级分析</button>
        <button className="btn" disabled={busy || !!confirm} onClick={()=>copy([file.path])}><ClipboardCopy size={14}/>复制文件</button>
        {tools && !builtin && <button className="tool-icon" disabled={!tool || busy || !!confirm} title="在 RenderDoc 中打开" aria-label={'外部打开 '+file.name}
          onClick={() => run(() => OpenRenderDoc(tool, file.path))}><ExternalLink size={15} aria-hidden/></button>}
        <button className="tool-icon" disabled={busy || !!confirm} title="在资源管理器中定位" aria-label={'定位 ' + file.name}
          onClick={() => run(() => RevealExport(file.path))}><FolderOpen size={16} aria-hidden/></button>
      </div>)}
    </div> : <div className="rd-empty">
      <Layers size={33} strokeWidth={1.5} aria-hidden/>
      <strong>{active ? '等待第一帧' : '暂无抓帧记录'}</strong>
      <p>{active ? '让游戏保持在前台，准备好后点击「抓取一帧」。' : '文件自动保存到「文档」中的 UnityPerf / RenderDoc 文件夹。'}</p>
    </div>}
    <div className="rd-tool">
      {!tools ? <span>正在检查回放组件…</span> : builtin ? <>
        <strong>内置 RenderDoc {tools.bundled}</strong>
        <span>可在 UnityPerf 中直接回放本地 .rdc 文件</span>
      </> : <>
      <strong>{override ? '指定程序' : '自动检测'}</strong>
      <span title={tool || tools.meta}>{tool || (tools.meta
        ? '仅检测到 Meta Quest 版，请选择通用版 qrenderdoc.exe。' : '未找到 RenderDoc，请选择通用版 qrenderdoc.exe。')}</span>
      {override && <button className="detail-link" disabled={busy || active || !!confirm} onClick={() => saveTool('')}>恢复自动检测</button>}
      <button className="btn" disabled={busy || active || !!confirm} onClick={() => run(async () => {
        const path = await pickFile(true);
        if (!path) return;
        if (!/[\\/]qrenderdoc\.exe$/i.test(path)) throw new Error('请选择 qrenderdoc.exe。');
        if (path.toLowerCase() === tools?.meta.toLowerCase()) throw new Error('请选择通用版 RenderDoc。');
        saveTool(path);
      })}>选择程序…</button>
      <button className="btn" disabled={!tool || busy || !!confirm} onClick={() => run(() => OpenRenderDoc(tool, ''))}>
        <ExternalLink size={14} aria-hidden/>打开工具</button>
      </>}
    </div>
    <AppDialog open={!!confirm} onClose={() => setConfirm(undefined)} title="重启游戏并连接 RenderDoc？">
      {confirm && <div className="rd-confirm">
        <strong>{confirm.packageId}</strong><span>{model(confirm.serial)}</span>
        <p>游戏将重新启动，未保存的进度可能丢失。RenderDoc 可能在手机上安装或更新组件，并调整 GPU 调试设置。</p>
        {(!canRestart || target !== confirm) && <p role="alert">连接状态已变化，请取消后重新检测。</p>}
        <div>
          <button className="btn" autoFocus onClick={() => setConfirm(undefined)}>取消</button>
          <button className="btn primary" disabled={!canRestart || target !== confirm} onClick={() => start(false)}>确认重启</button>
        </div>
      </div>}
    </AppDialog>
  </section>;
}
