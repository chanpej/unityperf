import { useEffect, useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { ArrowLeft, ChevronDown, ChevronLeft, ChevronRight, Copy, ExternalLink, Loader2, Search } from 'lucide-react';
import {
  CloseRenderDocReplay, CopyRenderDocFiles, OpenRenderDoc, OpenRenderDocReplay, ReadRenderDocEvent,
} from '../../bindings/unityperf/services/perfservice';
import type { RenderDocAction, RenderDocEvent, RenderDocIndex } from '../../bindings/unityperf/services/models';
import { fileBaseName } from '../lib/importProgress';
import { formatErrorMessage } from '../lib/userCancel';
import './RenderDocViewer.css';
import { RenderDocStudio } from './RenderDocStudio';
import { NativeRenderDocAnalysis, NativeRenderDocTabs, type NativeTab } from './NativeRenderDocAnalysis';
import { PixelHistory } from './PixelHistory';
import { ShaderDebug } from './ShaderDebug';
import { GPUCounters } from './GPUCounters';

interface Props {tool: string; path: string; onBack: () => void; initialAdvanced?: boolean}
interface Selection {eventId: number; textureId: string}
const kindNames: Record<string, string> = {
  draw: '绘制', dispatch: '计算调度', clear: '清除', copy: '复制',
  resolve: '解析', present: '呈现', marker: '标记', other: '其他',
};

export function RenderDocViewer(props: Props) {
  return <Viewer key={props.path} {...props}/>;
}

function Viewer({tool, path, onBack, initialAdvanced}: Props) {
  const builtin = tool === 'builtin';
  const [advanced, setAdvanced] = useState(builtin && !!initialAdvanced);
  const [studio, setStudio] = useState(false);
  const [resume, setResume] = useState(0);
  const currentEvent = useRef(0);
  const [index, setIndex] = useState<RenderDocIndex>();
  const [attempt, setAttempt] = useState(0);
  const [failure, setFailure] = useState('');
  const [working, setWorking] = useState(false);
  const [notice, setNotice] = useState<{error?: boolean; text: string}>();

  useEffect(() => {
    if (studio) return;
    let disposed = false;
    let session = '';
    const close = () => { void CloseRenderDocReplay(session).catch(() => {}); };
    setFailure('');
    setIndex(undefined);
    // The first StrictMode mount is disposed before the native process starts.
    queueMicrotask(async () => {
      if (disposed) return;
      try {
        const result = await OpenRenderDocReplay(tool, path);
        session = result.session;
        if (disposed) close();
        else setIndex(result);
      } catch (error) {
        if (!disposed) setFailure(formatErrorMessage(error) || '无法加载抓帧文件。');
      }
    });
    return () => { disposed = true; if (session) close(); };
  }, [tool, path, attempt, studio]);

  useEffect(() => {
    if (!notice || notice.error) return;
    const timer = window.setTimeout(() => setNotice(undefined), 4500);
    return () => window.clearTimeout(timer);
  }, [notice]);

  async function fileAction(copy: boolean) {
    setNotice(undefined);
    setWorking(true);
    try {
      if (copy) {
        await CopyRenderDocFiles([path]);
        setNotice({text: '原文件已复制，按 Ctrl+V 粘贴。'});
      } else if (!builtin) await OpenRenderDoc(tool, path);
    } catch (error) { setNotice({error: true, text: formatErrorMessage(error)}); }
    finally { setWorking(false); }
  }

  if (studio && !builtin) return <RenderDocStudio tool={tool} path={path} eventId={currentEvent.current} onBack={id=>{
    setIndex(undefined); setResume(id); setStudio(false);
  }}/>;
  return <section className="rdv" aria-label="RenderDoc 查看器">
    <div className="rdv-toolbar">
      <button className="btn" onClick={onBack}><ArrowLeft size={15} aria-hidden/>返回</button>
      <strong title={path}>{fileBaseName(path)}</strong>
      {index && <span title={'RenderDoc ' + index.version}>{index.api}{index.frame !== 0xffffffff && ' · 帧 #' + index.frame}</span>}
      <button className="btn primary" disabled={!tool || working} onClick={()=>builtin ? setAdvanced(!advanced) : setStudio(true)}>
        {advanced ? '快速查看' : '高级分析'}
      </button>
      <button className="btn" disabled={working} onClick={() => fileAction(true)}><Copy size={14} aria-hidden/>复制原文件</button>
      {!builtin && <button className="btn" disabled={working || !tool} onClick={() => fileAction(false)}><ExternalLink size={14} aria-hidden/>外部打开</button>}
    </div>
    {notice && <div className="rdv-notice" role={notice.error ? 'alert' : 'status'}>{notice.text}</div>}
    {index?.actions?.length ? <Replay key={index.session} index={index} actions={index.actions} advanced={advanced} resume={resume} onEvent={id=>{currentEvent.current=id;}}/>
      : <div className="rdv-empty">
        {failure ? <><strong>无法回放此文件</strong><p role="alert">{failure}</p>
          <button className="btn" onClick={() => setAttempt(n => n + 1)}>重试</button></>
          : index ? <p role="status">此文件没有可回放的渲染事件。</p>
          : <><Loader2 className="progress-popup-spin" size={24} aria-hidden/><p role="status">正在加载渲染事件和纹理…</p></>}
      </div>}
  </section>;
}

// A replay controller is stateful. Allow a single read in flight, keeping only
// the newest pending request when the user steps through many events.
function useEvent(session: string, selection: Selection) {
  const queue = useRef<{pending?: Selection; running: boolean; active: boolean}>({running: false, active: false});
  const [result, setResult] = useState<{key: Selection; data?: RenderDocEvent; error?: string}>();
  useEffect(() => {
    const state = queue.current;
    state.active = true;
    state.pending = selection;
    queueMicrotask(async () => {
      if (state.running || !state.active) return;
      state.running = true;
      while (state.active && state.pending) {
        const key = state.pending;
        state.pending = undefined;
        try {
          const data = await ReadRenderDocEvent(session, key.eventId, key.textureId);
          if (data.eventId !== key.eventId || (key.textureId && key.textureId !== data.textureId)) {
            throw new Error('收到的渲染输出与选择不符，请重试。');
          }
          if (state.active && !state.pending) setResult({key, data});
        } catch (reason) {
          if (state.active && !state.pending) setResult({key, error: formatErrorMessage(reason)});
        }
      }
      state.running = false;
    });
    return () => { state.active = false; state.pending = undefined; };
  }, [session, selection]);
  return result?.key === selection ? result : undefined;
}

function Replay({index, actions, advanced, resume, onEvent}: {
  index: RenderDocIndex; actions: RenderDocAction[]; advanced: boolean; resume: number; onEvent: (eventId: number) => void;
}) {
  const [selection, select] = useState<Selection>(() => ({
    eventId: (actions.find(item => item.eventId === resume) ?? actions.find(item => item.eventId === index.defaultEvent) ?? actions[0]).eventId, textureId: '',
  }));
  useEffect(()=>{onEvent(selection.eventId);},[selection.eventId,onEvent]);
  const [tab, setTab] = useState<NativeTab>(()=>actions.some(a=>a.kind==='dispatch' && a.eventId===selection.eventId) &&
    !index.textures?.length ? 'Shader 调试' : '纹理');
  const [point,setPoint]=useState<{id:string;x:number;y:number}>();
  const [countersOpened,setCountersOpened]=useState(false);
  const [debugPoint,setDebugPoint]=useState<{eventId:number;x:number;y:number}>();
  const [zoom, setZoom] = useState(0);
  useEffect(() => { if (!advanced && zoom > 1) setZoom(1); }, [advanced, zoom]);
  const [preview, setPreview] = useState<{key: Selection; width: number; height: number}>();
  const result = useEvent(index.session, selection);
  const detail = result?.data;
  const textures = useMemo(() => new Map((index.textures ?? []).map(t => [t.id, t])), [index.textures]);
  const texture = textures.get(detail?.textureId ?? selection.textureId);
  const scaled = texture && preview?.key === selection && (texture.width !== preview.width || texture.height !== preview.height);
  const action = actions.find(item => item.eventId === selection.eventId)!;
  const outputs = detail?.outputs ?? [];
  const otherTextures = useMemo(() => (index.textures ?? []).filter(t => !outputs.includes(t.id))
    .map(t => <option key={t.id} value={t.id}>{t.name} · {t.width} × {t.height}</option>), [index.textures, detail?.outputs]);
  const textureView = !advanced || tab === '纹理';
  const showSidebar = textureView || (advanced && tab === '网格');
  const pixel=texture && point?.id===texture.id ? point : undefined;
  const setPixel=(p:{x:number;y:number})=>{
    if(texture) setPoint({id:texture.id,x:p.x,y:p.y});
    setDebugPoint(undefined);
  };
  const jump=(eventId:number,next:NativeTab)=>{
    if(!actions.some(a=>a.eventId===eventId)) return;
    if(next==='Shader 调试' && pixel) setDebugPoint({eventId,x:pixel.x,y:pixel.y});
    if(selection.eventId!==eventId) select({eventId,textureId:''});
    setTab(next);
  };
  const pixelView=advanced && tab==='像素历史';
  const shaderView=advanced && tab==='Shader 调试';
  const counterView=advanced && tab==='GPU 计数器';
  return <div className="rdv-grid" data-advanced={advanced}>
    <Events actions={actions} selected={action} onSelect={eventId => select({eventId, textureId: ''})}/>
    {advanced && <NativeRenderDocTabs tab={tab} onChange={value=>{
      if(value==='GPU 计数器') setCountersOpened(true);
      setTab(value);
    }}/>}
    {pixelView && <section className="rdn-body" role="tabpanel" aria-label={tab}>
      {!result ? <div className="rdv-empty" role="status">正在获取纹理…</div> : <PixelHistory session={index.session} action={action} preferObserved={index.api==='OpenGLES'}
        pixel={pixel} texture={texture} onPixel={setPixel} onEvent={id=>jump(id,'纹理')} onDebug={id=>jump(id,'Shader 调试')}/>}
    </section>}
    {shaderView && <section className="rdn-body" role="tabpanel" aria-label={tab}>
      <ShaderDebug session={index.session} action={action} pixel={debugPoint?.eventId===action.eventId ? debugPoint : pixel ??
        (texture ? {x:Math.floor(texture.width/2),y:Math.floor(texture.height/2)} : undefined)}/>
    </section>}
    {countersOpened && <section hidden={!counterView} className="rdn-body" role="tabpanel" aria-label="GPU 计数器">
      <GPUCounters session={index.session} action={action} onEvent={id=>jump(id,'纹理')}/>
    </section>}
    {!textureView && !pixelView && !shaderView && !counterView && <NativeRenderDocAnalysis tab={tab} index={index} selected={action} detail={detail}
      error={result?.error} retry={() => select({...selection})} kindNames={kindNames}
      onEvent={eventId => select({eventId, textureId: ''})}
      onTexture={textureId => {select({eventId: selection.eventId, textureId}); setTab('纹理');}}/>}
    {textureView && <section className="rdv-preview" aria-label="纹理预览">
      <div className="rdv-textures">
        <select aria-label="预览纹理" value={selection.textureId}
          onChange={e => select({eventId: selection.eventId, textureId: e.target.value})}>
          <option value="">自动 · 当前渲染输出</option>
          {!!outputs.length && <optgroup label="当前输出">{outputs.map((id, i) =>
            <option key={id} value={id}>{i + 1} · {textures.get(id)?.name || id}</option>)}</optgroup>}
          {otherTextures.length > 0 && <optgroup label="全部纹理">{otherTextures}</optgroup>}
        </select>
        <div className="switcher" role="group" aria-label="预览比例">
          <button aria-pressed={!zoom} onClick={() => setZoom(0)}>适配</button>
          <button aria-pressed={zoom===1} onClick={() => setZoom(1)} title="按预览图实际像素显示">1:1</button>
          {advanced && [2,4,8].map(n=><button key={n} aria-pressed={zoom===n} onClick={()=>setZoom(n)}>{n}×</button>)}
        </div>
      </div>
      <div className="rdv-image" data-original={zoom > 0} aria-busy={!result}>
        {detail?.image ? <img key={selection.eventId + '/' + detail.textureId} src={detail.image}
          title={advanced?'点击选择像素，查看写入历史':undefined}
          onClick={e=>{
            if(!advanced || !texture) return;
            const img=e.currentTarget, box=img.getBoundingClientRect();
            if(!img.naturalWidth || !img.naturalHeight || !box.width || !box.height)return;
            const scale=Math.min(box.width/img.naturalWidth,box.height/img.naturalHeight);
            const w=img.naturalWidth*scale,h=img.naturalHeight*scale;
            const u=(e.clientX-box.left-(box.width-w)/2)/w, v=(e.clientY-box.top-(box.height-h)/2)/h;
            if(u<0 || v<0 || u>=1 || v>=1)return;
            setPixel({x:Math.floor(u*texture.width),y:Math.floor(v*texture.height)});
            setTab('像素历史');
          }}
          style={zoom > 1 && preview?.key === selection ? {width: preview.width * zoom, height: preview.height * zoom, imageRendering: 'pixelated'} : undefined}
          onLoad={e => setPreview({key: selection, width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight})}
          alt={'事件 ' + action.eventId + ' · ' + (texture?.name || '渲染输出')} draggable={false}/>
          : <div className="rdv-empty">
            {result?.error ? <><p role="alert">{result.error}</p><button className="btn" onClick={() => select({...selection})}>重试</button></>
              : <p role="status">{result ? detail?.message || '此事件没有可预览的输出。' : '正在回放事件…'}</p>}
          </div>}
      </div>
      {advanced && detail?.image && texture && <div className="rdv-pixel">
        <span>{pixel ? '已选像素 ('+pixel.x+', '+pixel.y+')' : '点击图像选择像素'}</span>
        <button className="detail-link" onClick={()=>setTab('像素历史')}>查看像素历史</button>
      </div>}
      <div className="rdv-meta">
        <strong title={texture?.name || action.name}>{texture?.name || action.name}</strong>
        {scaled && <span>预览 {preview.width} × {preview.height}</span>}
        {texture && <span>{texture.width} × {texture.height} · {texture.format}</span>}
      </div>
    </section>}
    {showSidebar && <aside className="rdv-details" aria-label="管线属性">
      <div className="rdv-heading"><h2>管线属性</h2><span>事件 #{action.eventId}</span></div>
      <div className="rdv-properties">
        <strong>{action.name}</strong>
        <p>{kindNames[action.kind] || action.kind}{action.instances > 0 && ' · ' + action.instances + ' 实例'}</p>
        {detail?.image && detail.message && <p role="status">{detail.message}</p>}
        {detail?.groups?.map((group, i) => <details key={i + group.name} open>
          <summary>{group.name}</summary>
          <dl>{group.rows?.map((row, j) => <div key={j}><dt>{row.name}</dt><dd>{row.value}</dd></div>)}</dl>
        </details>)}
        {detail && !detail.groups?.length && <p>没有可用的管线属性。</p>}
      </div>
    </aside>}
  </div>;
}

function Events({actions, selected, onSelect}: {
  actions: RenderDocAction[]; selected: RenderDocAction; onSelect: (id: number) => void;
}) {
  const viewport = useRef<HTMLDivElement>(null);
  const [filter, setFilter] = useState('');
  const [folded, setFolded] = useState<Set<number>>(new Set());
  const query = filter.trim().toLowerCase();
  const visible = useMemo(() => {
    const entries: {action: RenderDocAction; branch: boolean}[] = [];
    let hiddenBelow = Infinity;
    actions.forEach((action, i) => {
      if (query) {
        if (!('#' + action.eventId + ' ' + action.name + ' ' + action.kind + ' ' + (kindNames[action.kind] || '')).toLowerCase().includes(query)) return;
      } else {
        if (action.depth > hiddenBelow) return;
        hiddenBelow = folded.has(action.eventId) ? action.depth : Infinity;
      }
      entries.push({action, branch: !query && actions[i + 1]?.depth > action.depth});
    });
    return entries;
  }, [actions, query, folded]);
  const cursor = visible.findIndex(item => item.action === selected);
  const list = useVirtualizer({count: visible.length, getScrollElement: () => viewport.current,
    estimateSize: () => 28, overscan: 10});
  useEffect(() => {
    if (visible.length) list.scrollToIndex(Math.max(0, cursor), {align: cursor < 0 ? 'start' : 'auto'});
  }, [cursor, list, visible]);
  function step(direction: number) {
    const entry = visible[cursor + direction];
    if (entry) onSelect(entry.action.eventId);
  }
  return <section className="rdv-events" aria-label="事件列表">
    <div className="rdv-heading">
      <h2>事件</h2><span>{visible.length}</span>
      <button className="tool-icon" aria-label="上一个事件" disabled={cursor <= 0} onClick={() => step(-1)}><ChevronLeft size={16}/></button>
      <button className="tool-icon" aria-label="下一个事件" disabled={cursor + 1 >= visible.length} onClick={() => step(1)}><ChevronRight size={16}/></button>
    </div>
    <label className="rdv-filter">
      <Search size={14} aria-hidden/>
      <input type="search" placeholder="搜索事件名、类型或编号" aria-label="筛选事件" value={filter} onChange={e => setFilter(e.target.value)}/>
    </label>
    <div ref={viewport} className="rdv-scroll" role="tree" aria-label="渲染事件树" tabIndex={0}
      onKeyDown={e => {
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {e.preventDefault(); step(e.key === 'ArrowDown' ? 1 : -1);}
      }}>
      {!visible.length && <p>没有匹配的事件</p>}
      <div style={{height: list.getTotalSize(), position: 'relative'}}>
        {list.getVirtualItems().map(row => {
          const {action, branch} = visible[row.index];
          const collapsed = folded.has(action.eventId);
          return <div key={row.key} className="rdv-row" role="treeitem" aria-level={query ? 1 : action.depth + 1}
            aria-selected={action === selected} aria-expanded={branch ? !collapsed : undefined}
            style={{transform: 'translateY(' + row.start + 'px)', height: row.size}}>
            <span>{action.eventId}</span>
            <div style={{paddingLeft: query ? 0 : Math.min(action.depth, 7) * 11}}>
              {branch && <button aria-label={(collapsed ? '展开 ' : '折叠 ') + action.name} onClick={() => {
                const next = new Set(folded);
                if (collapsed) next.delete(action.eventId);
                else next.add(action.eventId);
                setFolded(next);
              }}>{collapsed ? <ChevronRight size={13}/> : <ChevronDown size={13}/>}</button>}
              <button aria-label={'#' + action.eventId + ' ' + action.name} title={action.kind + ' · ' + action.name}
                onClick={() => onSelect(action.eventId)}>{action.name}</button>
            </div>
          </div>;
        })}
      </div>
    </div>
  </section>;
}
