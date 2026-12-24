import { AppDialog } from './AppDialog';

interface Props {
  open: boolean;
  onClose: () => void;
  onSave: () => void;
  onDiscard: () => void;
}

/** 新建连接前提醒：当前录制还没保存。 */
export function UnsavedDialog({ open, onClose, onSave, onDiscard }: Props) {
  return (
    <AppDialog title="当前录制还没保存" open={open} onClose={onClose}>
      <p>开始新连接会清空当前录制，没连上也一样。建议先保存，再重新连接。</p>
      <div className="upac-export-actions" style={{ marginTop: 18 }}>
        <button type="button" className="btn" onClick={onClose}>取消</button>
        <button type="button" className="btn" onClick={onDiscard}>不保存，继续连接</button>
        <button type="button" className="btn primary" autoFocus onClick={onSave}>先保存</button>
      </div>
    </AppDialog>
  );
}
