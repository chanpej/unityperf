import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, Loader2 } from 'lucide-react';
import type { RenderDocAction } from '../../bindings/unityperf/services/models';
import { gpuQuery } from '../lib/gpuQuery';
import { formatErrorMessage } from '../lib/userCancel';
import './GPUCounters.css';

interface Props { session: string; action: RenderDocAction; onEvent: (id: number) => void }
interface Counter { id: number; name: string; unit: string; category: string; description: string }
type Value = number | string | null;
interface Sample { eventId: number; name: string; values: Value[] }
interface Reply { counters: Counter[]; rows: Sample[]; vendor: string; degraded: boolean }

export function GPUCounters(props: Props) {
  return <SessionCounters key={props.session} {...props}/>;
}

function SessionCounters({ session, action, onEvent }: Props) {
  const [catalog, setCatalog] = useState<Reply>();
  const [selected, setSelected] = useState<number[]>([]);
  const [term, setTerm] = useState('');
  const [result, setResult] = useState<Reply>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const current = useRef(action.eventId);
  current.current = action.eventId;

  // Enumeration and measurement both apply to the entire frame. Navigating
  // within the replay updates the row selection without replaying it again.
  useEffect(() => {
    let disposed = false;
    setBusy(true);
    setError('');
    queueMicrotask(async () => {
      if (disposed) return;
      try {
        const reply = await gpuQuery<Reply>(session, current.current, 'counters', {});
        if (disposed) return;
        setCatalog(reply);
        const first = reply.counters.find(c => c.id === 1) ?? reply.counters[0];
        setSelected(first ? [first.id] : []);
      } catch (reason) {
        if (!disposed) setError(formatErrorMessage(reason) || '无法读取计数器列表');
      } finally {
        if (!disposed) setBusy(false);
      }
    });
    return () => { disposed = true; };
  }, [session, attempt]);

  async function measure() {
    if (busy || !selected.length) return;
    setBusy(true);
    setResult(undefined);
    setError('');
    try {
      setResult(await gpuQuery<Reply>(session, action.eventId, 'counters', {counterIds: selected}));
    } catch (reason) {
      setError(formatErrorMessage(reason) || '采集 GPU 计数器失败');
    } finally {
      setBusy(false);
    }
  }

  const query = term.trim().toLowerCase();
  const counters = catalog?.counters.filter(c =>
    (c.name + ' ' + c.category + ' ' + c.description).toLowerCase().includes(query)) ?? [];
  const vendor = catalog?.vendor === 'nVidia' ? 'NVIDIA' : catalog?.vendor;
  return <div className="gpu-count" aria-busy={busy}>
    <div className="gpu-count-source">
      <strong>本机回放 GPU{vendor && vendor !== 'Unknown' && ' · ' + vendor}</strong>
      <span>数据来自电脑回放，不能代表手机 GPU 的实际性能。{catalog?.degraded && '当前回放已降级。'}</span>
      {!!catalog?.counters.length && <button className="btn primary" disabled={busy || !selected.length} onClick={measure}>
        {busy ? '正在采集…' : '采集计数器'}{!busy && <span aria-hidden> · {selected.length}</span>}
      </button>}
    </div>
    {!catalog ? <div className="rdv-empty">{error
      ? <><p role="alert">{error}</p><button className="btn" onClick={() => setAttempt(n => n + 1)}>重试</button></>
      : <p role="status">正在读取可用计数器…</p>}</div>
    : !catalog.counters.length ? <div className="rdv-empty" role="status">本机回放驱动没有提供可用的 GPU 计数器。</div>
    : <div className="gpu-count-body">
      <section aria-label="选择计数器" className="gpu-count-picker">
        <input className="input" type="search" aria-label="搜索计数器" placeholder="搜索计数器或分类" value={term}
          onChange={e => setTerm(e.target.value)}/>
        <div className="gpu-count-options">
          {counters.map(c => <label key={c.id} title={c.description || c.name}>
            <input type="checkbox" checked={selected.includes(c.id)} disabled={busy} aria-label={c.name}
              onChange={e => {
                setSelected(e.target.checked ? [...selected, c.id] : selected.filter(id => id !== c.id));
                setResult(undefined);
                setError('');
              }}/>
            <span>{c.name}{c.category && <small>{c.category}</small>}</span>
          </label>)}
          {!counters.length && <p className="rdn-message">没有匹配的计数器</p>}
        </div>
      </section>
      {busy ? <div className="rdv-empty" role="status"><Loader2 className="progress-popup-spin" size={20} aria-hidden/>
        <p>正在回放整帧并采集数据…</p></div>
      : error ? <div className="rdv-empty" role="alert">{error}</div>
      : !result ? <div className="rdv-empty">选择计数器后点击「采集计数器」，查看整帧中各事件的数据。</div>
      : !result.rows.length ? <div className="rdv-empty" role="status">本次回放未返回所选计数器的有效数据。</div>
      : <Results data={result} eventId={action.eventId} onEvent={onEvent}/>}
    </div>}
  </div>;
}

type Sort = { column: 'event' | 'name' | number; descending: boolean };
const pageSize = 100;
const numeric = new Intl.NumberFormat('zh-CN', {maximumSignificantDigits: 12});
const heading = (c: Counter) => c.name + (c.unit ? ' (' + (c.unit === 's' ? 'ms' : c.unit) + ')' : '');
function cell(value: Value, unit: string) {
  if (value == null) return '—';
  if (unit === 's') return numeric.format(Number(value) * 1000);
  return typeof value === 'string' ? BigInt(value).toLocaleString('zh-CN') : numeric.format(value);
}

function compare(a: Sample, b: Sample, {column, descending}: Sort) {
  const sign = descending ? -1 : 1;
  if (column === 'event') return sign * (a.eventId - b.eventId);
  if (column === 'name') return sign * a.name.localeCompare(b.name);
  const left = a.values[column], right = b.values[column];
  if (left == null || right == null) return Number(left == null) - Number(right == null);
  const x = typeof left === 'string' ? BigInt(left) : left;
  const y = typeof right === 'string' ? BigInt(right) : right;
  return sign * (x === y ? 0 : x < y ? -1 : 1);
}

function Results({data, eventId, onEvent}: {data: Reply; eventId: number; onEvent: Props['onEvent']}) {
  const [filter, setFilter] = useState('');
  const [column, setColumn] = useState(-1);
  const [minimum, setMinimum] = useState('');
  const [sort, setSort] = useState<Sort>({column:'event', descending:false});
  const [page, setPage] = useState(0);
  const viewport = useRef<HTMLDivElement>(null);
  const rows = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const min = /^-?\d+$/.test(minimum) ? BigInt(minimum) : Number(minimum);
    return data.rows.filter(row => {
      if (!('#' + row.eventId + ' ' + row.name).toLowerCase().includes(q)) return false;
      if (column < 0 || !minimum) return true;
      const n = row.values[column];
      if (n == null) return false;
      if (data.counters[column].unit === 's') return Number(n) * 1000 >= min;
      return (typeof n === 'string' ? BigInt(n) : n) >= min;
    }).sort((a, b) => compare(a, b, sort) || a.eventId - b.eventId);
  }, [data, filter, sort, column, minimum]);
  useEffect(() => {
    if (viewport.current) viewport.current.scrollTop = 0;
  }, [page, sort, filter, column, minimum]);
  function header(column: Sort['column'], title: string, description?: string) {
    const active = sort.column === column;
    const order = !active ? 'none' : sort.descending ? 'descending' : 'ascending';
    return <th key={column} aria-sort={order} scope="col">
      <button title={description} aria-label={'按' + title + '排序'} onClick={() => {
        setSort({column, descending: active ? !sort.descending : typeof column === 'number'});
        setPage(0);
      }}>{title}<span aria-hidden>{active ? sort.descending ? ' ↓' : ' ↑' : ''}</span></button>
    </th>;
  }
  return <div className="gpu-count-results">
    <div className="gpu-count-filters">
      <input className="input" type="search" aria-label="筛选计数器事件" placeholder="事件编号或名称" value={filter}
        onChange={e => { setFilter(e.target.value); setPage(0); }}/>
      <select aria-label="按计数器筛选" value={column} onChange={e => {
        setColumn(Number(e.target.value)); setMinimum(''); setPage(0);
      }}>
        <option value={-1}>不限数值</option>
        {data.counters.map((c, i) => <option key={c.id} value={i}>{heading(c)}</option>)}
      </select>
      {column >= 0 && <input className="input" type="number" step="any" aria-label="计数器最小值" placeholder="最小值"
        value={minimum} onChange={e => { setMinimum(e.target.value); setPage(0); }}/>}
      <span>{rows.length} 个事件</span>
      {rows.length > pageSize && <>
        <button className="btn" aria-label="上一页" disabled={!page} onClick={() => setPage(page - 1)}><ChevronLeft size={14}/></button>
        <span>{page + 1} / {Math.ceil(rows.length / pageSize)}</span>
        <button className="btn" aria-label="下一页" disabled={(page + 1) * pageSize >= rows.length}
          onClick={() => setPage(page + 1)}><ChevronRight size={14}/></button>
      </>}
    </div>
    <div className="gpu-count-scroll" ref={viewport}>
      <table aria-label="逐事件 GPU 计数器">
        <thead><tr>{header('event', '事件')}{header('name', '名称')}
          {data.counters.map((c, i) => header(i, heading(c), c.description))}
        </tr></thead>
        <tbody>{rows.slice(page * pageSize, (page + 1) * pageSize).map(row =>
          <tr key={row.eventId} data-active={eventId === row.eventId} onClick={() => onEvent(row.eventId)}>
            <td><button aria-label={'选择事件 #' + row.eventId + ' ' + row.name} aria-pressed={eventId === row.eventId}>#{row.eventId}</button></td>
            <td title={row.name}>{row.name}</td>
            {row.values.map((value, i) => <td key={i} title={value == null ? '无有效读数' : (value + ' ' + data.counters[i].unit).trim()}>
              {cell(value, data.counters[i].unit)}
            </td>)}
          </tr>)}</tbody>
      </table>
      {!rows.length && <p className="rdn-message">没有匹配的计数器事件</p>}
    </div>
  </div>;
}
