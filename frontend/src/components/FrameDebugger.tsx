import { RenderTree } from './RenderTree';
import { useEffect, useRef, useState } from 'react';

// Allow the native receiver's 60 s message budget plus time to encode the PNG.
const previewTimeoutMs = 65_000;
interface RenderEvent {name: string; kind: number}
const types = ['ClearNone','ClearColor','ClearDepth','ClearColorDepth','ClearStencil','ClearColorStencil','ClearDepthStencil','ClearAll','SetRenderTarget','ResolveRT','ResolveDepth','GrabIntoRT','StaticBatch','DynamicBatch','Mesh','DynamicGeometry','GLDraw','SkinOnGPU','DrawProcedural','DrawProceduralIndirect','DrawProceduralIndexed','DrawProceduralIndexedIndirect','ComputeDispatch','RayTracingDispatch','PluginEvent','InstancedMesh','BeginSubpass','SRPBatch','HierarchyLevelBreak','HybridBatch','ConfigureFoveatedRendering','ConfigureFragmentShadingRateImage'];
const eventType = (e:RenderEvent) => types[e.kind] ?? `类型 ${e.kind}`;
interface Detail {groups?:{name:string;rows:{name:string;value:string}[]|null}[]|null;parameterError?:string;limit:number;target:string;shader:string;originalShader:string;pass:string;lightMode:string;vertices:number;indices:number;instances:number;draws:number;targetWidth:number;targetHeight:number;output:string}
interface Props { readDetail?:(limit:number)=>Promise<Detail|null>; connected:boolean;capture:()=>Promise<RenderEvent[]>;setLimit:(limit:number)=>Promise<void>;release:()=>Promise<void> }
export function FrameDebugger({connected,capture,setLimit,release,readDetail}:Props) {
  const [items,setItems]=useState<RenderEvent[]>([]), [limit,showLimit]=useState(0);
  const [busy,setBusy]=useState(false), [error,setError]=useState(''), [filter,setFilter]=useState('');
  const live=useRef(false),held=useRef(false),locked=useRef(false);
  // Each capture owns its pending selection. Replies from an old capture cannot update a new one.
  const selection = useRef({ confirmed: 0, pending: 0, sending: false });
  useEffect(()=>{live.current=true;return ()=>{live.current=false;if(held.current){held.current=false;void release().catch(()=>{});}};},[release]);
  useEffect(()=>{if(!connected){held.current=false;setItems([]);showLimit(0);}},[connected]);
  async function run(action:()=>Promise<void>){if(locked.current)return;locked.current=true;setBusy(true);setError('');try{await action();}catch(e){if(live.current)setError(String(e));}finally{locked.current=false;if(live.current)setBusy(false);}}
  async function toggle(){await run(async()=>{if(held.current){await release();held.current=false;setItems([]);showLimit(0);return;}const events=await capture();if(!live.current){if(events.length)await release();return;}selection.current={confirmed:events.length,pending:0,sending:false};held.current=events.length>0;setItems(events);showLimit(events.length);if(!events.length)setError('当前帧没有渲染事件');});}
  async function select(n: number) {
    if (!held.current || locked.current || n < 1 || n > items.length) return;
    const state = selection.current;
    state.pending = n;
    showLimit(n);
    setError('');
    if (state.sending) return;
    state.sending = true;
    try {
      while (state.pending && live.current && held.current && !locked.current && selection.current === state) {
        const next = state.pending;
        state.pending = 0;
        try {
          await setLimit(next);
          state.confirmed = next;
        } catch (e) {
          if (!state.pending && live.current && held.current && !locked.current && selection.current === state) {
            showLimit(state.confirmed);
            setError(String(e));
          }
        }
      }
    } finally {
      state.sending = false;
    }
  }
  const [detail,setDetail]=useState<Detail|null>(null);
  const [previewStatus,setPreviewStatus]=useState('');
  useEffect(() => {
    setDetail(null);
    setPreviewStatus('等待 Player 返回所选事件…');
    if (!connected || !limit || !items.length || !readDetail) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const timeout = setTimeout(() => {
      active = false;
      clearTimeout(timer);
      setPreviewStatus('未收到该事件的预览，请检查连接或重新抓帧。');
    }, previewTimeoutMs);
    const load = async () => {
      try {
        const result = await readDetail(limit);
        if (!active) return;
        if (!result || result.limit !== limit) {
          timer = setTimeout(load, 150);
          return;
        }
        clearTimeout(timeout);
        setDetail(result);
        setPreviewStatus(result.output ? '' : '该事件没有输出纹理');
      } catch (e) {
        if (!active) return;
        clearTimeout(timeout);
        setPreviewStatus(String(e));
      }
    };
    timer = setTimeout(load, 60);
    return () => {
      active = false;
      clearTimeout(timer);
      clearTimeout(timeout);
    };
  }, [connected, items, limit, readDetail]);
  const selected=items[limit-1];
  return <section aria-label="Frame Debugger" className="fd-panel">
    <div className="fd-tools"><button className="btn" disabled={!connected||busy} onClick={toggle}>{items.length?'结束抓帧':busy?'正在抓帧…':'抓取渲染帧'}</button>
    {!!items.length && <><button className="btn" aria-label="上一个渲染事件" disabled={busy||limit<=1} onClick={()=>select(limit-1)}>◀</button><input type="range" aria-label="Draw Call Limit" min={1} max={items.length} value={limit} disabled={busy} onChange={e=>select(+e.target.value)}/><button className="btn" aria-label="下一个渲染事件" disabled={busy||limit>=items.length} onClick={()=>select(limit+1)}>▶</button><output>{limit} / {items.length}</output></>}
    </div>{!connected&&<p>请先在连接栏连接 Unity App 或开启小游戏监听。</p>}{error&&<p role="alert">{error}</p>}
    {selected&&<div className="fd-body"><div><input aria-label="查找渲染事件" placeholder="按名称或类型查找事件" value={filter} onChange={e=>setFilter(e.target.value)}/><RenderTree items={items} limit={limit} filter={filter} typeName={eventType} select={select}/></div>
      <section className="fd-inspector"><h3>Event #{limit}</h3><p>{eventType(selected)} · {selected.name}</p>
        <details open><summary>Output · 渲染输出</summary>{detail?.limit===limit && detail.output ? <img className="fd-preview" alt={`事件 ${limit} 渲染输出`} src={detail.output}/> : <p role="status">{previewStatus}</p>}</details>
        {detail?.limit===limit && <details open><summary>Details · 渲染详情</summary><dl>{Object.entries({'Render Target':detail.target,'目标尺寸':`${detail.targetWidth} × ${detail.targetHeight}`,'Shader':detail.shader,'Original Shader':detail.originalShader,'Pass':detail.pass,'LightMode':detail.lightMode,'Vertices':detail.vertices,'Indices':detail.indices,'Instances':detail.instances,'Draw Calls':detail.draws}).filter(([,value])=>value!=='').map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl></details>}
        {detail?.limit===limit && detail.groups?.map(group=><details key={group.name} open={group.name==='Render State'}><summary>{group.name} ({group.rows?.length ?? 0})</summary><dl>{group.rows?.map((row,index)=><div key={index}><dt>{row.name}</dt><dd>{row.value}</dd></div>)}</dl></details>)}
        {detail?.limit===limit && detail.parameterError && <p role="status">{detail.parameterError}</p>}
      </section></div>}
  </section>;
}
