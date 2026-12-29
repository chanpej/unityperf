import { PerformanceOverview, type OverviewActions } from './PerformanceOverview';
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { CpuTimelineFrame, FrameData, FrameRange, HeavyProfile, ProfilerModuleId, SampleNode } from '../types';
import { DEFAULT_ENABLED, PROFILER_MODULES } from '../lib/profiler';
import { clampDetailHeight, loadDetailHeight, saveDetailHeight } from '../lib/detailHeight';
import {
  DEFAULT_VISIBLE, Y_AXIS_WIDTH,
  clampViewport,
  goCurrent,
  localIndexFromX,
  maxStart,
  panViewport,
  seekTo,
  selectInView,
  selectedInWindow,
  setViewportStart,
  wheelPanDelta,
  wheelIntent,
  wheelZoomFactor,
  zoomViewport,
  type Viewport,
} from '../lib/viewport';
import { ProfilerToolbar } from './ProfilerToolbar';
import { ScreenFilmstrip, type ScreenFilmstripData, type ScreenView } from './ScreenFilmstrip';
import { ProfilerChart } from './ProfilerChart';
import { ProfilerDetail, type CpuTab } from './ProfilerDetail';

import { EnergyPanel, type EnergyAPI } from './EnergyPanel';
import { GpuCounterPanel, type GpuCounterAPI } from './GpuCounterPanel';
import { isWeb } from '../lib/platform';
import { MemoryCaptureButton } from './MemoryCaptureButton';
import { PopoverButton } from './TrackMenu';
import { Keyboard } from 'lucide-react';

export interface FrameFocus {index?:number; follow?:boolean; tab?:CpuTab}
interface Props {
  focus?: FrameFocus;
  overview?: OverviewActions;
  suspended?: boolean;
  /** 当前会话已接收的总帧数，含缓冲区已淘汰的帧。 */
  revision?: number;
  energy?: EnergyAPI; gpuCounters?: GpuCounterAPI; replay?: boolean;
  miniGame?: boolean;
  /** 全量帧（测试或小数据）；与 fetchRange 二选一。 */
  frames?: FrameData[];
  totalCount?: number;
  fetchRange?: (offset: number, limit: number) => Promise<FrameData[]>;
  getFrame?: (index: number) => Promise<FrameData>;
  getHierarchy?: (index: number) => Promise<SampleNode[]>;
  getTimeline?: (index: number, frameIndex: number) => Promise<CpuTimelineFrame[]>;
  getHeavyProfile?: (start: number, end: number) => Promise<HeavyProfile>;
  getScreenshots?: (offset: number, count: number, selected: number) => Promise<ScreenFilmstripData>;
  wirelessAddress?: string;
  startWireless?: (address: string) => Promise<void>;
  enableWireless?: () => Promise<string>;
  setScreenCapture?: (enabled: boolean) => Promise<void>;
  recording: boolean;
  connected: boolean;
  deepProfiling?: boolean;
  deepProfilerSupported?: boolean;
  callStacks?: boolean;
  onClear: () => void;
  onToggleRecord: () => void;
  onPause: () => void;

  onImport: () => void;
  onDeepProfiling?: (on: boolean) => void;
  onCallStacks?: (on: boolean) => void;
}

interface LoadedHierarchy { frame: number; rows: SampleNode[] }

/**
 * 按会话内的绝对帧号加载 CPU Hierarchy。实时跟随时目标帧每次刷新都会变化：
 * 同一时间只保留一个请求，完成后再请求最新目标，新数据到达前保留上一次结果。
 */
function useHierarchy(load: ((index: number) => Promise<SampleNode[]>) | undefined,
  frame: number, index: number, active: boolean, session: number, retry: number) {
  const [loaded, setLoaded] = useState<LoadedHierarchy>();
  const want = useRef<{ frame: number; index: number } | null>(null);
  const busy = useRef(false);
  const epoch = useRef(0);
  const alive = useRef(true);
  const lastSession = useRef(session);
  const loadRef = useRef(load);
  loadRef.current = load;

  const pump = useCallback(function run() {
    const target = want.current;
    const fetch = loadRef.current;
    if (busy.current || !target || !fetch) return;
    busy.current = true;
    const started = epoch.current;
    const finish = (rows: SampleNode[]) => {
      busy.current = false;
      if (!alive.current) return;
      if (started === epoch.current) setLoaded({ frame: target.frame, rows });
      if (want.current && want.current !== target) run();
    };
    fetch(target.index).then((rows) => finish(rows ?? []), () => finish([]));
  }, []);

  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);

  // 清空或重新录制后帧号从头计数，旧会话的结果不能再匹配新帧。
  useEffect(() => {
    if (session < lastSession.current) {
      epoch.current++;
      setLoaded(undefined);
    }
    lastSession.current = session;
  }, [session]);

  useEffect(() => {
    if (!active) {
      want.current = null;
      return;
    }
    if (frame < 0 || !load) {
      want.current = null;
      epoch.current++;
      setLoaded(undefined);
      return;
    }
    want.current = { frame, index };
    pump();
  }, [frame, index, active, retry, load, pump]);

  return loaded;
}

const initialVp: Viewport = {
  start: 0,
  visible: DEFAULT_VISIBLE,
  selected: 0,
  follow: true,
};

/** Unity Profiler 2022 主视图：实时滚动 / 暂停视野 / 滚轮缩放。 */
export function ProfilerView({ suspended = false, focus, overview, revision, miniGame, energy, gpuCounters, replay=false,
  frames, totalCount, fetchRange, getFrame, getHierarchy, getTimeline, getHeavyProfile, recording, connected,
  getScreenshots, setScreenCapture, wirelessAddress, startWireless, enableWireless,
  deepProfiling = false, deepProfilerSupported, callStacks = false,
  onClear, onToggleRecord, onPause, onImport, onDeepProfiling, onCallStacks,
}: Props) {
  const [chartHost,setChartHost] = useState<HTMLDivElement | null>(null);
  const [energyHost, setEnergyHost] = useState<HTMLSpanElement | null>(null);
  const [gpuHost, setGpuHost] = useState<HTMLSpanElement | null>(null);
  const [gpuChartHost, setGpuChartHost] = useState<HTMLDivElement | null>(null);
  const [screenHost, setScreenHost] = useState<HTMLSpanElement | null>(null);
  const [energyRange,setEnergyRange]=useState<FrameRange | null>(null);
  const [enabled, setEnabled] = useState<ProfilerModuleId[]>(DEFAULT_ENABLED);
  const [active, setActive] = useState<ProfilerModuleId>('cpu');
  const [vp, setVp] = useState<Viewport>(() => overview ? {...initialVp, visible:240} : initialVp);
  const [slice, setSlice] = useState<FrameData[]>([]);
  const sliceStart = useRef(0);
  const [pickedFrame, setPickedFrame] = useState<{ index: number; frame: FrameData } | null>(null);
  const [rangeError, setRangeError] = useState(false);
  const [retry,setRetry] = useState(0);
  const [screenView, setScreenView] = useState<ScreenView>({ preview: false });
  const [heavyRange, setHeavyRange] = useState<FrameRange | null>(null);
  const [timelineRange, setTimelineRange] = useState<FrameRange | null>(null);
  const [cpuTab, setCpuTab] = useState<CpuTab>('hierarchy');
  const [detailH, setDetailH] = useState(loadDetailHeight);
  const [yAxisMax, setYAxisMax] = useState<Partial<Record<ProfilerModuleId, number>>>({});
  const drag = useRef<{ startY: number; startH: number } | null>(null);

  const total = totalCount ?? frames?.length ?? 0;
  const validHeavyRange = heavyRange && heavyRange.end < total ? heavyRange : null;
  const cpuRange = cpuTab === 'timeline' ? timelineRange : cpuTab === 'left-heavy' ? validHeavyRange : null;
  const syncTimelineRange = useCallback((range: FrameRange | null) => {
    setTimelineRange(range);
    if (!range) return;
    setVp((previous) => {
      const current = clampViewport(previous, total);
      if (range.end >= current.start && range.start < current.start + current.visible) return previous;
      const start = range.start < current.start ? range.start : range.end - current.visible + 1;
      return { ...previous, start: Math.max(0, start), selected: current.selected, follow: false };
    });
  }, [total]);
  const windowed = useMemo(() => clampViewport(vp, total), [vp, total]);
  const showingOverview = !!overview;
  const detailIndex = windowed.selected;
  // 同一会话追加新帧不会改变历史采样，环形缓冲淘汰旧帧后相同下标才指向另一帧。
  const sessionFrames = revision ?? total;
  const retainedOffset = Math.max(0, sessionFrames - total);
  const targetFrame = detailIndex >= 0 ? retainedOffset + detailIndex : -1;
  const loaded = useHierarchy(getHierarchy, targetFrame, detailIndex, !suspended, sessionFrames, retry);
  const loadedAt = loaded ? loaded.frame - retainedOffset : -1;
  const loadedUsable = !!loaded && loadedAt >= 0 && loadedAt < total;
  const exactHierarchy = !!loaded && loaded.frame === targetFrame;
  // 跟随最新帧时选中帧每次刷新都会变化，新调用树到达前继续显示上一帧的结果。
  const hierarchy = loaded && (exactHierarchy || (windowed.follow && loadedUsable)) ? loaded.rows : [];
  const localSelected = selectedInWindow(windowed);
  // 跟随最新帧时帧窗口异步读取、比总帧数晚一步。选中线和图例读数落在已读到的最新一帧上，
  // 否则窗口未满时选中帧暂时超出已读数据，竖线和读数每次刷新都会先消失再出现。
  const chartSelected = windowed.follow && windowed.selected >= 0 && slice.length > 0 ? slice.length - 1 : localSelected;
  const picked = frames?.[windowed.selected]
    ?? (pickedFrame && (pickedFrame.index === windowed.selected || windowed.follow) ? pickedFrame.frame : null);

  useEffect(() => {
    setVp((cur) => {
      let next = clampViewport(cur, total);
      // 多轨允许无选中或将选中帧平移出窗口，概览的游标与热点需要同一帧可见。
      if (showingOverview && total > 0 && selectedInWindow(next) < 0) {
        next = seekTo(next, total, next.selected < 0 ? total - 1 : next.selected);
      }
      return { ...next, visible: cur.visible };
    });
  }, [total, showingOverview]);

  const lastFocus = useRef<FrameFocus>();
  useEffect(()=>{
    if (!focus || lastFocus.current===focus) return;
    lastFocus.current=focus;
    if (focus.tab) {
      setEnabled(cur=>cur.includes('cpu') ? cur : ['cpu', ...cur]);
      setActive('cpu');
      setCpuTab(focus.tab);
    }
    if (focus.follow || focus.index!==undefined) {
      setVp(cur=>{
        const next=seekTo(cur,total,focus.follow ? total-1 : focus.index!);
        return {...next,visible:cur.visible,follow:!!focus.follow};
      });
    }
  },[focus,total]);

  useEffect(() => {
    if (suspended) return;
    // 只在拿到结果后更新错误状态：每次刷新先清除再报错会让概览在错误提示和图表之间来回切换。
    if (frames) {
      setRangeError(false);
      sliceStart.current = windowed.start;
      setSlice(frames.slice(windowed.start, windowed.start + windowed.visible));
      return;
    }
    if (!fetchRange || total === 0) {
      setRangeError(false);
      setSlice([]);
      return;
    }
    let live = true;
    fetchRange(windowed.start, windowed.visible).then((rows) => {
      if (live) {
        sliceStart.current = windowed.start;
        setSlice(rows ?? []);
        setRangeError(!rows?.length);
      }
    }).catch(() => {
      if (live) { setRangeError(true); setSlice([]); }
    });
    return () => {
      live = false;
    };
  }, [frames, fetchRange, total, windowed.start, windowed.visible, revision, suspended, retry]);

  useEffect(() => {
    if (suspended || showingOverview || total === 0 || windowed.selected < 0) {
      setPickedFrame(null);
      return;
    }
    if (frames) {
      return;
    }
    if (!getFrame) {
      const frame = sliceStart.current === windowed.start ? slice[localSelected] : undefined;
      setPickedFrame(frame ? { index: windowed.selected, frame } : null);
      return;
    }
    let live = true;
    getFrame(windowed.selected).then((f) => {
      if (live) setPickedFrame(f ? { index: windowed.selected, frame: f } : null);
    }).catch(() => {
      if (live) setPickedFrame(null);
    });
    return () => {
      live = false;
    };
  }, [frames, getFrame, localSelected, slice, total, windowed.selected, windowed.start, showingOverview, suspended]);

  const onResizePointerDown = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    try {
      e.currentTarget.setPointerCapture(e.pointerId);
    } catch {
      // jsdom 可能没有 Pointer Capture
    }
    drag.current = { startY: e.clientY, startH: detailH };
  }, [detailH]);

  const onResizePointerMove = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    setDetailH(clampDetailHeight(drag.current.startH + (drag.current.startY - e.clientY)));
  }, []);

  const onResizePointerUp = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    drag.current = null;
    try {
      e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      // capture 可能已释放
    }
    setDetailH((h) => {
      saveDetailHeight(h);
      return h;
    });
  }, []);

  const apply = useCallback((next: Viewport) => {
    setVp((cur) => ({
      ...clampViewport(next, total),
      visible: next.visible === windowed.visible ? cur.visible : next.visible,
    }));
  }, [total, windowed.visible]);

  const clampSeek = useCallback((i: number) => {
    apply(seekTo(windowed, total, i));
  }, [apply, total, windowed]);

  const onSelectLocal = useCallback((local: number) => {
    apply(selectInView(windowed, total, local));
  }, [apply, total, windowed]);

  const onWheelChart = useCallback((e: WheelEvent, wrap: HTMLElement) => {
    if (total === 0) return;
    if (e.cancelable) e.preventDefault();

    const rect = wrap.getBoundingClientRect();
    const local = localIndexFromX(e.clientX - rect.left - Y_AXIS_WIDTH, rect.width - Y_AXIS_WIDTH, windowed.visible);
    const anchor = windowed.start + local;
    if (!e.ctrlKey && wheelIntent(e.shiftKey, e.deltaX || 0, e.deltaY) === 'pan') {
      const dx = e.deltaX || 0;
      const delta = dx !== 0
        ? Math.sign(dx) * Math.max(1, Math.round(windowed.visible * 0.1))
        : wheelPanDelta(e.deltaY, windowed.visible);
      apply(panViewport(windowed, total, delta));
      return;
    }
    apply(zoomViewport(windowed, total, wheelZoomFactor(e.deltaY), anchor));
  }, [apply, total, windowed]);

  useEffect(() => {
    if (suspended) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement) return;
      if (windowed.selected < 0) return;
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        apply(seekTo(windowed, total, windowed.selected - 1));
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        apply(seekTo(windowed, total, windowed.selected + 1));
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [apply, total, windowed, suspended]);

  const toggle = (id: ProfilerModuleId) => {
    setEnabled((cur) => {
      if (cur.includes(id)) {
        const next = cur.filter((x) => x !== id);
        return next.length === 0 ? cur : next;
      }
      return [...cur, id];
    });
    setActive(id);
  };

  const visibleMods = PROFILER_MODULES.filter((m) => enabled.includes(m.id));
  // GPU 硬件曲线紧跟 GPU Usage，方便上下对照；那条轨道关掉时排在最后。
  const gpuAfter = (visibleMods.find((m) => m.id === 'gpu') ?? visibleMods[visibleMods.length - 1])?.id;
  const chartLayoutRevision = visibleMods.map((m) => m.id).join('|');
  const canScroll = total > windowed.visible;
  const viewEnd = total === 0 ? 0 : Math.min(total - 1, windowed.start + windowed.visible - 1);

  if (suspended && !overview) return null;
  if (overview && rangeError && total > 0) return <div className="overview-retry" role="alert">
    暂时无法读取当前帧窗口。<button className="btn" onClick={()=>setRetry(i=>i+1)}>重试</button>
  </div>;
  if (overview) return <PerformanceOverview {...overview}
    frames={slice} start={sliceStart.current} count={total} windowStart={windowed.start} windowSize={windowed.visible}
    nodes={loadedUsable ? loaded.rows : []} nodesAt={loadedUsable ? loadedAt : undefined}
    nodesPending={!!getHierarchy && targetFrame >= 0 && !exactHierarchy}
    selected={detailIndex} onSelect={clampSeek} follow={windowed.follow}
    onFollow={() => apply(seekTo(windowed,total,total-1))}
    onScroll={start => apply({...setViewportStart(windowed,total,start), selected: start+Math.floor(windowed.visible/2)})}
    onAdvanced={() => {
      if (detailIndex >= 0) {
        setActive('cpu');
        setCpuTab('hierarchy');
      }
      overview.onAdvanced();
    }} />;

  return (
    <div className="profiler" data-testid="profiler-view">
      <ProfilerToolbar
        recording={recording}
        connected={connected}
        frame={picked}
        selectedIndex={total === 0 || windowed.selected < 0 ? -1 : windowed.selected}
        total={total}
        onClear={() => { setHeavyRange(null); setEnergyRange(null); onClear(); }}
        onPrev={() => apply(seekTo(windowed, total, windowed.selected - 1))}
        onNext={() => apply(seekTo(windowed, total, windowed.selected + 1))}
        onSeek={clampSeek}
        onCurrent={() => apply(goCurrent(windowed, total))}
        onToggleRecord={onToggleRecord}
        onPause={onPause}

        onImport={onImport}
        deepProfiling={deepProfiling}
        deepProfilerSupported={deepProfilerSupported}
        callStacks={callStacks}
        onDeepProfiling={onDeepProfiling}
        onCallStacks={onCallStacks}
      />
      <div
        className="sr-only"
        data-testid="profiler-viewport"
        data-start={windowed.start}
        data-visible={windowed.visible}
        data-selected={windowed.selected}
        data-follow={windowed.follow ? 'true' : 'false'}
      />
      <div className="profiler-modules" role="group" aria-label="Profiler 模块">
        {PROFILER_MODULES.map((m) => (
          <label key={m.id} className={`profiler-mod ${enabled.includes(m.id) ? 'is-on' : ''}`} data-testid={`profiler-module-${m.id}`}>
            <input
              type="checkbox"
              checked={enabled.includes(m.id)}
              onChange={() => toggle(m.id)}
              aria-label={m.label}
            />
            <span className="swatch" style={{ background: m.color }} />
            {m.label}
          </label>
        ))}
        {(energy || gpuCounters || (getScreenshots && setScreenCapture)) && <span className="track-sep" aria-hidden />}
        {energy && <span ref={setEnergyHost} className="track-slot" />}
        {gpuCounters && <span ref={setGpuHost} className="track-slot" />}
        {getScreenshots && setScreenCapture && <span ref={setScreenHost} className="track-slot" />}
        <span className="profiler-modules-tools">
          {!isWeb && <MemoryCaptureButton compact miniGame={miniGame} connected={connected} />}
          <PopoverButton label="CPU Usage 操作指南" title="CPU Usage 操作指南" className="btn ghost track-icon" align="end" width={300}
            trigger={<Keyboard size={16} aria-hidden />}>
            <div className="track-panel-head"><strong>CPU Usage 操作</strong></div>
            <dl className="track-guide">
              <dt>滚轮</dt><dd>上下滚动页面</dd>
              <dt>Ctrl + 滚轮</dt><dd>以鼠标位置缩放时间轴</dd>
              <dt>按住中键拖动</dt><dd>左右平移时间轴</dd>
              <dt>左键单击或拖动</dt><dd>选帧或连续查看帧</dd>
              <dt>Shift + 左键拖动</dt><dd>框选 Left Heavy 帧范围</dd>
              <dt>拖动 / 双击纵轴</dt><dd>调整上限 / 恢复自动比例</dd>
              <dt>Ctrl + F</dt><dd>在下方调用树里搜索函数</dd>
              <dt>Alt + 左键单击</dt><dd>展开或收起 Hierarchy 该行下的所有层级</dd>
              <dt>单击 / 拖动图例</dt><dd>切换分类 / 调整堆叠顺序</dd>
            </dl>
          </PopoverButton>
        </span>
      </div>
      {energy && <EnergyPanel chartHost={chartHost} controlHost={energyHost} api={energy} replay={replay} start={windowed.start} count={total ? windowed.visible : 0} selected={windowed.selected} range={energyRange ?? cpuRange} onSelect={clampSeek} onRange={r=>{setEnergyRange(r);setHeavyRange(r);setTimelineRange(r);}} onWheel={onWheelChart}
        follow={recording && windowed.follow} />}
      {gpuCounters && <GpuCounterPanel chartHost={gpuChartHost} controlHost={gpuHost} api={gpuCounters} replay={replay}
        start={windowed.start} count={total ? windowed.visible : 0} selected={windowed.selected} range={energyRange ?? cpuRange}
        onSelect={clampSeek} onRange={r=>{setEnergyRange(r);setHeavyRange(r);setTimelineRange(r);}} onWheel={onWheelChart}
        follow={recording && windowed.follow} />}
      {getScreenshots && setScreenCapture && (
        <ScreenFilmstrip replay={replay} view={screenView} onViewChange={setScreenView} controlHost={screenHost} miniGame={miniGame} wirelessAddress={wirelessAddress} fetchStrip={getScreenshots} setCapture={setScreenCapture} startWireless={startWireless} enableWireless={enableWireless} connected={connected}
          start={windowed.start} count={Math.min(windowed.visible, Math.max(0, total - windowed.start))}
          selected={windowed.selected} onSelect={clampSeek} follow={recording && windowed.follow} />
      )}
      <div
        ref={setChartHost}
        className="profiler-charts"
        data-testid="profiler-charts"
        title="滚轮上下滚动，Ctrl+滚轮缩放"
      >
        {visibleMods.map((m) => (<Fragment key={m.id}>
          <ProfilerChart
            module={m}
            frames={slice}
            selectedIndex={chartSelected}
            active={active === m.id}
            onSelectFrame={onSelectLocal}
            frameRange={m.id === 'cpu' && (energyRange || cpuRange) ? {
              start: (energyRange ?? cpuRange)!.start - sliceStart.current, end: (energyRange ?? cpuRange)!.end - sliceStart.current,
            } : undefined}
            onSelectRange={m.id === 'cpu' && getHeavyProfile ? (range) => {
              if (sliceStart.current !== windowed.start) return;
              setEnergyRange(null);
              setHeavyRange({ start: windowed.start + range.start, end: windowed.start + range.end });
              setCpuTab('left-heavy');
              apply(selectInView(windowed, total, range.start));
            } : undefined}
            onActivate={() => setActive(m.id)}
            pan={m.id === 'cpu' ? { start: windowed.start, visible: windowed.visible,
              move: (start) => apply(setViewportStart(windowed, total, start)),
            } : undefined}
            onWheel={onWheelChart}
            yAxisMax={m.id === 'cpu' || m.id === 'gpu' || m.id === 'rendering' ? yAxisMax[m.id] : undefined}
            onYAxisMaxChange={m.id === 'cpu' || m.id === 'gpu' || m.id === 'rendering'
              ? (max) => setYAxisMax((current) => ({ ...current, [m.id]: max }))
              : undefined}
            layoutRevision={chartLayoutRevision}
            fillAvailableHeight
          />
          {gpuCounters && m.id === gpuAfter && <div ref={setGpuChartHost} style={{ display: 'contents' }} />}
        </Fragment>))}
      </div>
      <div className="profiler-scroll-wrap">
        <input
          type="range"
          className="profiler-scroll"
          aria-label="时间轴滚动"
          min={0}
          max={canScroll ? maxStart(total, windowed.visible) : 0}
          value={windowed.start}
          disabled={!canScroll}
          onChange={(e) => apply(setViewportStart(windowed, total, Number.parseInt(e.target.value, 10)))}
        />
        <span className="mono dim profiler-scroll-meta" data-testid="profiler-range">
          {total === 0 ? '无帧' : `${windowed.start + 1}–${viewEnd + 1} · ${windowed.visible}帧`}
        </span>
      </div>
      <div className="profiler-detail-wrap" style={{ height: detailH }} data-testid="profiler-detail-wrap">
        <div
          className="profiler-resize"
          role="separator"
          aria-orientation="horizontal"
          aria-label="调整详情面板高度"
          data-testid="profiler-resize"
          onPointerDown={onResizePointerDown}
          onPointerMove={onResizePointerMove}
          onPointerUp={onResizePointerUp}
          onPointerCancel={onResizePointerUp}
        />
        <ProfilerDetail miniGame={miniGame} moduleId={active} frame={picked} hierarchy={hierarchy} callStacks={callStacks}
          onTimelineRange={syncTimelineRange}
          getHeavyProfile={getHeavyProfile} heavyRange={validHeavyRange} onHeavyRange={setHeavyRange}
          cpuTab={cpuTab} onCpuTabChange={setCpuTab} totalFrames={total}
          getTimeline={getTimeline} timelineSelection={windowed.selected} onTimelineSeek={clampSeek}
          timelineFallback={total > 0 ? pickedFrame : null} refreshTimeline={recording && total - windowed.selected <= 120}
          followTimeline={recording && windowed.follow} />
      </div>
    </div>
  );
}
