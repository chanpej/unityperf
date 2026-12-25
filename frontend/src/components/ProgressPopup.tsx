import { useState } from 'react';
import { CheckCircle2, CircleAlert, Loader2 } from 'lucide-react';
import { clampPercent, fileBaseName, importProgressLabel } from '../lib/importProgress';
import type { ImportProgressEvent } from '../types';

export interface SaveProgress {
  path: string;
  percent: number | null;
  paths?: string[];
  count?: number;
  /** 没能保存的内容，或文件改存到了别处。 */
  warnings?: string[];
}

interface Props {
  progress: ImportProgressEvent | null;
  save?: SaveProgress | null;
  onReveal?: (path: string) => Promise<void>;
  onClose?: () => void;
}

export function ProgressPopup({ progress, save, onClose, onReveal }: Props) {
  const [revealError, setRevealError] = useState('');
  if (!progress && !save) return null;
  const percent = save ? save.percent : clampPercent(progress?.percent ?? 0);
  const complete = save?.percent === 100;
  const incomplete = !!save?.warnings?.length;
  const title = complete ? (incomplete ? '已保存，但不完整' : '保存完成') : save
    ? (percent === null ? 'Unity 正在导出 .data…' : '正在保存存档…')
    : (progress ? importProgressLabel(progress) : '');
  const fileName = save ? (save.count && save.count > 1 ? `正在导出 ${save.count} 个 UPAC 文件` : fileBaseName(save.path)) : progress?.fileName;

  return (
    <div className="progress-popup-backdrop" data-testid="progress-popup-backdrop">
      <div
        className="progress-popup"
        role="dialog"
        aria-modal="true"
        aria-labelledby="progress-popup-title"
        aria-busy={!complete}
      >
        <div className="progress-popup-head">
          {complete && incomplete ? <CircleAlert size={16} aria-hidden /> : complete ? <CheckCircle2 size={16} aria-hidden /> : <Loader2 size={16} className="progress-popup-spin" aria-hidden />}
          <h2 id="progress-popup-title">{title}</h2>
        </div>
        <div className="progress-popup-body">
          {complete ? (
            <>
              {save?.paths && save.paths.length > 1 ? <>
                <p className="progress-popup-path" role="status">已导出 {save.paths.length} 个文件到 {save.path.slice(0, -fileBaseName(save.path).length)}</p>
                <ul className="upac-saved-files">{save.paths.map(path => <li key={path}>{fileBaseName(path)}</li>)}</ul>
              </> : <p className="progress-popup-path" role="status">{save?.path}</p>}
              {complete && incomplete && <div role="alert" className="progress-popup-warnings">
                <ul>{save?.warnings?.map(warning => <li key={warning}>{warning}</li>)}</ul>
                <p>录制仍保留在程序中，处理后可以重新导出。</p>
              </div>}
              <div className="progress-popup-actions">
                {save && onReveal && <button type="button" className="btn" onClick={async () => {
                  setRevealError('');
                  try { await onReveal(save.path); } catch (error) { setRevealError(String(error)); }
                }}>打开文件夹</button>}
                <button type="button" className="btn primary" onClick={onClose} autoFocus>确定</button>
              </div>
              {revealError && <p role="alert">{revealError}</p>}
            </>
          ) : (
            <>
              {fileName && <p className="progress-popup-file">{fileName}</p>}
              <div className="progress-bar" role="progressbar" aria-label={save ? '保存进度' : '解析进度'}
                aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent ?? undefined}>
                <div className={`progress-bar-fill${percent === null ? ' is-indeterminate' : ''}`}
                  style={percent === null ? undefined : { width: `${percent}%` }} />
              </div>
              {percent !== null && <p className="progress-popup-pct mono">{percent}%</p>}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
