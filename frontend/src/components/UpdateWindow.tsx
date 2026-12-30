import { CheckCircle2, CircleAlert, Loader2 } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { UpdateInfo, UpdateProgressEvent } from '../../bindings/unityperf/services/models';
import { formatErrorMessage } from '../lib/userCancel';
import { AppDialog } from './AppDialog';
import './UpdateWindow.css';

export interface UpdateAPI {
  check: () => Promise<UpdateInfo>;
  install: () => Promise<UpdateInfo>;
  cancel: () => Promise<void>;
  /** 退出并重新打开软件。discardUnsaved 为 false 时，有未保存的录制会拒绝。 */
  restart: (discardUnsaved: boolean) => Promise<void>;
  onProgress: (handler: (progress: UpdateProgressEvent) => void) => () => void;
}

interface Props {
  api: UpdateAPI;
  /** 每次点「检查更新」加一。0 表示还没有手动检查过。 */
  request: number;
  /** 有录制没保存，重启前要提醒。 */
  unsaved: boolean;
}

type Phase = 'idle' | 'checking' | 'ready' | 'downloading' | 'installed' | 'restarting' | 'error';

const STARTUP_DELAY_MS = 2500;
const megabytes = (bytes: number) => `${(bytes / 1048576).toFixed(1)} MB`;

/** 更新窗口。启动后静默检查一次，有新版才弹出；手动检查时始终显示结果。 */
export function UpdateWindow({ api, request, unsaved }: Props) {
  const [phase, setPhase] = useState<Phase>('idle');
  const [open, setOpen] = useState(false);
  const [info, setInfo] = useState<UpdateInfo>();
  const [error, setError] = useState('');
  const [progress, setProgress] = useState<UpdateProgressEvent>({ received: 0, total: 0 });
  const [speed, setSpeed] = useState(0);
  const phaseRef = useRef(phase);
  phaseRef.current = phase;
  const apiRef = useRef(api);
  apiRef.current = api;
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  const check = useCallback(async (manual: boolean) => {
    // 下载中再点「检查更新」只是重新显示窗口。
    if (phaseRef.current === 'downloading' || phaseRef.current === 'checking' || phaseRef.current === 'restarting') {
      if (manual) setOpen(true);
      return;
    }
    if (manual) setOpen(true);
    phaseRef.current = 'checking';
    setPhase('checking');
    setError('');
    try {
      const result = await apiRef.current.check();
      if (!mounted.current) return;
      setInfo(result);
      setPhase(result.state === 'installed' ? 'installed' : 'ready');
      if (result.state === 'available') setOpen(true);
    } catch (reason) {
      if (!mounted.current) return;
      setError(formatErrorMessage(reason));
      setPhase('error');
    }
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => void check(false), STARTUP_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [check]);
  useEffect(() => { if (request > 0) void check(true); }, [request, check]);

  const install = async () => {
    setPhase('downloading');
    setError('');
    setProgress({ received: 0, total: info?.size ?? 0 });
    setSpeed(0);
    const started = Date.now();
    const off = api.onProgress((next) => {
      setProgress({ received: next.received, total: next.total || info?.size || 0 });
      const seconds = (Date.now() - started) / 1000;
      if (seconds > 0.5) setSpeed(next.received / seconds);
    });
    try {
      const result = await api.install();
      if (!mounted.current) return;
      setInfo((current) => ({ ...result, notes: result.notes?.length ? result.notes : current?.notes ?? [] }));
      setPhase(result.state === 'installed' ? 'installed' : 'ready');
      setOpen(true);
    } catch (reason) {
      if (!mounted.current) return;
      const message = formatErrorMessage(reason);
      if (message.includes('已取消更新')) { setPhase('ready'); return; }
      setError(message);
      setPhase('error');
      setOpen(true);
    } finally {
      off();
    }
  };

  const restart = async () => {
    setPhase('restarting');
    setError('');
    try {
      await api.restart(unsaved);
    } catch (reason) {
      if (!mounted.current) return;
      setError(formatErrorMessage(reason));
      setPhase('installed');
    }
  };

  const downloading = phase === 'downloading';
  const percent = progress.total > 0 ? Math.min(100, Math.floor(progress.received / progress.total * 100)) : null;
  const available = phase === 'ready' && info?.state === 'available';
  const showNotes = info && info.state !== 'latest' && !!info.notes?.length;

  return (
    <AppDialog title="软件更新" open={open} onClose={() => setOpen(false)}>
      <div className="update-window">
        {info && <dl className="update-versions">
          <div><dt>当前版本</dt><dd>v{info.current}</dd></div>
          <div><dt>最新版本</dt><dd className={info.state === 'latest' ? undefined : 'is-new'}>v{info.latest}</dd></div>
          {info.state === 'available' && info.size > 0 && <div><dt>下载大小</dt><dd>{megabytes(info.size)}</dd></div>}
        </dl>}

        {phase === 'checking' && <p className="update-state" role="status"><Loader2 size={16} className="progress-popup-spin" aria-hidden />正在检查更新…</p>}
        {phase === 'ready' && info?.state === 'latest' && <p className="update-state is-good" role="status"><CheckCircle2 size={16} aria-hidden />已经是最新版本</p>}
        {phase === 'installed' && <p className="update-state is-good" role="status"><CheckCircle2 size={16} aria-hidden />v{info?.latest} 已安装，重启软件后生效</p>}
        {phase === 'restarting' && <p className="update-state" role="status"><Loader2 size={16} className="progress-popup-spin" aria-hidden />正在重启…</p>}
        {phase === 'installed' && unsaved && <p className="update-state is-warn" role="alert"><CircleAlert size={16} aria-hidden />当前录制还没保存，重启会丢失，请先保存</p>}
        {(phase === 'error' || (phase === 'installed' && error && !unsaved)) && <p className="update-state is-bad" role="alert"><CircleAlert size={16} aria-hidden />{error}</p>}

        {downloading && <div className="update-download">
          <div className="progress-bar" role="progressbar" aria-label="下载进度" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent ?? undefined}>
            <div className={`progress-bar-fill${percent === null ? ' is-indeterminate' : ''}`} style={percent === null ? undefined : { width: `${percent}%` }} />
          </div>
          <p><span>{percent === 100 ? '正在校验和安装…' : percent === null ? '正在下载' : `正在下载 ${percent}%`}</span>
            <span className="mono">{megabytes(progress.received)}{progress.total > 0 && ` / ${megabytes(progress.total)}`}{speed > 0 && ` · ${megabytes(speed)}/s`}</span></p>
        </div>}

        {showNotes && <section className="update-notes" aria-label="更新内容">
          {info.notes!.map((version) => <div key={version.version}>
            <h3>v{version.version}</h3>
            <ul>{version.items?.map((item) => <li key={item}>{item}</li>)}</ul>
          </div>)}
        </section>}

        <div className="update-actions">
          {downloading ? <>
            <button type="button" className="btn" onClick={() => void api.cancel()}>取消下载</button>
            <button type="button" className="btn primary" onClick={() => setOpen(false)}>后台下载</button>
          </> : available ? <>
            <button type="button" className="btn" onClick={() => setOpen(false)}>以后再说</button>
            <button type="button" className="btn primary" autoFocus onClick={() => void install()}>立即更新</button>
          </> : phase === 'installed' ? <>
            <button type="button" className="btn" autoFocus={unsaved} onClick={() => setOpen(false)}>稍后重启</button>
            {/* 有未保存的录制时，默认焦点和主按钮样式都不放在会丢数据的操作上。 */}
            <button type="button" className={unsaved ? 'btn update-discard' : 'btn primary'} autoFocus={!unsaved} onClick={() => void restart()}>{unsaved ? '不保存，立即重启' : '立即重启'}</button>
          </> : phase === 'error' ? <>
            <button type="button" className="btn" onClick={() => setOpen(false)}>关闭</button>
            <button type="button" className="btn primary" autoFocus onClick={() => void (info?.state === 'available' ? install() : check(true))}>重试</button>
          </> : phase !== 'checking' && phase !== 'restarting' && <button type="button" className="btn primary" autoFocus onClick={() => setOpen(false)}>确定</button>}
        </div>
      </div>
    </AppDialog>
  );
}
