import { useEffect, useState } from 'react';
import type { MemorySample } from '../../bindings/unityperf/services/models';
import { isUserCancelled } from '../lib/userCancel';
import { MemoryStick } from 'lucide-react';

export const snapshotCaptured = 'unityperf-memory-captured';

/** compact 用于多轨模块行：按钮上显示进度，完整状态放在悬停提示里。 */
export function MemoryCaptureButton({ miniGame, connected, compact }: { miniGame?: boolean; connected?: boolean; compact?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [progress, setProgress] = useState({ phase: 'preparing', receivedBytes: 0 });
  const [elapsed, setElapsed] = useState(0);
  useEffect(() => {
    if (!busy) return;
    let active = true;
    const started = Date.now();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const service = await import('../../bindings/unityperf/services/perfservice');
        const next = await service.GetMemoryCaptureProgress();
        if (active && next.phase) setProgress(next);
      } catch { /* The capture request reports operation errors. */ }
      if (active) {
        setElapsed(Math.floor((Date.now() - started) / 1000));
        timer = setTimeout(poll, 500);
      }
    }
    void poll();
    return () => { active = false; clearTimeout(timer); };
  }, [busy]);
  const phases: Record<string, string> = {
    preparing: '准备采集', waiting: '等待手机生成并发送快照',
    generating: '手机正在生成快照', receiving: '正在接收快照',
    downloading: '正在下载快照', converting: '正在转换快照',
    analyzing: '正在解析内存信息', saving: '正在加入当前会话',
  };
  async function capture() {
    setProgress({ phase: 'preparing', receivedBytes: 0 }); setElapsed(0);
    setBusy(true); setMessage('');
    try {
      const service = await import('../../bindings/unityperf/services/perfservice');
      const sample = await (miniGame ? service.CaptureMiniGameMemory() : service.CaptureUnityMemory());
      window.dispatchEvent(new CustomEvent<MemorySample>(snapshotCaptured, { detail: sample }));
      setMessage('已加入当前会话，保存 UPAC 时一并写入');
    } catch (reason) { if (!isUserCancelled(reason)) setMessage(String(reason)); }
    finally { setBusy(false); }
  }
  const detail = busy ? `${phases[progress.phase] || '正在采集内存快照'} · 已用 ${elapsed} 秒${progress.receivedBytes > 0 ? ` · 已接收 ${(progress.receivedBytes / 1048576).toFixed(1)} MiB` : ''}` : message;
  if (compact) return <>
    <button type="button" className="btn ghost mem-capture" aria-busy={busy} disabled={busy || (miniGame && !connected)} onClick={capture}
      title={detail || (miniGame && !connected ? '连接小游戏后可采集内存快照' : 'Memory Profiler Capture：采集 Unity 内存快照并加入当前会话')}>
      <MemoryStick size={14} aria-hidden />{busy ? `内存快照 · ${elapsed}s` : '内存快照'}
    </button>
    {detail && <small role="status" className={busy ? 'mem-capture-status' : 'mem-capture-status is-done'} title={detail}>{detail}</small>}
  </>;
  return <><button type="button" className="btn ghost" disabled={busy || (miniGame && !connected)} onClick={capture}>Memory Profiler Capture</button>
    {busy && <progress aria-label="内存快照采集进度" style={{ width: 96 }} />}
    {(busy || message) && <small role="status">{busy ? `${phases[progress.phase] || '正在采集内存快照'} · 已用 ${elapsed} 秒${progress.receivedBytes > 0 ? ` · 已接收 ${(progress.receivedBytes / 1048576).toFixed(1)} MiB` : ''}` : message}</small>}</>;
}
