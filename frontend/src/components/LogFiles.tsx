import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowUp, CheckCircle2, ClipboardCopy, FileText, Folder, FolderOpen, Laptop, RefreshCw, Search, Smartphone, X } from 'lucide-react';
import type { LogCopyResult, LogDirectory, LogFileEntry } from '../../bindings/unityperf/services/models';
import { BrowseAndroidLogs, CopyAndroidLogFiles, CopyLocalLogFiles, PreviewAndroidLog, RevealExport } from '../../bindings/unityperf/services/perfservice';
import { formatErrorMessage, isUserCancelled } from '../lib/userCancel';
import './LogFiles.css';

const sources = { mini: '微信小程序', wechat: '微信 XLOG', app: 'App 日志', folder: '自定义目录' } as const;
type Source = keyof typeof sources;
type Props = { phones: { serial: string; model: string }[]; packageId: string; miniGame: boolean };

function formatSize(bytes: number) {
  if (bytes < 1024) return bytes + ' B';
  if (bytes < 1048576) return (bytes / 1024).toFixed(1) + ' KB';
  return (bytes / 1048576).toFixed(2) + ' MB';
}
function parentName(path: string) {
  const parts = path.split('/');
  const id = parts[parts.length - 3];
  return parts[parts.length - 2] === 'miniprogramLog' ? '小程序目录 · ' + id.slice(-6) : '';
}

export function LogFiles({ phones, packageId, miniGame }: Props) {
  const [choice, setChoice] = useState('');
  const serial = phones.find(p => p.serial === choice)?.serial ?? phones[0]?.serial ?? '';
  const [address, setAddress] = useState<{source:Source; path:string}>(
    miniGame ? {source:'mini',path:''} : {source:'app',path:packageId.trim()});
  const [pkg, setPkg] = useState(packageId.trim());
  const [folder, setFolder] = useState('/sdcard/Android/data');
  const [refresh, setRefresh] = useState(0);
  const [loaded, setLoaded] = useState<{key:string; result?:LogDirectory; error?:string}>();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState('');
  const [copying, setCopying] = useState(false);
  const [copied, setCopied] = useState<LogCopyResult>();
  const [error, setError] = useState('');
  const [preview, setPreview] = useState<{entry:LogFileEntry; text?:string; error?:string}>();
  const previewID = useRef(0);
  const key = JSON.stringify([serial, address, refresh]);
  const result = loaded?.key === key ? loaded.result : undefined;
  const busy = !!serial && loaded?.key !== key;
  const source = address.source;

  useEffect(() => {
    let active = true;
    setSelected(new Set()); setFilter(''); setPreview(undefined); setError('');
    previewID.current++;
    if (serial) {
      BrowseAndroidLogs(serial, address.source, address.path).then(data => {
        if (active) setLoaded({key,result:data});
      }).catch(reason => {
        if (active) setLoaded({key,error:formatErrorMessage(reason)});
      });
    }
    return () => { active = false; };
  }, [serial,address,key]);

  function go(next: Source, path = '') {
    if (next === 'folder') setFolder(path);
    setAddress({source:next,path});
    setRefresh(n => n+1);
  }
  function changeSource(next:Source) {
    go(next, next === 'app' ? pkg.trim() : next === 'folder' ? (result?.path || folder) : '');
  }
  const visible = useMemo(() => (result?.entries ?? []).filter(item =>
    item.name.toLowerCase().includes(filter.trim().toLowerCase())),[result,filter]);
  const files = visible.filter(item => !item.directory);
  const all = files.length > 0 && files.every(f => selected.has(f.path));
  function toggle(paths:string[], on:boolean) {
    setSelected(previous => {
      const next = new Set(previous);
      for (const path of paths) { if (on) next.add(path); else next.delete(path); }
      return next;
    });
  }
  async function inspect(entry:LogFileEntry) {
    if (entry.directory) {go('folder',entry.path);return;}
    const request = ++previewID.current;
    setPreview({entry});
    try {
      const text = await PreviewAndroidLog(serial,entry.path);
      if (previewID.current === request) setPreview({entry,text});
    } catch(reason) {
      if (previewID.current === request) setPreview({entry,error:formatErrorMessage(reason)});
    }
  }
  async function copy(paths?:string[]) {
    if (copying || (paths && (!paths.length || !serial))) return;
    setCopying(true); setError(''); setCopied(undefined);
    try {
      const saved = paths ? await CopyAndroidLogFiles(serial,paths) : await CopyLocalLogFiles();
      if (saved.count > 0) setCopied(saved);
    } catch(reason) {
      if (!isUserCancelled(reason)) setError(formatErrorMessage(reason));
    } finally { setCopying(false); }
  }
  const message = error || (loaded?.key===key && loaded.error);
  return <section className="logfiles" aria-label="日志文件浏览器">
    <div className="logfiles-toolbar">
      <Smartphone size={17} aria-hidden/>
      <select aria-label="日志设备" value={serial} disabled={copying || !phones.length} onChange={e=>setChoice(e.target.value)}>
        {!phones.length && <option value="">无在线设备</option>}
        {phones.map(p=><option key={p.serial} value={p.serial}>{p.model || 'Android'} · {p.serial}</option>)}
      </select>
      <div className="switcher" role="group" aria-label="文件来源">
        {(Object.keys(sources) as Source[]).map(id=><button key={id} aria-pressed={id===source}
          disabled={copying} onClick={()=>changeSource(id)}>{sources[id]}</button>)}
      </div>
      <button className="btn" onClick={()=>copy()} disabled={copying}><Laptop size={15}/>从电脑选文件</button>
    </div>
    <div className="logfiles-toolbar logfiles-path">
      <button className="tool-icon" title="上一级" aria-label="上一级" disabled={!result?.parent || copying}
        onClick={()=>go('folder',result!.parent)}><ArrowUp size={16}/></button>
      {source==='app' && <form onSubmit={e=>{e.preventDefault();go('app',pkg.trim());}}>
        <input className="input" aria-label="日志应用包名" placeholder="应用包名，留空自动识别前台 App" value={pkg}
          onChange={e=>setPkg(e.target.value)}/>
        <button className="btn" disabled={!serial || copying}>打开</button>
        <button type="button" className="btn" disabled={!serial || copying} onClick={()=>{setPkg('');go('app');}}>前台 App</button>
      </form>}
      {source==='folder' ? <form onSubmit={e=>{e.preventDefault();go('folder',folder.trim());}}>
        <input className="input" aria-label="手机日志目录" placeholder="/sdcard/Android/data/包名/files/log" value={folder}
          onChange={e=>setFolder(e.target.value)} />
        <button className="btn" disabled={!serial || !folder.trim() || copying}>打开目录</button>
      </form> : <div className="logfiles-location" title={result?.path}>
        {result?.path}{result && source==='mini' ? '/*/miniprogramLog' : ''}
      </div>}
      <button className="tool-icon" disabled={!serial || busy || copying} title="刷新目录" aria-label="刷新目录" onClick={()=>setRefresh(v=>v+1)}><RefreshCw size={16}/></button>
    </div>
    <div className="logfiles-toolbar">
      <label className="logfiles-filter"><Search size={15}/><input type="search" aria-label="筛选日志文件" placeholder="筛选文件名" value={filter} onChange={e=>setFilter(e.target.value)}/></label>
      <span className="logfiles-muted">{files.length} 个文件</span>
      {selected.size>0 && <button className="detail-link" onClick={()=>setSelected(new Set())}>取消选择</button>}
      <button className="btn primary" disabled={copying || !selected.size || !result} onClick={()=>copy([...selected])}>
        <ClipboardCopy size={15}/>复制选中{selected.size>0 ? `（${selected.size}）` : ''}
      </button>
    </div>
    {message && <div role="alert">{message}</div>}
    <div className="logfiles-body">
      <div className="logfiles-scroll">
        <table aria-label="手机日志文件"><thead><tr>
          <th><input type="checkbox" aria-label="全选当前列表" checked={all} disabled={!files.length} onChange={e=>toggle(files.map(f=>f.path),e.target.checked)}/></th>
          <th>名称</th><th>修改时间 ↓</th><th>大小</th><th>操作</th>
        </tr></thead><tbody>{visible.map(item=><tr key={item.path} data-picked={selected.has(item.path)||preview?.entry.path===item.path}>
          <td>{!item.directory && <input type="checkbox" aria-label={'选择 '+item.name} checked={selected.has(item.path)} onChange={e=>toggle([item.path],e.target.checked)}/>}</td>
          <td><button className="logfiles-name" disabled={copying} onClick={()=>inspect(item)} title={item.path}>
            {item.directory ? <Folder size={17}/> : <FileText size={17}/>}
            <span>{item.name}{source==='mini' && <small>{parentName(item.path)}</small>}</span>
          </button></td>
          <td>{new Date(item.modified).toLocaleString('zh-CN',{hour12:false})}</td>
          <td>{item.directory?'—':formatSize(item.size)}</td>
          <td>{item.directory?<button className="detail-link" onClick={()=>inspect(item)} disabled={copying}>进入目录</button>:
            <button className="detail-link" onClick={()=>copy([item.path])} disabled={copying}><ClipboardCopy size={14}/>复制文件</button>}</td>
        </tr>)}</tbody></table>
        {!visible.length && <p className="overview-note">{!serial?'连接已授权的 Android 设备，或从电脑选择文件。':busy?'正在读取目录…':message?'请检查上方目录或切换文件来源。':filter?'没有匹配的文件':'此目录暂无日志文件'}</p>}
      </div>
      {preview && <aside>
        <div><b title={preview.entry.path}>{preview.entry.name}</b>
          <button className="tool-icon" aria-label="关闭预览" onClick={()=>{previewID.current++;setPreview(undefined);}}><X size={16}/></button></div>
        <small>{preview.entry.size>65536?'预览末尾 64 KB · ':''}{formatSize(preview.entry.size)}</small>
        <pre>{preview.error ?? (preview.text===undefined?'正在读取…':preview.text || '空文件')}</pre>
        <button className="btn" disabled={copying} onClick={()=>copy([preview.entry.path])}><ClipboardCopy size={15}/>复制原文件</button>
      </aside>}
    </div>
    <div className="logfiles-feedback" role="status">
      {copying?'正在准备文件，请稍候…':copied?<><CheckCircle2 size={16}/>已复制 {copied.count} 个文件，在聊天窗口按 Ctrl+V 粘贴。
        <button className="detail-link" onClick={()=>RevealExport(copied.firstPath).catch(e=>setError(formatErrorMessage(e)))}><FolderOpen size={15}/>打开所在位置</button></>
        :'点击文件名预览文本。复制后可在支持粘贴文件的聊天软件里按 Ctrl+V，手机原件会保留。'}
    </div>
  </section>;
}