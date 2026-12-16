import { useState } from 'react';
import { AppDialog } from './AppDialog';

const labels = { frames: '性能帧', screens: '截图（含内存缩略图）', snapshots: '内存快照', pss: 'PSS', energy: '能耗' } as const;
export type ExportSelection = Record<keyof typeof labels, boolean> & { thumbnailsOnly?: boolean };
const keys = Object.keys(labels) as (keyof typeof labels)[];

export function ExportDataDialog({ available, onSave, onClose }: {
  available: ExportSelection; onSave: (selection: ExportSelection) => void; onClose: () => void;
}) {
  const [selection, setSelection] = useState(available);
  const requiresMemory = available.thumbnailsOnly && !selection.snapshots && !selection.pss;
  const active = requiresMemory ? { ...selection, screens: false } : selection;
  return <AppDialog title="选择 UPAC 导出数据" open onClose={onClose}>
    <div className="upac-export-types">{keys.map(key => <label key={key}>
      <input type="checkbox" checked={active[key]} disabled={!available[key] || (key === 'screens' && requiresMemory)} onChange={event => {
        const checked = event.currentTarget.checked;
        setSelection(previous => ({ ...previous, [key]: checked }));
      }} /> {key === 'screens' && available.thumbnailsOnly ? '内存缩略图（随快照或 PSS 保存）' : labels[key]}{!available[key] && <small className="dim">（无数据）</small>}
    </label>)}</div>
    <div className="upac-export-actions"><button className="btn" onClick={onClose}>取消</button>
      <button className="btn" disabled={!keys.some(key => active[key])} onClick={() => onSave(active)}>选择保存位置…</button>
    </div>
  </AppDialog>;
}
