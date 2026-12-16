import {useEffect, useMemo, useRef, useState} from 'react';
import {useVirtualizer} from '@tanstack/react-virtual';
import {ClipboardCopy, Copy, Download, FolderOpen, Pause, Play, RefreshCw, Smartphone, Trash2, X} from 'lucide-react';
import {Dialogs} from '@wailsio/runtime';
import {
  StartIOSLogs, StopIOSLogs, IOSLogsAfter, ClearIOSLogs, IOSReports, PreviewIOSReport,
  CopyIOSReport, SaveADBLogText, RevealExport,
} from '../../bindings/unityperf/services/perfservice';
import type {Entry,ReportList} from '../../bindings/unityperf/internal/ioslogs/models';
import type {IOSReportPreview} from '../../bindings/unityperf/services/models';
import {copyText} from '../lib/clipboard';
import {formatErrorMessage,isUserCancelled} from '../lib/userCancel';
import {summarizeIOSReport,reportKind} from '../lib/iosReport';
import './IOSLogView.css';

const presets = {
  all: '全部日志', unity: 'Unity / IL2CPP', wechat: '微信', errors: '错误与故障', crash: '崩溃与内存',
};
function line(row:Entry) {
  return [row.time,row.level,row.process+'['+row.pid+']',row.image,row.category,row.message].filter(Boolean).join('  ');
}
function matches(row:Entry, preset:keyof typeof presets) {
  switch(preset) {
    case 'unity': return /unity|il2cpp|mono\.|playerconnection/i.test(line(row));
    case 'wechat': return /wechat|weixin|com\.tencent\.xin/i.test(line(row));
    case 'errors': return ['ERROR','FAULT'].includes(row.level);
    case 'crash': return /jetsam|memorystatus|memory pressure|watchdog|crash|sig(segv|abrt|bus)|exc_|0x8badf00d|out of memory|exception/i.test(line(row));
    default: return true;
  }
}

export function IOSLogView() {
  const [mode,setMode]=useState<'live'|'reports'>('live');
  return <section className="ios-page" aria-label="iOS 日志">
    <div className="ios-tools ios-top">
      <div className="switcher">
        <button aria-pressed={mode==='live'} onClick={()=>setMode('live')}>实时日志</button>
        <button aria-pressed={mode==='reports'} onClick={()=>setMode('reports')}>崩溃报告</button>
      </div>
      <span className="ios-source"><Smartphone size={15}/>iPhone · USB</span>
    </div>
    {mode==='live' ? <LiveLogs/> : <Reports/>}
  </section>;
}

function LiveLogs() {
  const [revision,restart]=useState(0);
  const [state,setState]=useState('connecting');
  const [rows,setRows]=useState<Entry[]>([]);
  const [picked,pick]=useState<Entry>();
  const [notice,say]=useState(''), [error,fail]=useState('');
  const [dropped,skip]=useState(0);
  const [query,setQuery]=useState(''),[process,setProcess]=useState('');
  const [preset,setPreset]=useState<keyof typeof presets>('all');
  const [paused,pause]=useState(false),[follow,setFollow]=useState(true);
  const frozen=useRef(false);
  const running=useRef<{id:number; cursor:number; epoch:number}>();
  const viewport=useRef<HTMLDivElement>(null);
  function freeze(value:boolean){frozen.current=value;pause(value);}
  useEffect(()=>{
    let active=true, timer=0;
    const stream={id:0,cursor:0,epoch:0};
    running.current=stream;
    setState('connecting');fail('');setRows([]);skip(0);pick(undefined);freeze(false);say('');
    async function poll(){
      if (!active) return;
      if(frozen.current){timer=window.setTimeout(poll,250);return;}
      const epoch=stream.epoch;
      try {
        const result=await IOSLogsAfter(stream.id,stream.cursor);
        if(!active)return;
        const batch=result.rows ?? [];
        if(!frozen.current && epoch===stream.epoch){
          if(batch.length){
            stream.cursor=batch[batch.length-1].id;
            setRows(old=>old.concat(batch).slice(-5000));
          }
          if(result.dropped)skip(old=>old+result.dropped);
          setState(result.state);
          if(result.error)fail(result.error);
          if(result.state==='error' || result.state==='stopped')return;
        }
        timer=window.setTimeout(poll,batch.length>=1000 ? 80 : 450);
      }catch(e){if(active){setState('error');fail(formatErrorMessage(e));}}
    }
    queueMicrotask(async()=>{
      if(!active)return;
      try{
        stream.id=await StartIOSLogs();
        if(!active){await StopIOSLogs(stream.id);return;}
        void poll();
      }catch(e){if(active){setState('error');fail(formatErrorMessage(e));}}
    });
    return ()=>{
      active=false;window.clearTimeout(timer);running.current=undefined;
      if(stream.id)void StopIOSLogs(stream.id).catch(()=>{});
    };
  },[revision]);

  const shown=useMemo(()=>{
    const p=process.trim().toLowerCase(),q=query.trim().toLowerCase();
    return rows.filter(row=>(!p || row.process.toLowerCase().includes(p) || String(row.pid)===p)
      && matches(row,preset) && (!q || line(row).toLowerCase().includes(q)));
  },[rows,process,preset,query]);
  const list=useVirtualizer({count:shown.length,getScrollElement:()=>viewport.current,estimateSize:()=>30,overscan:12});
  useEffect(()=>{
    if(follow && !paused && shown.length && viewport.current)viewport.current.scrollTop=viewport.current.scrollHeight;
  },[shown,follow,paused]);
  async function clear(){
    const stream=running.current;
    if(!stream?.id)return;
    ++stream.epoch;
    try {
      const end=await ClearIOSLogs(stream.id);
      if(stream!==running.current)return;
      ++stream.epoch;stream.cursor=end;setRows([]);pick(undefined);skip(0);say('已清空当前视图');
    }catch(e){say(formatErrorMessage(e));}
  }
  async function copy(text:string){say(await copyText(text)?'已复制日志':'复制失败');}
  async function save(){
    const text=shown.map(line).join('\n');
    try {
      const path=await Dialogs.SaveFile({Title:'导出 iOS 日志',Filename:'ios-'+Date.now()+'.txt',Filters:[{DisplayName:'日志文本',Pattern:'*.txt'}]});
      if(path){await SaveADBLogText(path,text);say('已导出 '+path);}
    }catch(e){if(!isUserCancelled(e))say(formatErrorMessage(e));}
  }
  const ended=state==='error'||state==='stopped';
  return <>
    <div className="ios-tools">
      <select aria-label="日志类型" value={preset} onChange={e=>setPreset(e.target.value as keyof typeof presets)}>
        {Object.entries(presets).map(([v,label])=><option key={v} value={v}>{label}</option>)}
      </select>
      <input className="input ios-process" placeholder="进程名或 PID" aria-label="进程名或 PID" value={process} onChange={e=>setProcess(e.target.value)}/>
      <input className="input ios-grow" placeholder="搜索消息、模块或分类" aria-label="搜索 iOS 日志" type="search" value={query} onChange={e=>setQuery(e.target.value)}/>
      <label><input type="checkbox" checked={follow} onChange={e=>setFollow(e.target.checked)}/>跟随最新</label>
      {ended ? <button className="btn primary" onClick={()=>restart(n=>n+1)}><RefreshCw size={15}/>重新连接</button>
        : <button className="btn" disabled={state==='connecting'} onClick={()=>{freeze(!paused);pick(undefined);}}>{paused?<Play size={14}/>:<Pause size={14}/>}{paused?'继续刷新':'暂停刷新'}</button>}
      <button className="btn" disabled={!rows.length} onClick={clear}><Trash2 size={14}/>清空</button>
      <button className="btn" disabled={!shown.length} onClick={()=>copy(shown.map(line).join('\n'))}><Copy size={14}/>复制结果</button>
      <button className="btn" disabled={!shown.length} onClick={save}><Download size={14}/>导出 TXT</button>
    </div>
    <div className="ios-feedback" role="status">
      <span data-live={!paused && state==='live'}>{ended?'已断开':paused?'已暂停':state==='live'?'接收中':'正在连接…'}</span>
      <span>{shown.length} / {rows.length} 条 · 最近 5,000 条</span>
      {dropped>0 && <span>缓冲区已跳过 {dropped} 条</span>}<span>{notice}</span>
    </div>
    {error && <p role="alert">{error}</p>}
    <div className="ios-live">
      <div className="ios-line ios-columns"><span>时间</span><span>进程 · PID</span><span>级别</span><span>消息</span></div>
      <div className="ios-stream" ref={viewport}>
        {!shown.length && <div className="ios-blank">{rows.length?'没有匹配的日志':ended?'连接后可查看 iPhone 实时输出':state==='live'?'等待设备输出…':'请保持 iPhone 解锁，并在手机上确认信任'}</div>}
        <div style={{height:list.getTotalSize(),position:'relative'}}>
        {list.getVirtualItems().map(({index,start})=>{
          const row=shown[index];
          return <button className="ios-line mono" key={row.id} data-level={row.level}
            aria-pressed={picked===row} style={{transform:'translateY('+start+'px)'}} onClick={()=>{pick(row);freeze(true);}}>
            <span>{row.time}</span><span>{row.process} · {row.pid}</span><span>{row.level}</span><span>{row.message}</span>
          </button>;
        })}</div>
      </div>
    </div>
    {picked && <aside className="ios-detail">
      <div className="ios-tools"><strong className="ios-grow">{picked.process} · {picked.pid}</strong>
        <button className="btn" onClick={()=>copy(line(picked))}>复制此条</button>
        <button className="tool-icon" aria-label="关闭日志详情" onClick={()=>pick(undefined)}><X size={15}/></button></div>
      <pre>{line(picked)}</pre>
    </aside>}
  </>;
}

type Report=IOSReportPreview & {name:string;device?:string};
function Reports(){
  const [catalog,setCatalog]=useState<ReportList>();
  const [busy,setBusy]=useState(false),[reading,setReading]=useState('');
  const [filter,setFilter]=useState(''),[report,setReport]=useState<Report>();
  const [error,fail]=useState(''),[notice,say]=useState(''),[local,setLocal]=useState('');
  const [copying,setCopying]=useState(false);
  const picker=useRef<HTMLInputElement>(null);
  const token=useRef(0);
  const listToken=useRef(0);
  async function refresh(){
    const id=++listToken.current;
    setBusy(true);fail('');setCatalog(undefined);
    if(report?.device){token.current++;setReport(undefined);setReading('');}
    try{
      const files=await IOSReports();
      if(id===listToken.current)setCatalog(files);
    }catch(e){if(id===listToken.current)fail(formatErrorMessage(e));}
    finally{if(id===listToken.current)setBusy(false);}
  }
  useEffect(()=>{
    let active=true;
    queueMicrotask(()=>{if(active)void refresh();});
    return ()=>{active=false;token.current++;listToken.current++;};
  },[]);
  async function open(name:string,file?:File){
    const id=++token.current,device=file?undefined:catalog?.device;
    setReading(name);fail('');setReport(undefined);say('');setLocal('');
    try{
      const result=file?{text:await file.slice(0,2097152).text(),size:file.size,truncated:file.size>2097152}
        :await PreviewIOSReport(device!,name);
      if(id===token.current)setReport({...result,name,device});
    }catch(e){if(id===token.current)fail(formatErrorMessage(e));}
    finally{if(id===token.current)setReading('');}
  }
  async function copyFile(){
    if(!report?.device)return;
    setCopying(true);fail('');say('');setLocal('');
    try{
      const result=await CopyIOSReport(report.device,report.name);
      say('已复制原文件，按 Ctrl+V 粘贴');setLocal(result.firstPath);
    }catch(e){fail(formatErrorMessage(e));}
    finally{setCopying(false);}
  }
  const summary=useMemo(()=>report && summarizeIOSReport(report.text,report.name),[report]);
  const all=catalog?.names ?? [];
  const names=all.filter(name=>name.toLowerCase().includes(filter.trim().toLowerCase()));
  return <>
    <div className="ios-tools">
      <input className="input ios-grow" type="search" aria-label="筛选报告" placeholder="搜索文件名、进程或日期" value={filter} onChange={e=>setFilter(e.target.value)}/>
      <button className="btn" onClick={refresh} disabled={busy||copying||!!reading}><RefreshCw size={14}/>{busy?'正在读取…':'刷新报告'}</button>
      <button className="btn" onClick={()=>picker.current?.click()} disabled={copying}><FolderOpen size={15}/>打开本地报告</button>
      <input ref={picker} hidden type="file" accept=".ips,.synced,.crash,.panic,.hang,.spin,.diag,.log,.txt" aria-label="本地 iOS 报告"
        onChange={e=>{const f=e.target.files?.[0];if(f)void open(f.name,f);e.target.value='';}}/>
    </div>
    {error && <p role="alert">{error}</p>}
    <div className="ios-report-split">
      <div className="ios-files">
        <strong>设备报告 · {names.length}</strong>
        {!names.length && <div className="ios-blank">{busy?'正在读取 iPhone…':all.length?'没有匹配的报告':catalog?'设备没有可用报告':'可打开本地 .ips 或 .crash 文件'}</div>}
        {names.map(name=><button key={name} aria-pressed={!!report?.device && name===report.name} title={name}
          disabled={copying} onClick={()=>open(name)}><b>{name}</b><small>{reportKind(name)}</small></button>)}
      </div>
      <article>
        {report && summary ? <>
          <div className="ios-tools">
            <strong title={report.name} className="ios-grow">{report.name}</strong>
            <button className="btn" onClick={async()=>say(await copyText(report.text)?'已复制预览文本':'复制失败')}>复制文本</button>
            {report.device && <button className="btn primary" disabled={copying} onClick={copyFile}><ClipboardCopy size={14}/>{copying?'复制中…':'复制原文件'}</button>}
          </div>
          <div className="ios-feedback" role="status">{report.device?summary.kind:'本地 · '+summary.kind} · {Math.ceil(report.size/1024)} KiB
            {report.truncated && ' · 仅预览前 2 MiB'}{notice && <span>{notice}</span>}
            {local && <button className="detail-link" onClick={()=>RevealExport(local).catch(e=>fail(formatErrorMessage(e)))}>定位文件</button>}
          </div>
          <div className="ios-scroll">
            {!!summary.fields.length && <dl>{summary.fields.map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>}
            {!!summary.frames.length && <details open><summary>崩溃线程调用栈 · {summary.frames.length}</summary><pre>{summary.frames.join('\n')}</pre></details>}
            <details open={!summary.frames.length}><summary>原始报告</summary><pre>{report.text}</pre></details>
          </div>
        </> : <div className="ios-blank">{reading?'正在读取 '+reading+'…':'选择报告查看异常、终止原因和原始内容'}</div>}
      </article>
    </div>
  </>;
}
