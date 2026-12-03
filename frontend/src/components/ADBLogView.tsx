import { useEffect, useMemo, useRef, useState } from 'react';
import { parseLogcat, filterLogs, levels, type LogEntry } from '../lib/adbLogs';
import { copyText } from '../lib/clipboard';
import { isUserCancelled } from '../lib/userCancel';

// Logcat returns overlapping tails. Remember the last displayed millisecond and
// occurrences at that timestamp, separately for each device and buffer.
const cleared = new Map<string, { stamp: string; seen: Map<string, number> }>();
const stampOf = (row: LogEntry) => row.raw.trimStart().slice(0, 18);

type Props = { phones: { serial: string; model: string }[]; read: (serial: string, buffer: string, limit: number) => Promise<string> };
export function ADBLogView({ phones, read }: Props) {
  const [choice, choose] = useState('');
  const [buffer, setBuffer] = useState('default');
  const [limit, setLimit] = useState(500);
  const [pid, setPid] = useState('');
  const [tag, setTag] = useState('');
  const [query, setQuery] = useState('');
  const [level, setLevel] = useState('');
  const [preset, setPreset] = useState('all');
  const [paused, pause] = useState(false);
  const [follow, setFollow] = useState(true);
  const [context, setContext] = useState<LogEntry[]>([]);
  const [picked, setPicked] = useState(new Set<LogEntry>());
  const anchor = useRef<LogEntry | null>(null);
  const [notice, setNotice] = useState('');
  const [snapshot, setSnapshot] = useState({ source: '', text: '', error: '' });
  const list = useRef<HTMLDivElement>(null);
  const serial = phones.some(phone => phone.serial === choice) ? choice : phones[0]?.serial ?? '';
  const source = JSON.stringify([serial, buffer, limit]);
  useEffect(() => {
    if (!serial || paused) return;
    let active = true;
    let timer: number;
    async function refresh() {
      try {
        const text = await read(serial, buffer, limit);
        if (active) setSnapshot({ source, text, error: '' });
      } catch (reason) {
        if (active) setSnapshot(previous => ({ source, text: previous.source === source ? previous.text : '', error: String(reason) }));
      }
      if (active) timer = window.setTimeout(refresh, 1500);
    }
    void refresh();
    return () => { active = false; window.clearTimeout(timer); };
  }, [serial, buffer, limit, read, paused, source]);
  const text = snapshot.source === source ? snapshot.text : '';
  const allEntries = useMemo(() => parseLogcat(text), [text]);
  const clearKey = JSON.stringify([serial, buffer]);
  const boundary = cleared.get(clearKey);
  const entries = useMemo(() => {
    if (!boundary) return allEntries;
    const seen = new Map(boundary.seen);
    return allEntries.filter(row => {
      const stamp = stampOf(row);
      if (stamp !== boundary.stamp) return stamp > boundary.stamp;
      const count = seen.get(row.raw) ?? 0;
      if (!count) return true;
      seen.set(row.raw, count - 1);
      return false;
    });
  }, [allEntries, boundary]);
  const shown = useMemo(() => filterLogs(entries, query, pid, tag, level, preset), [entries, query, pid, tag, level, preset]);
  useEffect(() => { if (follow && list.current) list.current.scrollTop = list.current.scrollHeight; }, [shown, follow]);
  useEffect(() => { setContext([]); setNotice(''); setPicked(new Set()); anchor.current = null; }, [source]);
  const output = () => shown.map(row => row.raw).join('\n');
  function toggleRow(row: LogEntry, range: boolean) {
    pause(true);
    const start = anchor.current ? shown.indexOf(anchor.current) : -1;
    const end = shown.indexOf(row);
    const group = range && start >= 0 ? shown.slice(Math.min(start, end), Math.max(start, end) + 1) : [row];
    const next = new Set(picked);
    for (const item of group) {
      if (picked.has(row)) next.delete(item);
      else next.add(item);
    }
    anchor.current = row;
    setPicked(next);
  }
  async function exportText(selectedOnly: boolean) {
    const contents = selectedOnly ? entries.filter(row => picked.has(row)).map(row => row.raw).join('\n') : output();
    try {
      const { Dialogs } = await import('@wailsio/runtime');
      const path = await Dialogs.SaveFile({Title: selectedOnly ? '导出选中的 ADB 日志' : '导出筛选后的 ADB 日志', Filename:`adb-${Date.now()}.txt`, Filters:[{DisplayName:'日志文本', Pattern:'*.txt'}]});
      if (!path) return;
      const { SaveADBLogText } = await import('../../bindings/unityperf/services/perfservice');
      await SaveADBLogText(path, contents); setNotice(`已导出 ${path}`);
    } catch (e) { if (!isUserCancelled(e)) setNotice(String(e)); }
  }
  return <section className="unity-log-view"><div className="unity-log-filters adb-log-tools">
    <select className="input" aria-label="ADB 设备" value={serial} onChange={e => { choose(e.target.value); pause(false); }}>
      {phones.map(phone => <option key={phone.serial} value={phone.serial}>{phone.model} · {phone.serial}</option>)}
    </select>
    <select className="input" aria-label="缓冲区" value={buffer} onChange={e => { setBuffer(e.target.value); pause(false); }}>{['default','main','system','crash','events','all'].map(b => <option key={b} value={b}>{b==='default'?'默认缓冲区':b}</option>)}</select>
    <select className="input" aria-label="日志条数" value={limit} onChange={e => { setLimit(Number(e.target.value)); pause(false); }}>{[200,500,2000,5000].map(n => <option key={n} value={n}>最近 {n} 条</option>)}</select>
    <button className="btn" disabled={!serial} onClick={() => { if (paused) { setPicked(new Set()); anchor.current = null; } pause(!paused); }}>{paused?'继续刷新':'暂停刷新'}</button>
    <button className="btn" disabled={!entries.length} onClick={() => {
      const stamp = stampOf(allEntries[allEntries.length - 1]);
      const seen = new Map<string, number>();
      for (const row of allEntries) if (stampOf(row) === stamp) seen.set(row.raw, (seen.get(row.raw) ?? 0) + 1);
      cleared.set(clearKey, { stamp, seen });
      setPicked(new Set()); anchor.current = null; setContext([]); setNotice('已清空当前日志视图');
    }}>清空日志</button>
    <label><input type="checkbox" checked={follow} onChange={e=>setFollow(e.target.checked)} />跟随最新</label>
  </div><div className="unity-log-filters adb-log-tools">
    <select className="input" aria-label="快捷筛选" value={preset} onChange={e=>{setPreset(e.target.value);if(e.target.value!=='all' && buffer!=='all'){setBuffer('all');pause(false);}}}><option value="all">全部事件</option><option value="crash">崩溃 / ANR</option><option value="memory">低内存 / OOM</option></select>
    <select className="input" aria-label="最低级别" value={level} onChange={e=>setLevel(e.target.value)}><option value="">全部级别</option>{[...levels].map(l=><option key={l} value={l}>{l} 及以上</option>)}</select>
    <input className="input" aria-label="PID" placeholder="PID" value={pid} onChange={e=>setPid(e.target.value)} />
    <input className="input" aria-label="日志标签" placeholder="标签" value={tag} onChange={e=>setTag(e.target.value)} />
    <input className="input" type="search" aria-label="筛选 ADB 日志" placeholder="搜索正文" value={query} onChange={e=>setQuery(e.target.value)} />
    <button className="btn" onClick={()=>{setPid('');setTag('');setQuery('');setLevel('');setPreset('all');setContext([]);}}>重置筛选</button>
  </div><div className="unity-log-filters adb-log-tools"><small>{shown.length} / {entries.length} 条</small>
    <button className="btn" disabled={!shown.length} onClick={async()=>setNotice(await copyText(output())?'已复制筛选结果':'复制失败')}>复制结果</button>
    <button className="btn" disabled={!shown.length} onClick={() => exportText(false)}>导出 TXT</button>
    <button className="btn" disabled={!picked.size} onClick={() => exportText(true)}>导出选中 ({picked.size})</button><small role="status">{notice}</small></div>
    {snapshot.source===source && snapshot.error && <p role="alert">{snapshot.error}</p>}
    <div className="unity-log-list mono" ref={list}>{shown.length ? shown.map((row,i)=><div className="adb-log-row" key={i} data-picked={picked.has(row)}>
      <input type="checkbox" aria-label={`选择第 ${i+1} 条日志`} title="勾选时暂停刷新，Shift 连选" checked={picked.has(row)}
        onChange={e=>toggleRow(row, (e.nativeEvent as MouseEvent).shiftKey)} />
      <button type="button" className="unity-log-entry adb-log-entry" data-priority={row.level} title="查看前后各 5 条日志" onClick={()=>{
        const at=entries.indexOf(row); setContext(entries.slice(Math.max(0,at-5),at+6).map(r=>({...r,raw:(r===row?'▶ ':'  ')+r.raw})));
      }}>{row.raw}</button></div>) : <p>{!serial?'请连接并授权 ADB 设备':entries.length?'没有匹配的日志':'等待 logcat 数据…'}</p>}</div>
    {context.length > 0 && <div className="adb-log-context"><button className="btn" onClick={()=>setContext([])}>关闭上下文</button><pre>{context.map((row,i)=><span key={i} data-priority={row.level}>{row.raw}{'\n'}</span>)}</pre></div>}
  </section>;
}
