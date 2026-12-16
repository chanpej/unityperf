import { useEffect, useMemo, useState } from 'react';
import { MemorySnapshotDetails } from '../../bindings/unityperf/services/perfservice';
import './MemoryInspector.css';

const bytes = (n: number) => `${(n / 1048576).toLocaleString(undefined, { maximumFractionDigits: 2 })} MiB`;
type Details = Awaited<ReturnType<typeof MemorySnapshotDetails>>;
type ObjectRow = NonNullable<Details['objects']>[number];
type Tab = 'Summary' | 'Unity Objects' | 'All Of Memory';

export function MemoryInspector({ id, summaryRows = [] }: { id: string; summaryRows?: { name: string; bytes: number; count: number }[] }) {
  const [data, setData] = useState<Details>();
  const [error, setError] = useState('');
  const [tab, setTab] = useState<Tab>('Summary');
  const [search, setSearch] = useState('');
  const [flat, setFlat] = useState(false);
  const [duplicates, setDuplicates] = useState(false);
  const [sort, setSort] = useState<'size' | 'name'>('size');
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<ObjectRow>();
  const [page, setPage] = useState(0);
  const [sectionLimit, setSectionLimit] = useState(100);
  useEffect(() => {
    let active = true;
    setData(undefined); setError(''); setSelected(undefined); setPage(0); setSectionLimit(100); setExpanded(new Set());
    MemorySnapshotDetails(id).then(next => { if (active) setData(next); }).catch(e => { if (active) setError(String(e)); });
    return () => { active = false; };
  }, [id]);
  useEffect(() => setPage(0), [search, flat, duplicates, sort, tab]);
  const groups = useMemo(() => {
    const objects = data?.objects ?? [];
    const keys = new Map<string, number>();
    const key = (o: ObjectRow) => JSON.stringify([o.type, o.name, o.bytes]);
    for (const o of objects) keys.set(key(o), (keys.get(key(o)) ?? 0) + 1);
    const q = search.toLocaleLowerCase();
    const filtered = objects.filter(o => `${o.type} ${o.name} ${o.address} ${o.instanceId}`.toLocaleLowerCase().includes(q)
      && (!duplicates || (o.name !== '' && (keys.get(key(o)) ?? 0) > 1)));
    filtered.sort((a, b) => sort === 'name' ? a.name.localeCompare(b.name) || a.index - b.index : b.bytes - a.bytes || a.index - b.index);
    const map = new Map<string, { name: string; bytes: number; objects: ObjectRow[] }>();
    for (const o of filtered) {
      const g = map.get(o.type) ?? { name: o.type, bytes: 0, objects: [] };
      g.bytes += o.bytes; g.objects.push(o); map.set(o.type, g);
    }
    return { filtered, types: [...map.values()].sort((a, b) => sort === 'name' ? a.name.localeCompare(b.name) : b.bytes - a.bytes), total: filtered.reduce((n, o) => n + o.bytes, 0) };
  }, [data, search, duplicates, sort]);
  if (error) return <><p role="alert">{error}</p>{summaryRows.length > 0 && <table><thead><tr><th>类型</th><th>对象数</th><th>Native Size</th></tr></thead><tbody>{summaryRows.map(r => <tr key={r.name}><td>{r.name}</td><td>{r.count}</td><td>{bytes(r.bytes)}</td></tr>)}</tbody></table>}</>;
  if (!data) return <p role="status">正在解析快照对象与堆区段…</p>;
  const total = data.nativeBytes + data.managedHeapBytes + data.managedStacksBytes;
  const distribution = [
    { label: 'Native Objects', value: data.nativeBytes, available: data.nativeCaptured, color: '#94b76b' },
    { label: 'Managed Heap', value: data.managedHeapBytes, available: data.managedCaptured, color: '#66b7d2' },
    { label: 'Managed Stacks', value: data.managedStacksBytes, available: data.sections?.some(s => s.kind === 'Managed Stacks'), color: '#aa85d1' },
  ];
  const impact = (value: number, denominator: number) => denominator > 0 ? `${(value / denominator * 100).toFixed(2)}%` : '—';
  const toggle = (name: string) => setExpanded(previous => { const next = new Set(previous); if (next.has(name)) next.delete(name); else next.add(name); return next; });
  const rows: { key: string; name: string; bytes: number; object?: ObjectRow; count?: number }[] = [];
  if (flat) for (const o of groups.filtered) rows.push({ key: `o${o.index}`, name: o.name || '(未命名)', bytes: o.bytes, object: o });
  else for (const g of groups.types) {
    rows.push({ key: g.name, name: g.name, bytes: g.bytes, count: g.objects.length });
    if (expanded.has(g.name)) for (const o of g.objects) rows.push({ key: `o${o.index}`, name: o.name || '(未命名)', bytes: o.bytes, object: o });
  }
  const pages = Math.max(1, Math.ceil(rows.length / 100));
  const currentPage = Math.min(page, pages - 1);
  return <section className="memory-inspector">
    <nav role="tablist" aria-label="Memory Profiler 视图">{(['Summary', 'Unity Objects', 'All Of Memory'] as Tab[]).map(t => <button key={t} role="tab" aria-selected={tab === t} onClick={() => setTab(t)}>{t}</button>)}</nav>
    <div className="memory-notes">{(data.warnings ?? []).map(w => <p key={w}>{w}</p>)}</div>
    {tab === 'Summary' && <div role="tabpanel">
      <section><h3>Allocated Memory Distribution</h3><p>已解析内存合计 {bytes(total)}</p>
        <div className="memory-distribution" aria-label="已解析内存分布">{distribution.filter(d => d.value > 0).map(d => <span key={d.label} title={`${d.label} ${bytes(d.value)}`} style={{ flex: d.value, background: d.color }} />)}</div>
        <table><tbody>{distribution.map(d => <tr key={d.label}><td>{d.label}</td><td>{d.available ? bytes(d.value) : "不可用"}</td><td>{d.available ? impact(d.value, total) : "—"}</td></tr>)}</tbody></table>
        <button className="btn ghost" onClick={() => setTab('All Of Memory')}>Inspect All Of Memory</button>
      </section>
      <section><h3>Managed Heap Utilization</h3><p>{data.managedCaptured ? `已采集堆容量 ${bytes(data.managedHeapBytes)}` : '未采集托管堆'}</p><p>对象已用、空闲空间、Virtual Machine 占用暂不可用。</p></section>
      <section><h3>Unity Objects</h3><p>{data.nativeCaptured ? `${(data.objects ?? []).length.toLocaleString()} 个原生对象 · ${bytes(data.nativeBytes)}` : '原生对象表不可用'}</p><button className="btn ghost" onClick={() => setTab('Unity Objects')}>Inspect Unity Objects</button></section>
    </div>}
    {tab === 'Unity Objects' && <div role="tabpanel">
      <div className="memory-filters"><input aria-label="搜索对象" placeholder="类型、名称、地址或 Instance ID" value={search} onChange={e => setSearch(e.target.value)} /><select aria-label="对象排序" value={sort} onChange={e => setSort(e.target.value as 'size' | 'name')}><option value="size">大小降序</option><option value="name">名称升序</option></select>
        <label><input type="checkbox" checked={flat} onChange={e => setFlat(e.target.checked)} />Flatten Hierarchy</label>
        <label><input type="checkbox" checked={duplicates} onChange={e => setDuplicates(e.target.checked)} />Show Potential Duplicates Only</label>
      </div>
      {duplicates && <p>候选条件为类型、非空名称和大小相同，需结合资源内容确认重复。</p>}
      <p>筛选结果 {groups.filtered.length.toLocaleString()} 个对象 · {bytes(groups.total)} · 原生对象总计 {bytes(data.nativeBytes)}</p>
      <div className="memory-object-layout"><div><table className="memory-object-table"><colgroup><col style={{ width: "48%" }} /><col style={{ width: "15%" }} /><col style={{ width: "20%" }} /><col style={{ width: "17%" }} /></colgroup><thead><tr><th>Description</th><th>Native Size</th><th>% Impact</th><th>数量 / 类型</th></tr></thead><tbody>{rows.slice(currentPage * 100, currentPage * 100 + 100).map(r => <tr key={r.key} className={r.object ? "memory-object-row" : "memory-type-row"} aria-selected={!!r.object && selected?.index === r.object.index}><td><button title={r.name} className={`memory-name ${r.object && !flat ? "memory-child-name" : ""}`} onClick={() => r.object ? setSelected(r.object) : toggle(r.name)} aria-expanded={r.object ? undefined : expanded.has(r.name)}>{!r.object && (expanded.has(r.name) ? '▾ ' : '▸ ')}{r.name}</button></td><td>{bytes(r.bytes)}</td><td><progress max={data.nativeBytes || 1} value={r.bytes} /> {impact(r.bytes, data.nativeBytes)}</td><td>{r.object ? r.object.type : r.count}</td></tr>)}</tbody></table>
        {!rows.length && <p>没有匹配的对象。</p>}
        <div className="memory-pages"><button disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>上一页</button><span>{currentPage + 1} / {pages}</span><button disabled={currentPage + 1 >= pages} onClick={() => setPage(currentPage + 1)}>下一页</button></div>
      </div>{selected && <aside className="memory-object-detail"><h3>{selected.name || '(未命名)'}</h3><dl><dt>类型</dt><dd>{selected.type}</dd><dt>Native Size</dt><dd>{bytes(selected.bytes)}</dd><dt>地址</dt><dd>{selected.address || '未知'}</dd><dt>Instance ID</dt><dd>{selected.instanceId}</dd><dt>Hide Flags</dt><dd>{selected.hideFlags}</dd></dl></aside>}</div>
    </div>}
    {tab === 'All Of Memory' && <div role="tabpanel"><p>已解析内存合计 {bytes(total)}</p><table><thead><tr><th>Description</th><th>Allocated Size</th><th>% Impact</th></tr></thead><tbody>
      <tr><td><button className="memory-name" onClick={() => setTab('Unity Objects')}>Native Objects ↗</button></td><td>{bytes(data.nativeBytes)}</td><td>{impact(data.nativeBytes, total)}</td></tr>
      {['Managed Heap', 'Managed Stacks'].map(kind => { const sections = (data.sections ?? []).filter(s => s.kind === kind); return <tr key={kind}><td colSpan={3}><details><summary>{kind} · {bytes(kind === 'Managed Heap' ? data.managedHeapBytes : data.managedStacksBytes)} · {sections.length} 个区段</summary><table><tbody>{sections.slice(0, sectionLimit).map((s, i) => <tr key={i}><td>{s.address}</td><td>{bytes(s.bytes)}</td><td>{impact(s.bytes, total)}</td></tr>)}</tbody></table>{sections.length > sectionLimit && <button onClick={() => setSectionLimit(sectionLimit + 100)}>再显示 100 个区段</button>}</details></td></tr>; })}
    </tbody></table></div>}
  </section>;
}
