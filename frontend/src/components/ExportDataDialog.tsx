import { useState } from 'react';
import { FileBox, Files, RotateCcw } from 'lucide-react';
import type { ExportSelection, UPACExportInfo } from '../../bindings/unityperf/services/models';
import { AppDialog } from './AppDialog';

type Track = keyof ExportSelection;
type NameKey = Track | 'combined';
type Edits = Partial<Record<NameKey, string>>;
const labels = { frames: '性能帧', snapshots: '内存快照', pss: '进程内存（PSS）', energy: '功耗', gpu: 'GPU 硬件计数器', screens: '游戏截图', logs: 'Unity 日志' };
const tracks = Object.keys(labels) as Track[];
const names = { snapshots: '内存', energy: '功耗', gpu: 'GPU硬件', frames: '性能帧', pss: 'PSS', screens: '截图', logs: 'Unity日志' };
const modeKey = 'unityperf.export.mode';

export interface ExportPlan {
  selection: ExportSelection;
  split: boolean;
  files: string[];
  keys: NameKey[];
  splitNames: Record<string, string>;
}

function savedMode() {
  try { return localStorage.getItem(modeKey) === 'split'; }
  catch { return false; }
}

function energyLength(ms: number, count: number) {
  const seconds = Math.round(ms / 1000);
  if (!seconds) return `${count} 个样本`;
  if (seconds < 60) return `${seconds} 秒`;
  return `${Math.floor(seconds/60)} 分 ${seconds%60} 秒`;
}

function fileStem(input: string) {
  return input.trim().replace(/(?:\.upac)+$/i, '').trim();
}

function nameError(file: string, files: string[]) {
  const stem = file.slice(0, -5);
  if (!stem) return '请输入文件名';
  if (/[<>:"/\\|?*\x00-\x1f]/.test(stem)) return '文件名不能包含路径或以下字符  < > : " / \\ | ? *';
  if (stem.endsWith('.')) return '文件名不能以句点结尾';
  if (/^(?:con|prn|aux|nul|conin\$|conout\$|(?:com|lpt)[1-9¹²³]) *($|\.)/i.test(stem)) return '请避开 Windows 保留名称';
  if (file.length > 255) return '文件名过长，请缩短至 250 个字符以内';
  if (files.filter(other => other.toUpperCase() === file.toUpperCase()).length > 1) return '本次导出的文件名不能重复';
  return '';
}

export function planExport(info: UPACExportInfo, choices: ExportSelection, split: boolean, edits: Edits = {}): ExportPlan {
  const selection = { ...choices };
  if (!info.screens && !selection.snapshots && !selection.pss) selection.screens = false;
  const selected = (Object.keys(names) as Track[])
    .filter(k => selection[k] && (k !== 'screens' || info.screens > 0));
  const keys: NameKey[] = split || !selected.length ? selected : ['combined'];
  const splitNames: Record<string, string> = {};
  const files = keys.map(key => {
    const label = key === 'combined' ? selected.map(k => names[k]).join('+') : names[key];
    const file = fileStem(edits[key] ?? `${label}-${info.stamp}`) + '.upac';
    if (key !== 'combined') splitNames[key] = file;
    return file;
  });
  return { selection, split, files, keys, splitNames };
}

export function ExportDataDialog({ info, onSave, onClose }: {
  info: UPACExportInfo; onSave: (plan: ExportPlan) => void; onClose: () => void;
}) {
  const {available} = info;
  const [choices, setChoices] = useState(available);
  const [split, setSplit] = useState(savedMode);
  const [edits, setEdits] = useState<Edits>({});
  const plan = planExport(info, choices, split, edits);
  const errors = plan.files.map(file => nameError(file, plan.files));
  function rename(key: NameKey, value?: string) {
    setEdits(previous => ({ ...previous, [key]: value }));
  }
  const thumbnailsOnly = available.screens && !info.screens;
  const requiresMemory = thumbnailsOnly && !choices.snapshots && !choices.pss;
  const counts: Record<Track,string> = {
    frames: `${info.frameCount.toLocaleString()} 帧`,
    snapshots: `${info.snapshots} 份`,
    pss: `${info.pss} 次`,
    energy: energyLength(info.energyMs, info.energySamples),
    gpu: energyLength(info.gpuMs, info.gpuSamples),
    screens: `${info.screens || info.thumbnails} 张`,
    logs: `${info.logCount.toLocaleString()} 条`,
  };
  const all = tracks.every(key => !available[key] || choices[key]);
  function switchMode(value: boolean) {
    setSplit(value);
    try { localStorage.setItem(modeKey, value ? 'split' : 'combined'); }
    catch { /* The dialog remains usable without persistent storage. */ }
  }
  function toggleAll() {
    const next = { ...available };
    if (all) for (const key of tracks) next[key] = false;
    setChoices(next);
  }
  return <AppDialog title="导出 UPAC" open onClose={onClose}>
    <div className="switcher upac-mode" role="group" aria-label="导出方式">
      <button type="button" aria-pressed={!split} onClick={() => switchMode(false)}><FileBox size={16}/>组合导出</button>
      <button type="button" aria-pressed={split} onClick={() => switchMode(true)}><Files size={16}/>独立导出</button>
    </div>
    <div className="upac-caption">导出内容
      <button type="button" className="detail-link" onClick={toggleAll} disabled={!tracks.some(key => available[key])}>{all ? '取消全选' : '全选'}</button>
    </div>
    <div className="upac-export-types">
      {tracks.map(key => {
        const name = key === 'screens' && thumbnailsOnly ? '内存缩略图' : labels[key];
        const blocked = key === 'screens' && requiresMemory;
        return <label key={key}>
          <input type="checkbox" aria-label={name} checked={plan.selection[key]} disabled={!available[key] || blocked}
            onChange={event => setChoices({...choices, [key]: event.currentTarget.checked})} />
          {name}<small className="dim">{!available[key] ? '无数据' : blocked ? '需选择内存快照或 PSS' : counts[key]}</small>
        </label>;
      })}
    </div>
    {plan.selection.screens && info.thumbnails > 0 && (choices.snapshots || choices.pss) &&
      <small className="upac-note">内存缩略图随对应的快照或 PSS 保存。</small>}
    {choices.gpu && <small className="upac-note">含 GPU 硬件计数器的 UPAC 需要新版工具打开。</small>}
    {choices.logs && <small className="upac-note">
      {info.logsDropped > 0 && <>超出日志容量，{info.logsDropped} 条未保留。</>}
      日志可能包含历史记录和敏感信息。分享前请核对，含日志的 UPAC 需要新版工具打开。
    </small>}
    <div className="upac-caption">文件预览<small className="dim" aria-live="polite">{plan.files.length} 个文件</small></div>
    <div className="upac-previews" role="list" aria-label="导出文件预览">
      {plan.keys.map((key, i) => {
        const label = key === 'combined' ? '组合' : labels[key];
        const value = edits[key] ?? plan.files[i].slice(0, -5);
        return <div key={key} role="listitem">
          <div className="upac-name-row">
            <label htmlFor={`upac-name-${key}`}>{key === 'combined' ? '文件名' : label}</label>
            <div className="upac-name-field">
              <input id={`upac-name-${key}`} aria-label={`${label}文件名`} type="text" value={value}
                spellCheck={false} autoComplete="off" aria-invalid={!!errors[i]}
                aria-describedby={errors[i] ? `upac-error-${key}` : undefined}
                onChange={event => rename(key, event.currentTarget.value)}
                onBlur={() => { if (value !== fileStem(value)) rename(key, fileStem(value)); }}
                onKeyDown={event => { if (event.key === 'Enter' && !event.nativeEvent.isComposing) event.currentTarget.blur(); }} />
              <span className="dim">.upac</span>
            </div>
            <button type="button" className="tool-icon" aria-label={`恢复${label}默认名称`} title="恢复默认名称"
              disabled={edits[key] === undefined} onClick={() => rename(key)}><RotateCcw size={15}/></button>
          </div>
          {errors[i] && <small role="alert" id={`upac-error-${key}`}>{errors[i]}</small>}
        </div>;
      })}
      {!plan.files.length && <span className="dim">请至少选择一项数据</span>}
    </div>
    <div className="upac-export-actions">
      <button type="button" className="btn" onClick={onClose}>取消</button>
      <button type="button" className="btn primary" disabled={!plan.files.length || errors.some(Boolean)} onClick={() => onSave(plan)}>
        {split ? '选择文件夹…' : '选择保存位置…'}
      </button>
    </div>
  </AppDialog>;
}
