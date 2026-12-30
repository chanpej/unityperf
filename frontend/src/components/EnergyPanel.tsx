import { localIndexFromX, Y_AXIS_WIDTH } from '../lib/viewport';
import { useChartHeight } from './useChartHeight';
import { createPortal } from 'react-dom';
import { useEffect, useRef, useState } from 'react';
import type { FrameRange } from '../types';
import { chartColors, useTheme } from '../lib/theme';
import { BatteryCharging, Play, RefreshCw, Square } from 'lucide-react';
import { TrackMenu, type TrackTone } from './TrackMenu';

export interface EnergyBin {
  values: (number | null)[]; coveredMs: number; durationMs: number;
  name: string; pid: number; seconds: number; segment: number;
}
export interface EnergyWindow {
  source?: string; historyMaxMs?: number; windowStartMs?: number; sampleAxis?: boolean; enabled: boolean; target: string; status: string; samples: number; bins: EnergyBin[] | null;
  latest?: { values: (number | null)[]; name: string; pid: number; seconds: number } | null;
}
export interface EnergyAPI {
  devices?: () => Promise<{serial:string; model:string}[]>;
  processes: () => Promise<{pid:number; name:string; bundle:string}[]>;
  read: (start: number, count: number, positionMs: number) => Promise<EnergyWindow>;
  set: (on: boolean, target: string) => Promise<void>;
}
const iphoneMetrics = ['总能耗影响', 'CPU', 'GPU', '网络', '显示'];
const androidMetrics = ['电池功率', '电池电流', '电池电压'];
const fmt = (value: number | undefined | null) => value == null ? '—' : Number(value.toPrecision(4)).toString();

/** 模块行“功耗”按钮上的状态。后端只给出状态文字，这里按已知文案归类。 */
export function energyTrackState(view: EnergyWindow | undefined, error: string, replay: boolean): { tone: TrackTone; state?: string } {
  if (error) return { tone: 'error', state: '异常' };
  if (view?.enabled) {
    const status = view.status ?? '';
    if (!status || status.startsWith('正在')) return { tone: 'wait', state: '连接中' };
    if (status === '已暂停' || /外部供电|拔线|充电/.test(status)) return { tone: 'paused', state: '已暂停' };
    if (status.includes('放电中') || /PID \d+/.test(status)) {
      const value = view.latest?.values?.[0];
      const unit = view.source === 'android-battery' ? 'W' : '分';
      return { tone: 'live', state: value == null ? '采集中' : `${fmt(value)} ${unit}` };
    }
    return { tone: 'error', state: '异常' };
  }
  if (view?.samples) return { tone: 'data', state: replay ? '回放' : '已采集' };
  return { tone: 'off' };
}

interface EnergyPanelProps {
  chartHost?: HTMLDivElement | null;
  api: EnergyAPI; start: number; count: number; selected: number; range: FrameRange | null;
  onRange: (r: FrameRange | null) => void; onSelect: (index: number) => void;
  onWheel: (event: WheelEvent, element: HTMLElement) => void; replay: boolean;
  /** 跟随最新帧（实时录制）：读数显示截至游标的最近一个有效采样，避免在“无样本”和数值之间来回跳。 */
  follow?: boolean;
  /** 传入时把采集设置收进模块行的“功耗”按钮；为 null 表示按钮位置尚未挂载。 */
  controlHost?: HTMLElement | null;
}

export function EnergyPanel(props: EnergyPanelProps) {
  const { api, start, count, replay, chartHost, controlHost } = props;
  const compact = controlHost !== undefined;
  const [platform,setPlatform] = useState('iPhone');
  const [devices,setDevices] = useState<{serial:string; model:string}[]>([]);
  const [serial,setSerial] = useState('');
  const [view, setView] = useState<EnergyWindow>();
  const [inspection, setInspection] = useState<{window: EnergyWindow; index: number} | null>(null);
  useEffect(() => { setInspection(null); }, [replay, view?.sampleAxis, view?.target]);
  const [position, setPosition] = useState(-1);
  useEffect(() => { setPosition(-1); }, [replay,view?.sampleAxis]);
  const android = (view?.samples || view?.enabled) ? view.source === 'android-battery' : platform === 'Android';
  const platformLabel = android ? 'Android' : 'iPhone';
  const metrics = android ? androidMetrics : iphoneMetrics;
  useEffect(()=>{setMetricsShown([0]);setInspection(null);},[android]);
  const [origin, setOrigin] = useState(0);
  const [metricsShown, setMetricsShown] = useState<number[]>([0]);
  const [target, setTarget] = useState('com.tencent.xin');
  const [processes,setProcesses] = useState<Awaited<ReturnType<EnergyAPI['processes']>>>([]);
  const [loading,setLoading] = useState(false);
  async function refreshProcesses(forAndroid = android) {
    setLoading(true);setError('');
    try {
      if (forAndroid) { const rows = await api.devices?.() ?? [];setDevices(rows);if(!rows.some(d=>d.serial===serial))setSerial(rows[0]?.serial ?? '');if(!rows.length)setError('请先连接无线 ADB，再拔掉充电线并刷新设备'); }
      else setProcesses(await api.processes());
    } catch(err) {setError(String(err));} finally {setLoading(false);}
  }
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const viewport = useRef({ start, count }); viewport.current = { start, count };
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let live = true; let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      const {start: offset, count: size} = viewport.current;
      try {
        const next = await api.read(offset, size, position);
        if (live) { setView(next); setOrigin(offset); }
      } catch (err) { if (live) setError(String(err)); }
      if (live) timer = setTimeout(poll, 350);
    }
    void poll(); return () => { live = false; clearTimeout(timer); };
  }, [api, revision, position]);
  const visible = !!(view?.enabled || view?.samples);
  async function toggle() {
    setBusy(true);setError('');try {await api.set(!view?.enabled,android ? `android:${serial}` : target.trim());setRevision(v=>v+1);} catch (err) {setError(String(err));} finally {setBusy(false);}
  }
  const charts = visible && metricsShown.map(metric => (
    <EnergyChart key={`${platformLabel}-${metric}`} {...props} view={inspection?.window ?? view} origin={origin} metric={metric} sampleIndex={inspection?.index ?? null}
      onSampleSelect={index => { const window = inspection?.window ?? view; if (window) setInspection({window,index}); }} />
  ));
  const canToggle = !busy && !(android && !serial && !view?.enabled);
  const refreshLabel = loading ? '正在读取…' : android ? '刷新设备' : '刷新进程';
  const statusText = error || view?.status || '';
  const statusClass = statusText.includes('外部供电') ? 'is-external-power' : undefined;
  const sourceSelect = <select aria-label="能耗来源" value={platformLabel} disabled={view?.enabled || !!view?.samples}
    onChange={e=>{
      setPlatform(e.target.value);
      if (compact && e.target.value === 'Android' && !devices.length) void refreshProcesses(true);
    }}><option>iPhone</option><option>Android</option></select>;
  const targetSelect = android ? <select aria-label="Android 无线 ADB 设备" value={serial} disabled={view?.enabled || loading} onChange={e=>setSerial(e.target.value)}>
    {!devices.length && <option value="">无线 ADB 设备</option>}
    {devices.map(d=><option key={d.serial} value={d.serial}>{d.model || d.serial} · {d.serial}</option>)}
  </select> : <select aria-label="iPhone 目标进程" value={target} disabled={view?.enabled || loading} onChange={e=>setTarget(e.target.value)}>
    <option value="com.tencent.xin">微信（自动匹配）</option>
    {processes.map(p=><option key={p.pid} value={String(p.pid)}>{p.name} · PID {p.pid}{p.bundle ? ` · ${p.bundle}` : ''}</option>)}
  </select>;
  const metricsGroup = visible && <div className="energy-metrics" role="group" aria-label={`${platformLabel} 能耗指标`}>
    {metrics.map((label, index) => <label key={label}>
      <input type="checkbox" checked={metricsShown.includes(index)} onChange={event => {
        const checked = event.currentTarget.checked;
        setMetricsShown(previous => checked ? [...previous, index] : previous.filter(id => id !== index));
      }} />{label}
    </label>)}
  </div>;
  const axisText = view?.sampleAxis ? (position < 0 ? '最近 30 秒' : `历史区间 · ${((view.windowStartMs ?? 0)/1000).toFixed(1)} 至 ${((view.windowStartMs ?? 0)/1000+30).toFixed(1)} 秒`) : 'Unity 帧时间轴';
  const helpText = android ? '仅支持无线 ADB，检测到外部供电时暂停采集。Perfetto 电池侧读数。功率 W = |电流 mA| × 电压 V / 1000；表示电池充放电功率的幅值。拔掉充电器后可用于观察整机耗电趋势，包含屏幕、系统和其他应用。充电时不能代表整机耗电。电流方向遵循厂商实现，此处显示幅值。设备未提供 CPU、GPU 电源轨道分项。' : 'Xcode 能耗影响评分（分）可超过 100。同一设备上，同一指标的分数越高，估计能耗影响越大。评分无法直接换算为瓦特。Unity 帧时间轴按接收时间估算对齐，虚线表示短暂缺样。';

  const toolbar = <div className="energy-toolbar" role="toolbar" aria-label={`${platformLabel} 能耗工具栏`}>
    {!replay && <>{sourceSelect}<label><input type="checkbox" checked={!!view?.enabled} disabled={!canToggle} onChange={toggle}/>采集 {platformLabel} 能耗</label>
    {targetSelect}<button type="button" disabled={loading} onClick={()=>refreshProcesses()}>{refreshLabel}</button></>}
    {replay && visible && <strong>{platformLabel} 能耗回放</strong>}
    <span role="status" className={statusClass} title={statusText}>{statusText}</span>
    {metricsGroup}
    {visible && metricsShown.length > 0 && <>
      <span>{axisText}</span>
      <button type="button" {...{popovertarget:"energy-help"}}>说明</button>
      <div {...{popover:"auto"}} id="energy-help" className="energy-help">{helpText}</div>
    </>}
  </div>;

  const track = energyTrackState(view, error, replay);
  const menu = <TrackMenu name="功耗" icon={<BatteryCharging size={15} aria-hidden />} tone={track.tone} state={track.state} detail={statusText}
    onOpen={() => { if (android && !replay && !view?.enabled && !devices.length && !loading) void refreshProcesses(); }}>
    <div className="track-panel-head">
      <strong>{replay ? `${platformLabel} 功耗回放` : `${platformLabel} 功耗`}</strong>
      <span role="status" className={statusClass}>{statusText || (replay ? (visible ? '' : '这份录制没有能耗样本') : '未采集')}</span>
    </div>
    {!replay && <>
      <div className="track-row"><span>来源</span>{sourceSelect}</div>
      <div className="track-row"><span>{android ? '设备' : '进程'}</span><div className="track-inline">{targetSelect}
        <button type="button" className="btn ghost track-icon" aria-label={refreshLabel} title={refreshLabel} disabled={loading} onClick={()=>refreshProcesses()}>
          <RefreshCw size={14} aria-hidden /></button></div></div>
      <button type="button" className={view?.enabled ? 'btn track-primary' : 'btn primary track-primary'} disabled={!canToggle} onClick={toggle}>
        {view?.enabled ? <><Square size={12} aria-hidden />停止采集</> : <><Play size={13} aria-hidden />开始采集</>}
      </button>
    </>}
    {visible && <div className="track-row"><span>曲线</span>{metricsGroup}</div>}
    {visible && metricsShown.length > 0 && <p className="track-note">时间轴 · {axisText}</p>}
    <p className="track-note">{helpText}</p>
  </TrackMenu>;

  return <section className="energy-panel" aria-label={`${platformLabel} 能耗`}>
    {compact ? controlHost && createPortal(menu, controlHost) : toolbar}
    {view?.sampleAxis && (view.historyMaxMs ?? 0) > 0 && <label className="energy-controls">历史时间轴
      <input type="range" aria-label="拖动回看能耗历史" min={0} max={view.historyMaxMs} step="any" style={{flex:1}}
        value={Math.min(view.historyMaxMs!,position < 0 ? (inspection?.window.windowStartMs ?? view.historyMaxMs!) : position)}
        onChange={event=>{ setInspection(null);setPosition(Math.round(Number(event.target.value))); }} />
    </label>}
    {(inspection || position >= 0) && <button type="button" onClick={() => {setInspection(null);setPosition(-1);}}>返回最新采样</button>}
    {chartHost ? createPortal(charts, chartHost) : charts}
  </section>;
}

/** 截至 index（含）最近一个该指标有值的分箱；功耗采样比帧稀疏，最新几帧通常还没有样本。 */
function latestSampleAt(bins: EnergyBin[], index: number, metric: number) {
  for (let i = Math.min(index, bins.length - 1); i >= 0; i--) if (bins[i].values[metric] != null) return bins[i];
  return undefined;
}

/** 让其他轨道借用这套曲线：自带名称、单位和颜色。 */
export interface ChartSpec {
  id: string; title: string; label: string; color: string;
  /** 固定的纵轴上限，例如百分比用 100。 */
  ceiling?: number;
  format: (value: number | null | undefined) => string;
}

export function EnergyChart({ start, count, selected, range, onRange, onSelect, onWheel, view, origin, metric, sampleIndex, onSampleSelect, follow = false, spec }:
  Omit<EnergyPanelProps, 'api' | 'chartHost' | 'controlHost'> & { spec?: ChartSpec; view?: EnergyWindow; origin: number; metric: number; sampleIndex: number | null; onSampleSelect: (index:number)=>void }) {
  const colors = chartColors[useTheme()];
  const canvas = useRef<HTMLCanvasElement>(null);
  const drag = useRef<{ pointer: number; anchor: number; range: boolean } | null>(null);
  const android = view?.source === 'android-battery';
  const metrics = android ? androidMetrics : iphoneMetrics;
  const resize = useChartHeight(spec?.id ?? `energy-${android ? 'android' : 'ios'}-${metric}`, spec?.label ?? metrics[metric]);
  const score = (value: number | undefined | null) => spec ? spec.format(value) : value == null ? '—' : `${fmt(value)} ${android ? ['W','mA','V'][metric] : '分'}`;
  const data = view?.bins ?? [];
  const index = selected - origin;
  const standalone = !!view?.sampleAxis;
  const cursor = standalone ? sampleIndex : selected - start;
  const current = standalone ? (sampleIndex === null ? (view?.windowStartMs === view?.historyMaxMs ? view?.latest : data[data.length-1]) : data[sampleIndex])
    : follow ? latestSampleAt(data, index, metric) ?? data[index] : data[index];
  const lo = range ? Math.max(0, range.start - origin) : index;
  const hi = range ? Math.min(data.length - 1, range.end - origin) : index;
  const rows = lo >= 0 && hi >= lo ? data.slice(lo, hi + 1) : [];
  const peak = rows.reduce<number | null>((v,b) => b.values[metric] == null ? v : Math.max(v ?? 0,b.values[metric]!), null);
  const measured = rows.flatMap(b => b.values[metric] ?? []);
  const average = measured.length ? measured.reduce((a,b) => a+b, 0) / measured.length : null;
  useEffect(() => {
    const el = canvas.current; if (!el) return;
    function paint() {
      if (!el) return;
      const width = el.clientWidth, height = el.clientHeight;
      const ratio = window.devicePixelRatio || 1;
      el.width = Math.round(width * ratio); el.height = Math.round(height * ratio);
      const ctx = el.getContext('2d'); const columns=standalone ? data.length : count;
      if (!ctx || !width || !columns) return;
      ctx.scale(ratio,ratio);
      const plotWidth = width - Y_AXIS_WIDTH;
      if (plotWidth <= 0) return;
      const dx = plotWidth / columns;
      const top = 9, bottom = height - 8;
      const maxValue = data.reduce((most, bin) => Math.max(most, bin.values[metric] ?? 0), spec?.ceiling ?? 0);
      const magnitude = maxValue ? 10 ** Math.floor(Math.log10(maxValue)) : 1;
      const scale = ([1,2,5,10].find(n => n * magnitude >= maxValue) ?? 10) * magnitude;
      ctx.font = '10px sans-serif';
      for (const fraction of [0, 0.5, 1]) {
        const y = bottom - fraction * (bottom-top);
        ctx.fillStyle = colors.label;
        ctx.fillText(score(scale*fraction), 3, y+3, Y_AXIS_WIDTH-5);
        ctx.fillStyle = colors.grid;
        ctx.fillRect(Y_AXIS_WIDTH, y, plotWidth, 1);
      }
      ctx.save();ctx.beginPath();ctx.rect(Y_AXIS_WIDTH,0,plotWidth,height);ctx.clip();
      if (!standalone && range) {ctx.fillStyle = '#548ccc32';ctx.fillRect(Y_AXIS_WIDTH+(range.start-start)*dx,0,(range.end-range.start+1)*dx,height);}
      ctx.strokeStyle = ctx.fillStyle = spec?.color ?? '#12a377';
      ctx.lineWidth = 1.7;
      let previous: {x:number; y:number; segment:number} | undefined;
      let gapMs = 0;
      for (const [i,bin] of data.entries()) {
        const value=bin.values[metric];
        if (value == null) {
          gapMs += bin.durationMs;
          if (!bin.durationMs || bin.pid || gapMs > 1000) previous=undefined;
          continue;
        }
        const x=Y_AXIS_WIDTH+((standalone ? 0 : origin-start)+i+0.5)*dx;
        const y=bottom-value/scale*(bottom-top);
        if(previous && previous.segment===bin.segment) {
          ctx.setLineDash(gapMs ? [2,3] : []);
          ctx.beginPath();ctx.moveTo(previous.x,previous.y);ctx.lineTo(x,y);ctx.stroke();
        } else {ctx.fillRect(x-1,y-1,2,2);}
        previous={x,y,segment:bin.segment};gapMs=0;
      }
      if(cursor !== null && cursor >= 0 && cursor < columns){
        const x=Y_AXIS_WIDTH+(cursor+0.5)*dx;
        ctx.fillStyle=colors.sampleCursor;ctx.fillRect(x,0,1,height);
        const text=current?.values[metric] == null ? '无样本' : score(current.values[metric]);
        const labelWidth=ctx.measureText(text).width+8;
        const left=x+labelWidth+4<=width ? x+3 : Math.max(Y_AXIS_WIDTH,x-labelWidth-3);
        ctx.fillStyle=colors.tag;ctx.fillRect(left,0,labelWidth,16);
        ctx.fillStyle='#ffffff';ctx.fillText(text,left+4,12);
      }
      ctx.restore();
    }
    paint(); const obs=new ResizeObserver(paint);obs.observe(el);return ()=>obs.disconnect();
  }, [view, start,count,origin,metric,selected,range,cursor,current,colors]);
  useEffect(() => {
    const el = canvas.current;
    if (!el || standalone) return;
    const wheel = (event: WheelEvent) => {
      if (!event.ctrlKey) return;
      if (event.cancelable) event.preventDefault();
      onWheel(event, el);
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => el.removeEventListener('wheel', wheel);
  }, [onWheel, standalone]);
  const columns = standalone ? data.length : count;
  function at(event: React.PointerEvent<HTMLCanvasElement>) {
    const rect = event.currentTarget.getBoundingClientRect();
    const local = localIndexFromX(event.clientX - rect.left - Y_AXIS_WIDTH, rect.width - Y_AXIS_WIDTH, columns);
    return standalone ? local : start + local;
  }
  function select(index: number) {
    if (standalone) onSampleSelect(index);
    else onSelect(index);
  }
  function move(event: React.PointerEvent<HTMLCanvasElement>) {
    const gesture = drag.current;
    if (!gesture || gesture.pointer !== event.pointerId) return;
    const index = at(event);
    select(index);
    if (gesture.range) onRange({ start: Math.min(gesture.anchor, index), end: Math.max(gesture.anchor, index) });
  }
  return <><div className="profiler-chart energy-chart" style={resize.style}><div className="profiler-chart-meta">
      <span className="profiler-chart-title">{spec?.title ?? `${android ? 'Android' : 'iPhone'} · ${metrics[metric]}`}</span>
      <strong>{score(current?.values[metric])}</strong><small>{current?.name ? (spec ? current.name : android ? `整机电池 · ${current.seconds.toFixed(1)} 秒` : `${current.name} · PID ${current.pid} · 采样 ${current.seconds} 秒`) : '当前时段无样本'}</small>
    </div><canvas ref={canvas} tabIndex={0} aria-label={`${spec?.label ?? metrics[metric]}曲线`}
      title="按住左键拖动游标，或按住 ← / → 连续移动。Unity 帧时间轴支持 Shift + 拖动框选。"
      onPointerDown={event => {
        if (!columns || event.button !== 0) return;
        event.currentTarget.focus();
        event.currentTarget.setPointerCapture?.(event.pointerId);
        const anchor = at(event);
        drag.current = { pointer: event.pointerId, anchor, range: !standalone && event.shiftKey };
        if (!standalone) onRange(null);
        select(anchor);
      }}
      onPointerMove={move}
      onPointerUp={event => { move(event); drag.current = null; }}
      onLostPointerCapture={() => { drag.current = null; }}
      onKeyDown={event => {
        if (!standalone || !columns || (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight')) return;
        event.preventDefault(); event.stopPropagation();
        const next = (sampleIndex ?? columns - 1) + (event.key === 'ArrowLeft' ? -1 : 1);
        onSampleSelect(Math.max(0, Math.min(columns - 1, next)));
      }} />{resize.handle}</div>

      {!standalone && range && lo<=hi && <div className="energy-summary">{spec ? `可见选区 · 平均 ${score(average)} · 峰值 ${score(peak)}`
        : <>可见选区 {fmt(rows.reduce((n,b)=>n+b.durationMs,0)/1000)} s · 有效覆盖 {fmt(rows.reduce((n,b)=>n+b.coveredMs,0)/1000)} s · 峰值 {score(peak)}</>}</div>}</>;
}
