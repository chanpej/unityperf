import { useEffect, useState } from 'react';
import { MemorySnapshotLibrary } from '../../bindings/unityperf/services/perfservice';
import { isWeb } from '../lib/platform';
import { snapshotCaptured } from './MemoryCaptureButton';
import { MemoryInspector } from './MemoryInspector';
import { memoryRowLabel, memorySourceLabel } from '../lib/memorySource';

const toMiB = (bytes: number) => (bytes / 1048576).toLocaleString(undefined, { maximumFractionDigits: 2 });
export function MemoryWindow({ embedded = false }: { embedded?: boolean } = {}) {
  const [library, setLibrary] = useState<Awaited<ReturnType<typeof MemorySnapshotLibrary>>>();
  const [selection, select] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let active = true;
    let loading = false;
    const refresh = async () => {
      if (loading) return;
      loading = true;
      try { const data = await MemorySnapshotLibrary(); if (active) setLibrary(data); }
      catch (reason) { if (active) setError(String(reason)); }
      finally { loading = false; }
    };
    void refresh();
    const timer = window.setInterval(refresh, 4000);
    window.addEventListener('focus', refresh);
    window.addEventListener(snapshotCaptured, refresh);
    return () => { active = false; window.clearInterval(timer); window.removeEventListener('focus', refresh); window.removeEventListener(snapshotCaptured, refresh); };
  }, []);
  const records = library?.records ?? [];
  const visible = records;
  const selected = visible.find(item => item.id === selection) ?? visible[0];
  const rows = selected?.sample.rows ?? [];
  return <main className="memory-library">{!embedded && <header><h1>Memory Profile</h1></header>}
    {error && <p role="alert">{error}</p>}
    <div className="memory-library-columns"><aside><nav>当前会话 ({visible.length})</nav>
      {visible.map(item=><button type="button" className="memory-record" key={item.id} aria-pressed={item.id===selected?.id} onClick={()=>select(item.id)}><span className="memory-record-image">{item.thumbnail ? <img src={`data:image/jpeg;base64,${item.thumbnail}`} alt="采集时画面" /> : <span>暂无画面</span>}</span><span className="memory-record-text"><strong title={item.sample.target}>{item.sample.target}</strong><small>{new Date(item.time).toLocaleString()}</small><small>{memorySourceLabel(item.sample)} · {toMiB((item.sample.rows ?? []).reduce((sum, r) => sum + r.bytes, 0))} MiB{item.sample.source === 'snap' ? ' 原生对象' : ''}</small></span></button>)}
      {!visible.length && <p>当前会话暂无快照。</p>}
    </aside><article>{!selected && <div className="memory-placeholder"><h2>暂无内存数据</h2><p>{isWeb ? '录制包含 Unity 快照或进程内存时，在这里查看详情。' : '采集 Unity 快照或进程内存后，在这里查看详情。'}</p></div>}{selected?.sample.source === 'snap' ? <MemoryInspector key={selected.id} id={selected.id} summaryRows={rows} /> : selected && <><h2>{selected.sample.target}</h2><p>{selected.sample.source==='snap'?'原生对象合计':memorySourceLabel(selected.sample)}　{toMiB(rows.reduce((sum,r)=>sum+r.bytes,0))} MiB</p>{selected.path && <p className="dim">{selected.path}</p>}
      <table><thead><tr><th>类型 / 分类</th>{selected.sample.source==='snap' && <th>对象数</th>}<th>大小 (MiB)</th></tr></thead><tbody>{rows.map((r,i)=><tr key={i}><td>{memoryRowLabel(r.name)}</td>{selected.sample.source==='snap' && <td>{r.count}</td>}<td>{toMiB(r.bytes)}</td></tr>)}</tbody></table></>}</article></div></main>;
}
