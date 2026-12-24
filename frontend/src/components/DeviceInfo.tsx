import { Info } from 'lucide-react';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import { deviceRows, deviceTitle } from '../lib/deviceInfo';
import type { Status } from '../types';
import { AppDialog } from './AppDialog';

/** 录制所用的设备。点击查看芯片、GPU 等完整信息。 */
export function DeviceInfo({ status }: { status: Status }) {
  const [open, setOpen] = useState(false);
  const title = deviceTitle(status);
  if (!title || !(status.connected || status.sourceFile || status.retained > 0)) return null;
  return (
    <>
      <button type="button" className="device-info" title="查看录制设备" aria-label={`录制设备：${title}`} onClick={() => setOpen(true)}>
        <span>{title}</span><Info size={12} aria-hidden />
      </button>
      {/* 放到顶层，避免继承标题栏小字的样式。 */}
      {createPortal(<AppDialog title="录制设备" open={open} onClose={() => setOpen(false)}>
        <dl className="device-info-list">
          {deviceRows(status).map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
        </dl>
        {!status.phone && <p className="device-info-note">录制时手机没有连接 ADB，只有游戏自己上报的信息。</p>}
      </AppDialog>, document.body)}
    </>
  );
}
