import { useEffect, useId, useLayoutEffect, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { InspectGPUTarget } from '../../bindings/unityperf/services/perfservice';
import type { GPUTarget } from '../../bindings/unityperf/services/models';
import { formatErrorMessage } from '../lib/userCancel';

interface Props {
  phones: {serial: string; model: string; android: string}[];
  packageId: string;
  disabled: boolean;
  onTarget: (target: GPUTarget | undefined) => void;
}

export function GPUTargetPicker({phones, packageId, disabled, onTarget}: Props) {
  const [choice, setChoice] = useState('');
  const [draft, setDraft] = useState('');
  const [request, setRequest] = useState<{pkg: string} | null>({pkg: ''});
  const [target, setTarget] = useState<GPUTarget>();
  const [error, setError] = useState('');
  const suggestions = useId();
  const saved = packageId.trim().replace(/^Unity-/, '');
  const serial = phones.some(p => p.serial === choice) ? choice : '';
  const busy = !!serial && !!request && !target && !error;

  // Once selected, never silently switch to another handset after a disconnect.
  useEffect(() => {
    if (!disabled && !choice && phones.length === 1) setChoice(phones[0].serial);
  }, [phones, choice, disabled]);

  useLayoutEffect(() => {
    let active = true;
    onTarget(undefined);
    setTarget(undefined);
    setError('');
    if (!serial || !request) return;
    async function inspect(pkg: string) {
      if (!active) return;
      try {
        const result = await InspectGPUTarget(serial, pkg);
        if (!active) return;
        if (result.serial !== serial || (pkg && result.packageId !== pkg)) {
          setError('抓帧目标已变化，请重新检测。');
          return;
        }
        setTarget(result);
        onTarget(result);
      } catch (reason) {
        if (active) setError(formatErrorMessage(reason) || '检测失败，请检查 ADB 连接。');
      }
    }
    queueMicrotask(() => void inspect(request.pkg));
    return () => { active = false; };
  }, [serial, request, onTarget]);

  function check(value: string) {
    setRequest({pkg: value.trim()});
  }
  return <div className="gpu-picker">
    <div className="gpu-picker-row">
      <select className="input" aria-label="抓帧设备" value={serial} disabled={disabled || !phones.length}
        onChange={e => {setChoice(e.target.value); check(draft);}}>
        {!serial && <option value="" disabled>{phones.length ? '选择 Android 设备' : '无在线设备'}</option>}
        {phones.map(p => <option key={p.serial} value={p.serial}>
          {p.model || 'Android'}{p.android && ' · Android ' + p.android} · {p.serial}
        </option>)}
      </select>
      <input className="input" aria-label="抓帧应用包名" placeholder="包名，留空自动读取前台应用"
        list={saved ? suggestions : undefined} value={draft} disabled={disabled}
        onChange={e => {setDraft(e.target.value); setRequest(null);}}
        onKeyDown={e => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing && !disabled && serial && !busy) check(draft);
        }}/>
      {saved && <datalist id={suggestions}><option value={saved}>上次连接的应用</option></datalist>}
      <button className="btn" disabled={disabled || !serial || (busy && !draft)}
        onClick={() => {setDraft(''); check('');}}>读取前台</button>
      <button className="btn" disabled={disabled || !serial || busy} title="重新检测抓帧目标"
        onClick={() => check(draft)}><RefreshCw size={14} aria-hidden/>{busy ? '检测中…' : '检测'}</button>
    </div>
    <div className="gpu-picker-result" role={error ? 'alert' : 'status'}>
      {!phones.length ? '请连接 Android 设备，开启 USB 调试并授权这台电脑。'
        : !serial ? '请选择要抓帧的 Android 设备。'
        : !request ? '按 Enter 或点击「检测」确认抓帧目标。'
        : error || (target ? <>
          <strong title={target.activity || target.packageId}>{target.packageId}</strong>
          <span>{target.gpu || 'GPU 未知'}</span>
          <span>API {target.apiLevel}</span>
          {target.abi && <span>{target.abi}</span>}
          <span data-debuggable={target.debuggable}>{target.debuggable ? '可调试' : '不可调试'}</span>
          <span>{target.foreground ? '前台运行' : target.running ? '后台运行' : '未运行'}</span>
        </> : '正在读取应用和 GPU 信息…')}
    </div>
  </div>;
}
