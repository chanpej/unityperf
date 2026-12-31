import { useEffect, useRef, useState } from 'react';
import { Camera, Images, Square } from 'lucide-react';
import { createPortal } from 'react-dom';
import { isWeb } from '../lib/platform';
import { TrackMenu, type TrackTone } from './TrackMenu';

import { readSetting, writeSetting } from '../lib/connectionPreferences';

import { MemoryCaptureButton } from './MemoryCaptureButton';

interface Thumbnail {
  id: string;
  frame: number;
  image: string;
  deltaMs: number;
  captureMs: number;
  streamed?: boolean;
}

export interface ScreenFilmstripData {
  standaloneCount?: number;
  enabled: boolean;
  available: boolean;
  error: string;
  /** 实际采集方式：h264、rgb 或 single。 */
  mode?: string;
  thumbnails: Thumbnail[] | null;
  selected: Thumbnail | null;
}

interface Props {
  miniGame?: boolean;
  fetchStrip: (offset: number, count: number, selected: number) => Promise<ScreenFilmstripData>;
  wirelessAddress?: string;
  startWireless?: (address: string) => Promise<void>;
  enableWireless?: () => Promise<string>;
  setCapture: (enabled: boolean) => Promise<void>;
  connected?: boolean;
  start: number;
  count: number;
  selected: number;
  onSelect: (selected: number) => void;
  /** 跟随最新帧（实时录制）：选中帧每次刷新都会变化，新截图取回前继续显示最近一次的选中帧截图。 */
  follow?: boolean;
  /** 传入时把截图设置收进模块行的“画面”按钮；为 null 表示按钮位置尚未挂载。 */
  controlHost?: HTMLElement | null;
  /** 正在查看存档。存档带截图时总是默认显示，不受实时录制时的开关影响。 */
  replay?: boolean;
  view?: ScreenView;
  onViewChange?: (view: ScreenView) => void;
}

/** 模块行“画面”按钮上的状态。 */
export function screenTrackState(strip: ScreenFilmstripData, error: string): { tone: TrackTone; state?: string } {
  if (error || strip.error) return { tone: 'error', state: '异常' };
  if (strip.enabled) return { tone: 'live', state: '采集中' };
  if (strip.available) return { tone: 'data', state: '已采集' };
  return { tone: 'off' };
}

const modeNames: Record<string, string> = {
  h264: '硬件编码', rgb: '兼容模式，对手机性能影响较大', single: '逐张截图，稍后重试连续采集', ios: '约每秒 2 张，对手机性能有影响',
};
/** 画面轨道的显示状态。由上层保存，切换页面后不丢失，载入新录制时重置。 */
export interface ScreenView {
  /** 用户在这次录制里的选择。没有选择过时按默认规则显示。 */
  open?: boolean;
  /** 是否显示选中帧大图，点缩略图切换。 */
  preview: boolean;
}

const openKey = 'upa.screens.open';
function readOpen(): boolean | undefined {
  try {
    const value = localStorage.getItem(openKey);
    return value === null ? undefined : value === '1';
  } catch { return undefined; }
}

const empty: ScreenFilmstripData = { enabled: false, available: false, error: '', thumbnails: [], selected: null };
const imageSource = (shot: Thumbnail) => `data:image/jpeg;base64,${shot.image}`;
const timing = (shot: Thumbnail) => `估算偏移 ${shot.deltaMs >= 0 ? '+' : ''}${shot.deltaMs} ms · ${shot.streamed ? '连续采集' : `截图耗时 ${shot.captureMs} ms`}`;

export function ScreenFilmstrip({ miniGame, fetchStrip, setCapture, wirelessAddress, startWireless, enableWireless, connected, start, count, selected, onSelect, controlHost, follow = false, replay = false, view: savedView, onViewChange }: Props) {
  const compact = controlHost !== undefined;
  const [strip, setStrip] = useState(empty);
  const [busy, setBusy] = useState(false);
  const [shotIndex, setShotIndex] = useState(0);
  const shotCount = strip.standaloneCount ?? 0;
  const [ownView, setOwnView] = useState<ScreenView>({ preview: false });
  const view = savedView ?? ownView;
  const changeView = (change: Partial<ScreenView>) => (onViewChange ?? setOwnView)({ ...view, ...change });
  const [liveChoice] = useState(readOpen);
  const open = view.open ?? (replay ? undefined : liveChoice) ?? strip.available;
  const setOpen = (next: boolean) => {
    changeView({ open: next });
    if (replay) return;
    try { localStorage.setItem(openKey, next ? '1' : '0'); } catch { /* 存储不可用时只影响下次打开。 */ }
  };
  const [wireless, setWireless] = useState(false);
  const [manualAddress, setAddress] = useState(() => readSetting('wirelessAddress'));
  const address = manualAddress ?? wirelessAddress ?? '';
  const [enlarged, setEnlarged] = useState(false);
  const [portrait, setPortrait] = useState(false);
  const [error, setError] = useState('');
  const viewport = useRef({ start, count, selected });
  viewport.current = { start, count, selected: shotCount ? Math.min(shotIndex,shotCount-1) : selected };

  useEffect(() => {
    let disposed = false;
    let fetching = false;
    const refresh = async () => {
      if (fetching) return;
      fetching = true;
      const view = viewport.current;
      try {
        const result = await fetchStrip(view.start, open ? view.count : 0, open ? view.selected : -1);
        if (!disposed) setStrip(result);
      } catch {
        if (!disposed) setStrip(empty);
      } finally {
        fetching = false;
      }
    };
    void refresh();
    const timer = window.setInterval(refresh, open ? 250 : 750);
    return () => { disposed = true; window.clearInterval(timer); };
  }, [fetchStrip, open, connected, busy]);

  const toggle = async () => {
    setBusy(true);
    setError('');
    try {
      if (!strip.enabled && wireless && startWireless) await startWireless(address.trim());
      else await setCapture(!strip.enabled);
      if (!strip.enabled) setOpen(true);
    } catch (reason) {
      setError(String(reason));
    } finally {
      setBusy(false);
    }
  };

  const picked = strip.selected && (strip.selected.frame === selected || follow) ? strip.selected : null;
  const visible = (strip.thumbnails ?? []).filter((shot) => shot.frame >= start && shot.frame < start + count);
  const showRow = open && !shotCount && (strip.available || strip.enabled);
  const previewing = showRow && view.preview;
  // 刚点的缩略图先直接显示，不等下一次取图。
  const shown = picked ?? visible.find((shot) => shot.frame === selected) ?? null;
  const showPreview = previewing && shown;
  const pickThumbnail = (shot: Thumbnail) => {
    if (previewing && shown?.id === shot.id) { changeView({ preview: false }); return; }
    changeView({ preview: true });
    onSelect(shot.frame);
  };
  useEffect(() => {
    if (!enlarged) return;
    const close = (event: KeyboardEvent) => { if (event.key === 'Escape') setEnlarged(false); };
    window.addEventListener('keydown', close);
    return () => window.removeEventListener('keydown', close);
  }, [enlarged]);
  useEffect(() => { if (!showPreview) setEnlarged(false); }, [showPreview]);
  const toolbar = (
      <div className="screen-filmstrip-toolbar">
        <button type="button" className="btn ghost" onClick={() => setOpen(!open)} aria-expanded={open}>画面轨道</button>
        {startWireless && <label><input type="checkbox" checked={wireless} disabled={busy || strip.enabled}
          onChange={(event) => setWireless(event.target.checked)} />无线截图</label>}
        {wireless && <input className="input host" aria-label="无线 ADB 地址" placeholder="手机 IP:连接端口" value={address}
          disabled={busy || strip.enabled} onChange={(event) => { setAddress(event.target.value); writeSetting('wirelessAddress', event.target.value); }} />}
        {wireless && enableWireless && !connected && <button type="button" className="btn ghost" disabled={busy}
          title="在已授权的 USB 手机上开启 ADB TCP 5555 并填入 Wi-Fi 地址" onClick={async () => {
            setBusy(true); setError('');
            try { setAddress(await enableWireless()); } catch (reason) { setError(String(reason)); } finally { setBusy(false); }
          }}>通过 USB 开启无线 ADB</button>}
        <button type="button" className="btn ghost" onClick={toggle} disabled={busy || (!strip.enabled && (!connected || (wireless && !address.trim())))} aria-pressed={strip.enabled}>
          <Camera size={14} aria-hidden /> {strip.enabled ? '停止截图' : '采集截图'}
        </button>
        <MemoryCaptureButton miniGame={miniGame} connected={connected} />
        {(error || strip.error) && <small role="alert">{error || strip.error}</small>}
        <details className="cpu-mouse-guide"><summary>CPU Usage 操作指南</summary>
          <dl>
            <dt>滚轮</dt><dd>上下滚动页面</dd>
            <dt>Ctrl + 滚轮</dt><dd>以鼠标位置缩放时间轴</dd>
            <dt>按住中键拖动</dt><dd>左右平移时间轴</dd>
            <dt>左键单击或拖动</dt><dd>选帧或连续查看帧</dd>
            <dt>Shift + 左键拖动</dt><dd>框选 Left Heavy 帧范围</dd>
            <dt>拖动 / 双击纵轴</dt><dd>调整上限 / 恢复自动比例</dd>
            <dt>单击 / 拖动图例</dt><dd>切换分类 / 调整堆叠顺序</dd>
          </dl>
        </details>

      </div>
  );
  const failure = error || strip.error;
  const track = screenTrackState(strip, error);
  const mode = modeNames[strip.mode ?? ''];
  const summary = strip.enabled ? (wireless ? '正在通过无线 ADB 采集截图' : '正在采集手机画面') + (mode ? ` · ${mode}` : '')
    : shotCount ? `存档中有 ${shotCount} 张截图`
    : strip.available ? '已有截图，可在时间轴上方查看' : connected ? '未采集' : '连接设备后可采集';
  const menu = <TrackMenu name="画面" icon={<Images size={14} aria-hidden />} tone={track.tone} state={track.state} detail={failure || summary}>
    <div className="track-panel-head"><strong>画面轨道</strong><span role="status">{summary}</span></div>
    <label className="track-check"><input type="checkbox" checked={open} onChange={(event) => setOpen(event.target.checked)} />在时间轴上方显示缩略图</label>
    {startWireless && <label className="track-check"><input type="checkbox" checked={wireless} disabled={busy || strip.enabled}
      onChange={(event) => setWireless(event.target.checked)} />无线截图</label>}
    {wireless && <div className="track-row"><span>地址</span><input className="input" aria-label="无线 ADB 地址" placeholder="手机 IP:连接端口" value={address}
      disabled={busy || strip.enabled} onChange={(event) => { setAddress(event.target.value); writeSetting('wirelessAddress', event.target.value); }} /></div>}
    {wireless && enableWireless && !connected && <button type="button" className="btn" disabled={busy}
      title="在已授权的 USB 手机上开启 ADB TCP 5555 并填入 Wi-Fi 地址" onClick={async () => {
        setBusy(true); setError('');
        try { setAddress(await enableWireless()); } catch (reason) { setError(String(reason)); } finally { setBusy(false); }
      }}>通过 USB 开启无线 ADB</button>}
    {!isWeb && <button type="button" className={strip.enabled ? 'btn track-primary' : 'btn primary track-primary'} onClick={toggle} disabled={!!(busy || (!strip.enabled && (!connected || (wireless && !address.trim()))))}>
      {strip.enabled ? <><Square size={12} aria-hidden />停止截图</> : <><Camera size={14} aria-hidden />采集截图</>}
    </button>}
    {failure && <p className="track-note is-error" role="alert">{failure}</p>}
  </TrackMenu>;
  return (
    <section className="screen-filmstrip" aria-label="画面轨道">
      {compact ? controlHost && createPortal(menu, controlHost) : toolbar}
      {open && shotCount > 0 && <figure className="screen-filmstrip-preview"><label>截图 {Math.min(shotIndex+1,shotCount)} / {shotCount} <input type="range" aria-label="浏览截图" min={0} max={shotCount-1} value={Math.min(shotIndex,shotCount-1)} onChange={e=>setShotIndex(Number(e.target.value))}/></label>{strip.selected && <img src={imageSource(strip.selected)} alt="存档截图"/>}</figure>}
      {showRow && (
        <div className={`screen-filmstrip-row${portrait ? ' is-portrait' : ''}${previewing ? ' has-preview' : ''}`}>
          {visible.map((shot) => (
            <button type="button" key={shot.frame} aria-label={`跳到采集帧 ${shot.frame + 1}`} aria-pressed={previewing && shown?.id === shot.id}
              title={`${timing(shot)}\n${previewing && shown?.id === shot.id ? '再点一下收起大图' : '点击查看大图'}`}
              className={shown?.id === shot.id ? 'is-selected' : ''} onClick={() => pickThumbnail(shot)}
              style={{ left: `clamp(0px, calc(${((shot.frame - start + 0.5) / count) * 100}% - var(--shot-width) / 2), calc(100% - var(--shot-width)))` }}>
              <img src={imageSource(shot)} alt="" onLoad={(event) => setPortrait(event.currentTarget.naturalHeight > event.currentTarget.naturalWidth)} />
              <span className="mono">#{shot.frame + 1}</span>
            </button>
          ))}
          {visible.length === 0 && <small className="dim">当前帧范围暂无对齐截图</small>}
        </div>
      )}
      {showPreview && (
        <button type="button" className="screen-filmstrip-docked" aria-label="放大选中帧画面" title={`${timing(shown)} · 点击放大`} onClick={() => setEnlarged(true)}>
          <img src={imageSource(shown)} alt="选中帧附近的手机画面" />
        </button>
      )}
      {showPreview && enlarged && createPortal(
        <div className="screen-filmstrip-enlarged" role="dialog" aria-modal="true" aria-label="选中帧画面" onClick={() => setEnlarged(false)}>
          <figure>
            <img src={imageSource(shown)} alt="放大的手机画面" />
            <figcaption>第 {shown.frame + 1} 帧 · {timing(shown)} · 点击或按 Esc 关闭</figcaption>
          </figure>
        </div>, document.body)}
    </section>
  );
}
