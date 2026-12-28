import { useMemo, useState, useEffect, useId, type CSSProperties, type PointerEvent } from 'react';
import { Activity, ChevronLeft, ChevronRight, ChevronsRight, FolderOpen, Search, Smartphone, ChartNoAxesCombined, ListTree } from 'lucide-react';
import type { FrameData, SampleNode } from '../types';
import { hotFunctions, metrics, overviewStats } from '../lib/overview';

export interface OverviewActions {
  /** 省略时只能打开录制，不能连接设备。 */
  onConnect?: () => void;
  onExample: () => void;
  onAdvanced: () => void;
  onImport: () => void;
  busy: boolean;
  replay: boolean;
  connected: boolean;
}
interface Props extends OverviewActions {
  frames: FrameData[];
  start: number;
  count: number;
  selected: number;
  nodes: SampleNode[];
  /** nodes 所属帧在当前缓冲中的位置，缺省表示就是选中帧。 */
  nodesAt?: number;
  /** 选中帧的调用树仍在读取，nodes 可能是上一帧的结果。 */
  nodesPending?: boolean;
  /** 视口起点和窗口容量，与 count 同步更新；frames 是异步读取的，可能比它们晚一次刷新。 */
  windowStart?: number;
  windowSize?: number;
  onSelect: (position: number) => void;
  onFollow: () => void;
  onScroll: (offset: number) => void;
  follow: boolean;
}
const fmt = (v: number | null, places = 1) => v === null ? '—' : v.toFixed(places);
const formatIndex = (n:number) => (n+1).toLocaleString('en-US');
/** 1、2、5 × 10^n 中不小于 raw 的最小整数步长。 */
function tickStep(raw: number) {
  const unit = 10 ** Math.floor(Math.log10(Math.max(1, raw)));
  return ([1, 2, 5, 10].find(k => k * unit >= raw) ?? 10) * unit;
}
const dots = ['#1ab588','#3688ff','#8362dc','#efa339','#08a6be','#ee6972'];

function Welcome({onConnect, onExample, onImport, onAdvanced, busy, replay, connected}: OverviewActions) {
  return <section className="welcome">
    <div className="welcome-icon"><Activity size={51} strokeWidth={2.1}/></div>
    <h1>{replay ? '这份录制没有性能帧' : connected ? '等待性能帧' : '开始性能分析'}</h1>
    <p>{replay ? '可在内存、功耗或多轨页面查看其他采集内容。' : connected ? '请保持游戏在前台并确认录制已开启。' : onConnect ? '连接 Unity 2022 Player，或打开已保存的录制。' : '打开或拖入 .upac 录制。文件只在浏览器中解析，不会上传。'}</p>
    <div className="welcome-actions">
      {replay || connected ? <button className="btn primary" onClick={onAdvanced}><ListTree size={17}/>多轨分析</button>
        : onConnect && <button className="btn primary" onClick={onConnect}><Smartphone size={17}/>连接设备</button>}
      <button className={onConnect || replay || connected ? 'btn' : 'btn primary'} onClick={onImport} disabled={busy}><FolderOpen size={17}/>打开录制</button>
    </div>
    {!replay && !connected && <button className="example-link" onClick={onExample} disabled={busy}>
      <ChartNoAxesCombined size={16}/>查看示例录制
    </button>}
  </section>;
}

function Hotspots({nodes,query,sort,frame,pending}:{nodes:SampleNode[];query:string;sort:'selfMs'|'totalMs';frame?:FrameData;pending?:boolean}) {
  const rows = useMemo(() => {
    const filter = query.trim().toLowerCase();
    return hotFunctions(nodes).filter(row => row.name.toLowerCase().includes(filter)).sort((a,b)=>b[sort]-a[sort]);
  },[nodes,query,sort]);
  const [limit,setLimit] = useState(80);
  useEffect(()=>setLimit(80),[query,sort]);
  const base = frame?.cpuTimeMs || 0;
  return <div className="hot-scroll">
    <table className="hot-table"><thead><tr>
      <th>函数名称</th><th>{sort==='selfMs'?'自身':'总耗时'}占比</th><th>总耗时</th><th>自身耗时</th><th>调用次数</th><th>GC 分配</th>
    </tr></thead><tbody>
      {rows.slice(0,limit).map((row,k)=>{
        const pct = base>0 ? row[sort]/base*100 : null;
        return <tr key={JSON.stringify([row.category,row.name])}>
          <td title={row.name}><i style={{background:dots[k%dots.length]}}/>{row.name}</td>
          <td><div className="bar-cell"><span><i style={{width:Math.min(100,pct??0)+'%'}}/></span>{fmt(pct)}{pct!=null?'%':''}</div></td>
          <td>{fmt(row.totalMs,2)} ms</td><td>{fmt(row.selfMs,2)} ms</td><td>{row.calls.toLocaleString()}</td>
          <td>{row.gcAllocKB>0?fmt(row.gcAllocKB,2)+' KB':'0 B'}</td>
        </tr>;
      })}
    </tbody></table>
    {!rows.length && <p className="overview-note">{query?'没有匹配的函数':pending?'正在读取调用数据…':'当前帧没有主线程调用数据'}</p>}
    {limit<rows.length && <button className="btn" onClick={()=>setLimit(v=>v+100)}>查看更多（共 {rows.length} 项）</button>}
  </div>;
}

export function PerformanceOverview(props: Props) {
  const {frames,start,count,selected,nodes,onSelect,onScroll,onFollow,follow} = props;
  const [metric,setMetric] = useState(0);
  const [target,setTarget] = useState(60);
  const [sort,setSort] = useState<'totalMs'|'selfMs'>('selfMs');
  const [query,setQuery] = useState('');
  const [draft, setDraft] = useState<string>();
  const [hover,setHover] = useState<number>();
  const id = useId().replace(/:/g,'');
  const data = useMemo(()=>overviewStats(frames,metric,target),[frames,metric,target]);
  const series = metrics[metric];
  const last = frames.length - 1;
  const x = (k:number) => last>0 ? 100*k/last : 50;
  const y = (v:number) => 100*(1-v/data.top);
  const paths = useMemo(()=>{
    const groups: {start:number;end:number;path:string}[] = [];
    let prev = false;
    data.samples.forEach((v,j)=>{
      if (v===null){prev=false;return;}
      const p = x(j).toFixed(3)+','+y(v).toFixed(3);
      if (!prev) groups.push({start:j,end:j,path:'M'+p});
      else {
        const g = groups[groups.length-1];
        const dx=(x(j)-x(j-1))*.34;
        g.path+=`C${x(j-1)+dx},${y(data.samples[j-1]!)} ${x(j)-dx},${y(v)} ${p}`;
        g.end=j;
      }
      prev=true;
    });
    return groups;
  },[data]);
  if (!count) return <Welcome {...props}/>;
  if (!frames.length) return <div className="overview-note">正在读取性能帧…</div>;
  const active = selected>=0 ? selected : start+last;
  const live = props.connected && !props.replay;
  // 跟随时帧窗口可能比状态晚一次刷新，游标先停在已读取的最后一帧。
  const cursor = hover ?? (follow ? Math.min(active-start, last) : active-start);
  const hotAt = nodes.length && props.nodesAt !== undefined ? props.nodesAt : active;
  const frame = frames[cursor];
  const val = data.samples[cursor];
  function point(e:PointerEvent<HTMLDivElement>) {
    const b=e.currentTarget.getBoundingClientRect();
    return Math.max(0,Math.min(last,Math.round((e.clientX-b.left)/b.width*last)));
  }
  // 刻度落在固定的整数帧号上，窗口滚动时随曲线一起平移，不会每次刷新整排数字都变。
  const step = tickStep(Math.max(1,last)/8);
  const tickFrames: number[] = [];
  for (let n=Math.ceil((start+1)/step)*step; n<=start+frames.length; n+=step) tickFrames.push(n);
  // 拖动条只用与 count 同步的视口数值：录制未满一个窗口时不出现，跟随时滑块固定在最右侧。
  const panMax = count - (props.windowSize ?? frames.length);
  const panStart = Math.min(props.windowStart ?? start, panMax);
  const facts=[
    ['最低帧率',fmt(data.low),'FPS'],['平均帧耗时',fmt(data.mean,2),'ms'],
    ['P95 帧耗时',fmt(data.p95,2),'ms'],['超预算帧占比',fmt(data.slow),'%'],
  ];
  return <section aria-label="性能概览" className="overview" style={{'--series':series.color} as CSSProperties}>
    <div className="overview-head">
      <div><h1>{series.label}</h1>
        <div className="ov-figure">{fmt(data.average,metric===1||metric===2?2:1)}<small>{series.unit}</small>
          {metric===0 && data.fps!==null && <span className={data.meetsTarget?'is-ok':'is-low'}>{data.meetsTarget?'达到目标':'低于目标'}</span>}
        </div>
      </div>
      <div className="ov-options">
        <div className="switcher" role="group" aria-label="图表指标">{metrics.map((m,k)=>
          <button key={m.name} aria-pressed={metric===k} onClick={()=>setMetric(k)}>{m.name}</button>)}</div>
        <div className="ov-legend"><i/>{series.unit}<span>当前窗口 · {frames.length} 帧</span>
          <select aria-label="目标帧率" value={target} onChange={e=>setTarget(+e.target.value)}>
            {[30,60,90,120].map(n=><option key={n} value={n}>目标 {n} FPS</option>)}
          </select>
        </div>
      </div>
    </div>
    <div className="ov-plot" role="slider" aria-label="选择性能帧" aria-valuemin={1} aria-valuemax={count} aria-valuenow={active+1} tabIndex={0}
      onPointerDown={e=>{e.currentTarget.setPointerCapture?.(e.pointerId);onSelect(start+point(e));}}
      onPointerMove={e=>{setHover(point(e));if(e.buttons===1)onSelect(start+point(e));}} onPointerLeave={()=>setHover(undefined)}
      onKeyDown={e=>{
        if(['ArrowLeft','ArrowRight'].includes(e.key)){e.stopPropagation();e.preventDefault();onSelect(active+(e.key==='ArrowRight'?1:-1));}
        else if(e.key==='End'){e.preventDefault();onFollow();}
        else if(e.key==='Home'){e.preventDefault();onSelect(0);}
      }}>
      {[0,1,2,3].map(j=><div key={j} className="ov-grid" style={{bottom:j*100/3+'%'}}><span>{+(data.top*j/3).toFixed(2)}</span></div>)}
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden>
        <defs><linearGradient id={id} x1="0" x2="0" y1="0" y2="1"><stop stopColor={series.color} stopOpacity=".32"/><stop offset="1" stopColor={series.color} stopOpacity=".025"/></linearGradient></defs>
        {paths.map(g=><g key={g.start}><path fill={`url(#${id})`} d={g.path+`L${x(g.end)},100H${x(g.start)}Z`}/>
          <path d={g.path+(g.start===g.end?'l0.01,0':'')} stroke={series.color} strokeLinecap="round" strokeWidth="2.3" vectorEffect="non-scaling-stroke" fill="none"/></g>)}
      </svg>
      {!paths.length && <span className="no-counter">当前窗口没有{series.name}数据</span>}
      {tickFrames.map(n=><span className="x-label" key={n} style={{left:x(n-1-start)+'%'}}>{n}</span>)}
      {frame && <div className="ov-cursor" style={{left:x(cursor)+'%'}}>
        {val!=null && <i style={{top:y(val)+'%'}}/>}
        <div className={'ov-tip'+(x(cursor)>76?' left':'')}>
          <b>第 {formatIndex(start+cursor)} 帧</b>
          <div><span>{series.name}</span><strong>{fmt(val,metric===0?1:2)} {series.unit}</strong></div>
          <div><span>帧耗时</span><strong>{frame.fps>0?fmt(1000/frame.fps,2):'—'} ms</strong></div>
        </div>
      </div>}
    </div>
    {panMax>0
      ? <input className="ov-pan" aria-label="移动帧窗口" type="range" max={panMax} value={panStart} onChange={e=>onScroll(+e.target.value)}/>
      : <div className="ov-pan" aria-hidden style={{visibility:'hidden'}}/>}
    <div className="ov-stats">
      <div><div className="ov-frame-head"><span>当前帧</span>
        <button className="ov-live" aria-label="跟随最新帧" aria-pressed={follow} onClick={onFollow}
          title={live ? (follow ? '正在跟随实时帧' : '回到实时帧并持续跟随（End）') : '跳到最新帧（End）'}>
          {live ? <i/> : <ChevronsRight size={14}/>}{live ? (follow ? '实时' : '回到实时') : '最新帧'}
        </button>
      </div><div className="ov-step">
        <button aria-label="上一帧" disabled={active===0} onClick={()=>onSelect(active-1)}><ChevronLeft size={15}/></button>
        <input aria-label="当前帧" inputMode="numeric" value={draft ?? String(active+1)}
          onFocus={e=>{setDraft(e.currentTarget.value);e.currentTarget.select();}}
          onChange={e=>setDraft(e.currentTarget.value)}
          onBlur={e=>{
            const n=Number(e.target.value);
            if (draft!==undefined && Number.isInteger(n) && n>=1 && n<=count) onSelect(n-1);
            setDraft(undefined);
          }} onKeyDown={e=>{if(e.key==='Enter')e.currentTarget.blur();}}/>
        <button aria-label="下一帧" disabled={active===count-1} onClick={()=>onSelect(active+1)}><ChevronRight size={15}/></button>
      </div></div>
      {facts.map(([label,v,u])=><div key={label}><span>{label}</span><b>{v}<small>{u}</small></b></div>)}
    </div>
    <div className="ov-hot-head"><h2>热点函数</h2><span>主线程 · 第 {formatIndex(hotAt)} 帧</span>
      <button className="detail-link" onClick={props.onAdvanced}>查看多轨与调用树 <ChevronRight size={14}/></button>
      <div className="switcher">{(['selfMs','totalMs'] as const).map(k=>
        <button key={k} aria-pressed={sort===k} onClick={()=>setSort(k)}>{k==='selfMs'?'自身耗时':'总耗时'}</button>)}</div>
      <label><Search size={15}/><input type="search" value={query} aria-label="筛选函数" placeholder="筛选函数" onChange={e=>setQuery(e.target.value)}/></label>
    </div>
    <Hotspots nodes={nodes} frame={frames[hotAt-start]} pending={props.nodesPending} query={query} sort={sort}/>
  </section>;
}
