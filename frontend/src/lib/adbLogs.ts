export interface LogEntry { raw: string; pid: string; level: string; tag: string }
export const levels = 'VDIWEFA';
export function parseLogcat(text: string): LogEntry[] {
  const entries: LogEntry[] = [];
  let current: LogEntry | undefined;
  for (const line of text.split(/\r?\n/)) {
    if (/^--------- (beginning|switch to)/.test(line)) { current = undefined; continue; }
    const match = /^\s*\d\d-\d\d\s+\d\d:\d\d:\d\d\.\d+\s+(\d+)\s+\d+\s+([VDIWEFA])\s+([^:]+?):/.exec(line);
    if (match) {
      current = { raw: line, pid: match[1], level: match[2], tag: match[3].trim() };
      entries.push(current);
    } else if (current && line) current.raw += '\n' + line;
    else if (line.trim()) entries.push({raw:line,pid:'',level:'',tag:''});
  }
  return entries;
}
export function filterLogs(entries: LogEntry[], query: string, pid: string, tag: string, minLevel: string, preset: string) {
  const term = query.trim().toLowerCase();
  const tagTerm = tag.trim().toLowerCase();
  const crash = /FATAL EXCEPTION|Fatal signal|AndroidRuntime|am_crash|am_anr|ANR in|tombstone|Abort message|backtrace:|\bDEBUG\b.*#\d+ pc/i;
  const memory = /low.?memory|\blmkd?\b|oom[_ -]?(kill|reaper)|outofmemory|out of memory|trim.?memory|StrongClear/i;
  return entries.filter(row => (!pid.trim() || row.pid === pid.trim()) && row.tag.toLowerCase().includes(tagTerm) &&
    (!minLevel || (row.level && levels.indexOf(row.level) >= levels.indexOf(minLevel))) &&
    (!term || row.raw.toLowerCase().includes(term)) && (preset === 'crash' ? crash.test(row.raw) : preset === 'memory' ? memory.test(row.raw) : true));
}
