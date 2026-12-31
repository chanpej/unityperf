import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Cpu, Play, RefreshCw, Square } from 'lucide-react';
import type { FrameRange } from '../types';
import { formatGpuMetric, gpuMetricLabel, isPercent, primaryMetrics } from '../lib/gpuCounters';
import { EnergyChart, type ChartSpec, type EnergyWindow } from './EnergyPanel';
import { TrackMenu, type TrackTone } from './TrackMenu';

export interface GpuCounterWindow {
  enabled: boolean; serial: string; preset: string; gpu: string; status: string; failed: boolean; samples: number;
  metrics: string[] | null; latest: (number | null)[] | null;
  series: { metric: string; values: (number | null)[] | null }[] | null;
  sampleAxis: boolean; historyMaxMs: number; windowStartMs: number;
}
export interface GpuCounterAPI {
  read: (start: number, count: number, positionMs: number, metrics: string[]) => Promise<GpuCounterWindow>;
  set: (on: boolean, serial: string, preset: string) => Promise<void>;
  devices: () => Promise<{ serial: string; model: string }[]>;
  presets: () => Promise<{ id: string; name: string }[]>;
}

const shownKey = 'upa.gpu.metrics';
const presetKey = 'upa.gpu.preset';

function load<T>(key: string, valid: (value: unknown) => value is T): T | undefined {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(key) ?? 'null');
    return valid(value) ? value : undefined;
  } catch { return undefined; }
}
function store(key: string, value: unknown) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* 只影响下次打开时的默认值。 */ }
}
const isNames = (value: unknown): value is string[] => Array.isArray(value) && value.every(v => typeof v === 'string');
const isText = (value: unknown): value is string => typeof value === 'string';

/** 上次选的曲线在这份数据里一条都没有时，改为显示最常用的一条。 */
export function shownMetrics(recorded: string[], chosen: string[] | undefined): string[] {
  const kept = recorded.filter(name => chosen?.includes(name));
  if (kept.length || chosen?.length === 0) return kept;
  const primary = primaryMetrics.find(name => recorded.includes(name));
  return primary ? [primary] : recorded.slice(0, 1);
}

export function gpuTrackState(view: GpuCounterWindow | undefined, error: string, replay: boolean): { tone: TrackTone; state?: string } {
  if (error || view?.failed) return { tone: 'error', state: '异常' };
  if (view?.enabled) {
    if (view.status === '已暂停') return { tone: 'paused', state: '已暂停' };
    if (view.status !== '采集中') return { tone: 'wait', state: '连接中' };
    const primary = primaryMetrics.find(name => view.metrics?.includes(name));
    const value = primary ? view.latest?.[view.metrics!.indexOf(primary)] : null;
    return { tone: 'live', state: primary && value != null ? formatGpuMetric(primary, value) : '采集中' };
  }
  return view?.samples ? { tone: 'data', state: replay ? '回放' : '已采集' } : { tone: 'off' };
}

interface Props {
  api: GpuCounterAPI; start: number; count: number; selected: number; range: FrameRange | null;
  onRange: (r: FrameRange | null) => void; onSelect: (index: number) => void;
  onWheel: (event: WheelEvent, element: HTMLElement) => void; replay: boolean; follow?: boolean;
  chartHost: HTMLElement | null; controlHost: HTMLElement | null;
}

export function GpuCounterPanel(props: Props) {
  const { api, start, count, replay, chartHost, controlHost } = props;
  const [data, setData] = useState<{ view: GpuCounterWindow; origin: number }>();
  const [chosen, setChosen] = useState(() => load(shownKey, isNames));
  const [preset, setPreset] = useState(() => load(presetKey, isText) ?? 'core');
  const [presets, setPresets] = useState<{ id: string; name: string }[]>([]);
  const [devices, setDevices] = useState<{ serial: string; model: string }[]>([]);
  const [serial, setSerial] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [position, setPosition] = useState(-1);
  const [picked, setPicked] = useState<{ view: GpuCounterWindow; index: number } | null>(null);

  const view = data?.view;
  const recorded = useMemo(() => view?.metrics ?? [], [view?.metrics]);
  const shown = shownMetrics(recorded, chosen);
  const latest = useRef({ start, count, shown }); latest.current = { start, count, shown };
  const shownId = shown.join('|');
  useEffect(() => {
    let live = true; let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      const { start: origin, count: size, shown: metrics } = latest.current;
      try {
        const next = await api.read(origin, size, position, metrics);
        if (live) setData({ view: next, origin });
      } catch (err) { if (live) setError(String(err)); }
      if (live) timer = setTimeout(poll, 350);
    }
    void poll(); return () => { live = false; clearTimeout(timer); };
  }, [api, position, revision, shownId]);
  useEffect(() => { setPicked(null); setPosition(-1); }, [replay, view?.sampleAxis]);

  async function attempt(action: () => Promise<void>) {
    setBusy(true); setError('');
    try { await action(); } catch (err) { setError(err instanceof Error ? err.message : String(err)); } finally { setBusy(false); }
  }
  const refresh = () => attempt(async () => {
    const [rows, groups] = await Promise.all([api.devices(), api.presets()]);
    setPresets(groups); setDevices(rows);
    setSerial(current => rows.some(d => d.serial === current) ? current : rows[0]?.serial ?? '');
  });
  const toggle = () => attempt(async () => {
    await api.set(!view?.enabled, serial, preset);
    setRevision(v => v + 1);
  });
  function pick(name: string, on: boolean) {
    const next = on ? [...shown, name] : shown.filter(v => v !== name);
    setChosen(next); store(shownKey, next);
  }

  const track = gpuTrackState(view, error, replay);
  const status = error || view?.status || '';
  const visible = !!view?.samples;
  const charted = picked?.view ?? view;
  const axis = !view?.sampleAxis ? 'Unity 帧时间轴' : position < 0 ? '最近 30 秒'
    : `${(view.windowStartMs / 1000).toFixed(1)} 至 ${(view.windowStartMs / 1000 + 30).toFixed(1)} 秒`;

  return <>
    {controlHost && createPortal(<TrackMenu name="GPU 硬件" icon={<Cpu size={15} aria-hidden />} tone={track.tone} state={track.state} detail={status}
      onOpen={() => { if (!replay) void refresh(); }}>
      <div className="track-panel-head">
        <strong>{replay ? 'GPU 硬件计数器回放' : 'GPU 硬件计数器'}{view?.gpu && ` · ${view.gpu}`}</strong>
        <span role="status">{status || (visible ? '' : replay ? '这份录制没有 GPU 计数器' : '未采集')}</span>
      </div>
      {!replay && <>
        <div className="track-row"><span>设备</span><div className="track-inline">
          <select aria-label="GPU 计数器设备" value={serial} disabled={busy || view?.enabled} onChange={e => setSerial(e.target.value)}>
            {!devices.length && <option value="">没有找到手机</option>}
            {devices.map(d => <option key={d.serial} value={d.serial}>{d.model || d.serial} · {d.serial}</option>)}
          </select>
          <button type="button" className="btn ghost track-icon" aria-label="刷新设备" title="刷新设备" disabled={busy} onClick={refresh}><RefreshCw size={14} aria-hidden /></button></div></div>
        <div className="track-row"><span>指标组</span>
          <select aria-label="GPU 指标组" value={preset} disabled={busy || view?.enabled} onChange={e => { setPreset(e.target.value); store(presetKey, e.target.value); }}>
            {presets.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select></div>
        <button type="button" className={view?.enabled ? 'btn track-primary' : 'btn primary track-primary'}
          disabled={busy || (!view?.enabled && !serial)} onClick={toggle}>
          {view?.enabled ? <><Square size={12} aria-hidden />停止采集</> : <><Play size={13} aria-hidden />开始采集</>}
        </button>
      </>}
      {visible && <div className="track-row"><span>曲线</span><div className="energy-metrics" role="group" aria-label="GPU 计数器曲线">
        {recorded.map(name => <label key={name} title={name}>
          <input type="checkbox" checked={shown.includes(name)} onChange={e => pick(name, e.currentTarget.checked)} />{gpuMetricLabel(name)}
        </label>)}</div></div>}
      {visible && shown.length > 0 && <p className="track-note">时间轴 · {axis}</p>}
      <p className="track-note">支持骁龙（Adreno）、Mali-G 系列、PowerVR 真机和插线的 iPhone，自动识别。数据是整台手机的 GPU 读数，安卓每 0.2 秒一个点，iPhone 约每秒一个点，按到达时间与帧对齐，不能精确对应单帧。各家指标的算法不同，不适合跨品牌比较数值。</p>
    </TrackMenu>, controlHost)}
    {visible && chartHost && createPortal(<>
      {view.sampleAxis && view.historyMaxMs > 0 && <label className="energy-controls">GPU 历史
        <input type="range" aria-label="拖动回看 GPU 计数器历史" min={0} max={view.historyMaxMs} step="any" style={{ flex: 1 }}
          value={Math.min(view.historyMaxMs, position < 0 ? picked?.view.windowStartMs ?? view.historyMaxMs : position)}
          onChange={e => { setPicked(null); setPosition(Math.round(Number(e.target.value))); }} />
        {(picked || position >= 0) && <button type="button" onClick={() => { setPicked(null); setPosition(-1); }}>返回最新采样</button>}
      </label>}
      {shown.map(name => <EnergyChart key={name} {...props} metric={0} spec={spec(name)}
        view={charted && chartWindow(charted, name)} origin={data?.origin ?? 0} sampleIndex={picked?.index ?? null}
        onSampleSelect={index => { if (charted) setPicked({ view: charted, index }); }} />)}
    </>, chartHost)}
  </>;
}

function spec(name: string): ChartSpec {
  return { id: `gpu-${name}`, title: `GPU 硬件 · ${gpuMetricLabel(name)}`, label: gpuMetricLabel(name), color: '#7a5cd6',
    ceiling: isPercent(name) ? 100 : undefined, format: value => formatGpuMetric(name, value) };
}

/** 把一条指标整理成功耗曲线组件的格式。 */
function chartWindow(view: GpuCounterWindow, name: string): EnergyWindow {
  const values = view.series?.find(s => s.metric === name)?.values ?? [];
  const last = view.latest?.[(view.metrics ?? []).indexOf(name)] ?? null;
  const bin = (value: number | null) => ({ values: [value], coveredMs: 0, durationMs: 0, name: value == null ? '' : view.gpu ? `整机 · ${view.gpu}` : '整机 GPU', pid: 0, seconds: 0, segment: 0 });
  return { enabled: view.enabled, target: view.serial, status: view.status, samples: view.samples, sampleAxis: view.sampleAxis,
    historyMaxMs: view.historyMaxMs, windowStartMs: view.windowStartMs, latest: bin(last), bins: values.map(bin) };
}
