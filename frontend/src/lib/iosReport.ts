// Modern .ips files often have a JSON metadata line and a separate JSON body.
// Keep the original text available even for unrecognised or truncated files.
type Dict = Record<string, unknown>;
function object(value: unknown): Dict {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Dict : {};
}
function parse(text: string) {
  try { return object(JSON.parse(text)); } catch { return {}; }
}
function scalar(...values: unknown[]) {
  const item = values.find(x => (typeof x === 'string' && x) || typeof x === 'number');
  return item == null ? '' : String(item);
}
function array(value: unknown): unknown[] { return Array.isArray(value) ? value : []; }

export function reportKind(name: string) {
  if (/jetsamevent/i.test(name)) return '内存压力';
  if (/panic/i.test(name)) return '系统崩溃';
  if (/\.hang$|\.spin$/i.test(name)) return '卡死';
  return '诊断报告';
}

export function summarizeIOSReport(text: string, name: string) {
  const raw = text.trim();
  const line = raw.indexOf('\n');
  const first = line > 0 ? parse(raw.slice(0,line)) : {};
  const body = Object.keys(first).length ? parse(raw.slice(line+1)) : parse(raw);
  const exception = object(body.exception);
  const termination = object(body.termination);
  const threads = array(body.threads);
  const fault = typeof body.faultingThread === 'number' ? body.faultingThread :
    threads.findIndex(thread=>object(thread).triggered === true);
  const images = array(body.usedImages);
  const frames = array(object(threads[fault]).frames).map((entry,i)=>{
    const frame = object(entry);
    const image = object(images[Number(frame.imageIndex)]);
    const offset = typeof frame.imageOffset === 'number' ? ' + 0x'+frame.imageOffset.toString(16) : '';
    return [i,scalar(image.name,'未知模块'),frame.symbol ?
      scalar(frame.symbol)+(frame.symbolLocation ? ' + '+scalar(frame.symbolLocation) : '') : offset.trim()].join('  ');
  });
  const jetsam = array(body.processes).map(object).filter(p=>p.reason && p.reason!=='none')
    .map(p=>[scalar(p.name),scalar(p.reason)].filter(Boolean).join(' · '));
  const legacy = (key:string) => raw.match(new RegExp('^'+key+':\\s*(.+)$','mi'))?.[1]?.trim() || '';
  const fields = [
    ['进程',scalar(body.procName,first.app_name,first.name,legacy('Process'))],
    ['发生时间',scalar(body.captureTime,first.timestamp,body.timestamp,legacy('Date/Time'))],
    ['版本',scalar(first.app_version,object(body.bundleInfo).CFBundleShortVersionString,legacy('Version'))],
    ['异常',[scalar(exception.type,legacy('Exception Type')),scalar(exception.signal)].filter(Boolean).join(' · ')],
    ['终止原因',[scalar(termination.namespace),scalar(termination.code),scalar(termination.indicator,legacy('Termination Reason'))].filter(Boolean).join(' · ')],
    ['崩溃线程',fault >= 0 ? '#'+fault : legacy('Triggered by Thread') || legacy('Crashed Thread')],
    ['内存压力记录',jetsam.join(' / ')],
  ].filter(([,value])=>value);
  return {fields,frames,kind: jetsam.length ? '内存压力' : exception.type ? '应用崩溃' : reportKind(name)};
}
