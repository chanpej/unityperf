import { useMemo, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import type { RenderDocAction, RenderDocEvent, RenderDocIndex, RenderDocProperty } from '../../bindings/unityperf/services/models';
import { NativeRenderDocMesh } from './NativeRenderDocMesh';
import './NativeRenderDocAnalysis.css';

const tabs = ['事件', '纹理', '像素历史', '网格', '管线', 'Shader 调试', '资源', 'API 调用', 'GPU 计数器', '统计'] as const;
export type NativeTab = typeof tabs[number];
export function NativeRenderDocTabs({tab, onChange}: {tab: NativeTab; onChange: (value: NativeTab) => void}) {
  return <div className="rdn-tabs" role="tablist" aria-label="高级分析">
    {tabs.map(name => <button key={name} role="tab" aria-selected={tab === name} onClick={() => onChange(name)}>{name}</button>)}
  </div>;
}

interface AnalysisEvent extends RenderDocEvent {
  apiEvents?: RenderDocProperty[] | null;
  shaders?: RenderDocProperty[] | null;
}

interface Props {
  tab: NativeTab;
  index: RenderDocIndex;
  selected: RenderDocAction;
  detail?: AnalysisEvent;
  error?: string;
  retry: () => void;
  kindNames: Record<string, string>;
  onEvent: (id: number) => void;
  onTexture: (id: string) => void;
}

export function NativeRenderDocAnalysis(props: Props) {
  const {tab, index, detail, error, retry, selected} = props;
  let content: React.ReactNode;
  if (tab === '统计') content = <Statistics index={index} names={props.kindNames}/>;
  else if (tab === '资源' || tab === '事件') content = <Browser key={tab} {...props}/>;
  else if (!detail) content = <div className="rdv-empty">
    {error ? <><p role="alert">{error}</p><button className="btn" onClick={retry}>重试</button></> : <p role="status">正在回放事件…</p>}
  </div>;
  else if (tab === '网格') content = <NativeRenderDocMesh event={detail} action={selected}/>;
  else if (tab === '管线') content = <Pipeline detail={detail}/>;
  else content = <Calls rows={detail.apiEvents ?? []} action={selected}/>;
  return <section className="rdn-body" data-tab={tab} role="tabpanel" aria-label={tab}>{content}</section>;
}

// One virtualized row per action or texture, including resources with 64-bit IDs.
function Browser({index, tab, selected, onEvent, onTexture, kindNames}: Props) {
  const [filter, setFilter] = useState('');
  const [order, setOrder] = useState('default');
  const viewport = useRef<HTMLDivElement>(null);
  const resources = tab === '资源';
  const entries = useMemo(() => {
    const term = filter.trim().toLowerCase();
    const rows = resources ? (index.textures ?? []).map(t => ({
      id: t.id, name: t.name, type: t.format, value: t.width + ' × ' + t.height, amount: t.width * t.height,
      selected: false, choose: () => onTexture(t.id),
    })) : (index.actions ?? []).map(a => ({
      id: String(a.eventId), name: a.name, type: kindNames[a.kind] || a.kind,
      value: a.kind === 'draw' ? a.vertices.toLocaleString() + ' / ' + a.instances.toLocaleString() : '—',
      amount: a.vertices, selected: a === selected, choose: () => onEvent(a.eventId),
    }));
    const matches = term ? rows.filter(item =>
      (item.name + ' ' + item.type + ' ' + item.id + ' ' + item.value).toLowerCase().includes(term)) : rows;
    if (order === 'size') matches.sort((a, b) => b.amount - a.amount);
    if (order === 'name') matches.sort((a, b) => a.name.localeCompare(b.name));
    return matches;
  }, [resources, index, filter, order, selected, kindNames, onTexture, onEvent]);
  const list = useVirtualizer({count: entries.length, getScrollElement: () => viewport.current,
    estimateSize: () => 40, overscan: 8});
  return <>
    <div className="rdn-controls">
      <strong>{resources ? '纹理资源' : '事件明细'} · {entries.length}</strong>
      <input type="search" className="input" aria-label={resources ? '筛选纹理资源' : '筛选事件明细'} value={filter}
        placeholder={resources ? '名称、格式或资源 ID' : '名称、类型或事件编号'} onChange={e => setFilter(e.target.value)}/>
      <select aria-label="排序方式" value={order} onChange={e => setOrder(e.target.value)}>
        <option value="default">原始顺序</option><option value="name">按名称</option>
        <option value="size">{resources ? '按像素数降序' : '按顶点或索引数降序'}</option>
      </select>
    </div>
    <div className="rdn-entry rdn-column">
      <span>{resources ? '名称 / 资源 ID' : '事件 / EID'}</span>
      <span>{resources ? '格式' : '类型'}</span>
      <span>{resources ? '尺寸' : '顶点或索引 / 实例'}</span>
    </div>
    <div className="rdn-scroll" ref={viewport}>
      {!entries.length && <p className="rdn-message">{filter ? '没有匹配的结果。' : '此帧没有可查看的纹理资源。'}</p>}
      <div style={{height: list.getTotalSize(), position: 'relative'}}>
        {list.getVirtualItems().map(row => {
          const item = entries[row.index];
          return <button key={item.id} className="rdn-entry" aria-label={(resources ? '查看纹理 ' : '选择事件 ') + item.name + ' #' + item.id}
            aria-pressed={item.selected} onClick={item.choose} title={item.name + ' · ' + item.id}
            style={{height: row.size, transform: 'translateY(' + row.start + 'px)'}}>
            <span>{item.name}<small>#{item.id}</small></span><span>{item.type}</span><span>{item.value}</span>
          </button>;
        })}
      </div>
    </div>
  </>;
}

function Pipeline({detail}: {detail: AnalysisEvent}) {
  const shaders = detail.shaders ?? [];
  const [stage, setStage] = useState('');
  const shader = shaders.find(item => item.name === stage) || shaders[0];
  return <div className="rdn-scroll rdn-pipeline">
    <div className="rdn-controls"><strong>管线状态 · 事件 #{detail.eventId}</strong></div>
    {detail.message && <p className="rdn-message">{detail.message}</p>}
    {detail.groups?.length ? <div className="rdn-groups">
      {detail.groups.map((group, i) => <details key={i + group.name} open>
        <summary>{group.name}</summary>
        <dl>{group.rows?.map((row, j) => <div key={j}><dt>{row.name}</dt><dd>{row.value}</dd></div>)}</dl>
      </details>)}
    </div> : <p className="rdn-message">此事件没有可用的管线状态。</p>}
    <div className="rdn-controls">
      <strong>着色器</strong>
      {shader && <select aria-label="着色器阶段" value={shader.name} onChange={e => setStage(e.target.value)}>
        {shaders.map((item, i) => <option key={i} value={item.name}>{item.name}</option>)}
      </select>}
    </div>
    {shader?.value ? <pre>{shader.value}</pre> : <p className="rdn-message">该阶段没有可用的着色器文本。</p>}
  </div>;
}

function Calls({rows, action}: {rows: RenderDocProperty[]; action: RenderDocAction}) {
  const [term, setTerm] = useState('');
  const filtered = rows.filter(item => (item.name + ' ' + item.value).toLowerCase().includes(term.toLowerCase()));
  return <>
    <div className="rdn-controls">
      <strong>事件 #{action.eventId} · {rows.length} 条调用</strong>
      <input className="input" type="search" aria-label="筛选 API 调用" placeholder="搜索调用或 EID" value={term} onChange={e => setTerm(e.target.value)}/>
    </div>
    <div className="rdn-scroll">
      {filtered.length ? <table className="rdn-table">
        <thead><tr><th>EID</th><th>API 调用</th></tr></thead>
        <tbody>{filtered.map((item, i) => <tr key={i}><td>{item.name}</td><td>{item.value}</td></tr>)}</tbody>
      </table> : <p className="rdn-message">{rows.length ? '没有匹配的调用。' : '此事件没有可用的 API 调用记录。'}</p>}
    </div>
  </>;
}

function Statistics({index, names}: {index: RenderDocIndex; names: Record<string, string>}) {
  const actions = index.actions ?? [];
  const textures = index.textures ?? [];
  const counts = new Map<string, number>();
  const formats = new Map<string, number>();
  for (const item of actions) counts.set(item.kind, (counts.get(item.kind) ?? 0) + 1);
  for (const item of textures) formats.set(item.format, (formats.get(item.format) ?? 0) + 1);
  function bars(data: Map<string, number>, total: number) {
    return [...data].sort((a, b) => b[1] - a[1]).map(([label, count]) =>
      <div key={label} className="rdn-bar">
        <span>{names[label] || label}</span><div><i style={{width: count / total * 100 + '%'}}/></div>
        <strong>{count.toLocaleString()}</strong><span>{(100 * count / total).toFixed(1)}%</span>
      </div>);
  }
  return <div className="rdn-scroll rdn-stats">
    <h2>{index.frame!==0xffffffff && '帧 #'+index.frame+' · '}{index.api}</h2>
    <h3>事件分布 · {actions.length.toLocaleString()}</h3>
    {bars(counts, actions.length)}
    <h3>纹理格式 · {textures.length.toLocaleString()}</h3>
    {textures.length ? bars(formats, textures.length) : <p>此帧没有纹理资源。</p>}
  </div>;
}
