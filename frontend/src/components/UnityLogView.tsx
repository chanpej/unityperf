import { useEffect, useMemo, useRef, useState } from 'react';

import { copyText } from '../lib/clipboard';
import { isUserCancelled } from '../lib/userCancel';

interface PlayerLog {
  id: number;
  receivedAt: number;
  level: string;
  text: string;
}

let clearedThrough = 0; // Session-local cursor also applies when the dialog reopens.
const maxEntries = 500;
const logLevels = ['Log', 'Warning', 'Error'] as const;
const previewLineOptions = Array.from({ length: 10 }, (_, index) => index + 1);

function filterLevel(level: string): (typeof logLevels)[number] {
  switch (level) {
    case 'Warning': return 'Warning';
    case 'Error':
    case 'Assert':
    case 'Exception': return 'Error';
    default: return 'Log';
  }
}

export function UnityLogView({ fetchLogs, miniGame = false }: {
  fetchLogs: (after: number) => Promise<PlayerLog[]>;
  miniGame?: boolean;
}) {
  const [logs, setLogs] = useState<PlayerLog[]>([]);
  const [readError, setReadError] = useState(false);
  const [levels, setLevels] = useState({ Log: true, Warning: true, Error: true });
  const [search, setSearch] = useState('');
  const [showTimestamp, setShowTimestamp] = useState(true);
  const [previewLines, setPreviewLines] = useState(1);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [frozen, freeze] = useState<PlayerLog[] | null>(null);
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const anchor = useRef<number | null>(null);
  const [notice, setNotice] = useState('');
  const displayed = frozen ?? logs;
  const list = useRef<HTMLDivElement>(null);
  const detail = useRef<HTMLPreElement>(null);
  const follow = useRef(true);
  const visibleLogs = useMemo(() => {
    const query = search.trim().toLowerCase();
    return displayed.filter((log) => levels[filterLevel(log.level)] &&
      (!query || log.text.toLowerCase().includes(query)));
  }, [levels, displayed, search]);
  const selectedLog = visibleLogs.find((log) => log.id === selectedId);

  useEffect(() => {
    let active = true;
    let after = clearedThrough;
    let timer: number;
    const refresh = async () => {
      try {
        const incoming = await fetchLogs(after);
        const batch = incoming.filter(log => log.id > clearedThrough);
        if (!active) return;
        setReadError(false);
        if (batch.length > 0) {
          after = batch[batch.length - 1].id;
          setLogs((previous) => [...previous, ...batch].slice(-maxEntries));
        }
      } catch {
        if (active) setReadError(true);
      } finally {
        if (active) timer = window.setTimeout(refresh, 500);
      }
    };
    void refresh();
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [fetchLogs]);

  useEffect(() => {
    if (follow.current && list.current) list.current.scrollTop = list.current.scrollHeight;
  }, [visibleLogs, previewLines, showTimestamp]);

  useEffect(() => {
    if (detail.current) detail.current.scrollTop = 0;
  }, [selectedLog]);

  function toggleRow(log: PlayerLog, range: boolean) {
    if (!frozen) freeze(logs);
    const start = visibleLogs.findIndex(item => item.id === anchor.current);
    const end = visibleLogs.indexOf(log);
    const group = range && start >= 0 ? visibleLogs.slice(Math.min(start,end), Math.max(start,end)+1) : [log];
    const next = new Set(picked);
    for (const item of group) {
      if (picked.has(log.id)) next.delete(item.id);
      else next.add(item.id);
    }
    anchor.current = log.id;
    setPicked(next);
  }
  const formatLogs = (items: PlayerLog[]) => items.map(log => `[${new Date(log.receivedAt).toISOString()}] [${log.level}] ${log.text}`).join('\n');
  async function exportLogs(onlyPicked: boolean) {
    const contents = formatLogs(onlyPicked ? displayed.filter(log => picked.has(log.id)) : visibleLogs);
    try {
      const { Dialogs } = await import('@wailsio/runtime');
      const path = await Dialogs.SaveFile({Title: onlyPicked ? '导出选中的 Unity 日志' : '导出筛选后的 Unity 日志', Filename:`unity-${Date.now()}.txt`, Filters:[{ DisplayName:'日志文本', Pattern:'*.txt' }]});
      if (!path) return;
      const { SaveADBLogText } = await import('../../bindings/unityperf/services/perfservice');
      await SaveADBLogText(path, contents);
      setNotice(`已导出 ${path}`);
    } catch (error) { if (!isUserCancelled(error)) setNotice(String(error)); }
  }
  return (
    <div className="unity-log-view">
      <div className="unity-log-filters">
        <div className="unity-log-levels" role="group" aria-label="日志级别">
          {logLevels.map((level) => (
            <button key={level} type="button" className="btn" aria-pressed={levels[level]}
              onClick={() => setLevels((previous) => ({ ...previous, [level]: !previous[level] }))}>
              {level}
            </button>
          ))}
        </div>
        <input className="input" type="search" aria-label="搜索日志" placeholder="搜索日志"
          value={search} onChange={(event) => setSearch(event.target.value)} />
        <button type="button" className="btn" aria-pressed={showTimestamp}
          onClick={() => setShowTimestamp((previous) => !previous)}>
          时间戳
        </button>
        <select className="input unity-log-line-count" aria-label="每条日志预览行数" value={previewLines}
          onChange={(event) => setPreviewLines(Number(event.target.value))}>
          {previewLineOptions.map((lines) => <option key={lines} value={lines}>每条 {lines} 行</option>)}
        </select>
      </div>
      <div className="unity-log-filters">
        <button className="btn" onClick={() => {freeze(frozen ? null : logs); setPicked(new Set()); anchor.current=null;}}>{frozen ? '继续刷新' : '暂停刷新'}</button>
        <button className="btn" disabled={!logs.length && !frozen?.length} onClick={() => {
          clearedThrough = Math.max(clearedThrough, logs[logs.length - 1]?.id ?? 0);
          setLogs([]); freeze(frozen ? [] : null); setPicked(new Set()); setSelectedId(null);
          anchor.current = null; setNotice('已清空 Unity 日志');
        }}>清空日志</button>
        <button className="btn" disabled={!visibleLogs.length} onClick={async () => setNotice(await copyText(formatLogs(visibleLogs)) ? '已复制筛选结果' : '复制失败')}>复制结果</button>
        <button className="btn" disabled={!visibleLogs.length} onClick={() => exportLogs(false)}>导出 TXT</button>
        <button className="btn" disabled={!picked.size} onClick={() => exportLogs(true)}>导出选中 ({picked.size})</button>
        <small role="status">{notice}</small>
      </div>
      <div className="unity-log-list mono" ref={list} onScroll={(event) => {
        const element = event.currentTarget;
        follow.current = element.scrollHeight - element.scrollTop - element.clientHeight < 24;
      }}>
        {readError && <p role="status">读取 Unity 日志失败，正在重试。</p>}
        {!readError && displayed.length === 0 && (
          <p className="dim">{miniGame
            ? '等待小游戏输出 Unity 日志。'
            : '等待 Unity Player 输出日志。'}</p>
        )}
        {displayed.length > 0 && visibleLogs.length === 0 && (
          <p className="dim">没有符合当前筛选条件的日志。</p>
        )}
        {visibleLogs.map((log, index) => (
          <div className="adb-log-row" key={log.id} data-picked={picked.has(log.id)}>
          <input type="checkbox" aria-label={`选择第 ${index+1} 条日志`} title="勾选时暂停刷新，Shift 连选" checked={picked.has(log.id)} onChange={e=>toggleRow(log,(e.nativeEvent as MouseEvent).shiftKey)} />
          <button type="button" className="unity-log-entry" data-level={log.level}
            aria-pressed={log.id === selectedId} onClick={() => {
              follow.current = false;
              setSelectedId(log.id);
            }}>
            <span className="unity-log-meta">
              {showTimestamp && <time className="dim">{new Date(log.receivedAt).toLocaleTimeString()}</time>}
              <span className="unity-log-level">{log.level}</span>
            </span>
            <span className="unity-log-preview" style={{ WebkitLineClamp: previewLines }}>
              {log.text.split(/\r\n?|\n/, previewLines).join('\n')}
            </span>
          </button></div>
        ))}
      </div>
      <section className="unity-log-detail mono" aria-label="日志详情">
        {selectedLog ? <pre data-level={selectedLog.level} ref={detail} tabIndex={0}>{selectedLog.text}</pre>
          : <p className="dim">选中一条日志查看完整内容。</p>}
      </section>
    </div>
  );
}
