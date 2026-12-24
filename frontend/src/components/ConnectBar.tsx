import { useState } from 'react';
import { Trash2, Unplug, Usb } from 'lucide-react';
import type { Status } from '../types';

import { formatErrorMessage } from '../lib/userCancel';
import { readSetting, writeSetting, type ConnectionMode } from '../lib/connectionPreferences';

interface Props {
  mode: ConnectionMode;
  onConnectPhoneIP?: (ip: string) => Promise<void>;
  onModeChange: (mode: ConnectionMode) => void;
  phones?: { ip: string; endpoint: string; error: string; devices: { serial: string; model: string; brand: string; android: string; sdk: string; abi: string; screen: string; memory: string; ip: string; endpoint: string }[] };
  status: Status;
  busy: boolean;
  packageId: string;
  onPackageIdChange: (value: string) => void;
  onDisconnect: () => void;
  /** 断开请求已发出，等待完成。断开不受 busy 限制，其他操作卡住时也能执行。 */
  disconnecting?: boolean;
  onUSB: () => void;
  onDirect?: (host: string) => void;
  onAutoconnect?: () => void;
  autoconnectAddresses?: string[];
  onClear: () => void;
  onFrameDebugger?: () => void;
  onMemory?: () => void;
  onADBLogs?: () => void;
  onUnityLogs?: () => void;
}

/** 顶部连接工具栏：USB、手机 IP 直连和小游戏监听。 */
export function ConnectBar({
  status,
  busy,
  packageId,
  phones, mode, onModeChange, onConnectPhoneIP, onPackageIdChange,
  onDisconnect, disconnecting = false,
  onUSB,
  onDirect,
  onAutoconnect,
  autoconnectAddresses,
  onClear,
  onFrameDebugger, onMemory, onUnityLogs, onADBLogs,
}: Props) {
  const [showPhones, setShowPhones] = useState(false);
  const [connectPhoneIP, setConnectPhoneIP] = useState(() => readSetting('connectPhoneIP') ?? '');
  const [applyingIP, setApplyingIP] = useState(false);
  const [feedback, setFeedback] = useState<{ error: boolean; text: string }>();
  const [manualIP, setDeviceIP] = useState(() => readSetting('appIP'));
  const deviceIP = manualIP ?? phones?.ip ?? '';
  const unityLabel = status.device.unityVersion === '' ? 'Unity 未知' : `Unity ${status.device.unityVersion}`;
  const auto = status.transport === 'autoconnect';
  const connecting = !!status.connecting && !status.connected;
  const live = status.connected || !!status.reconnecting || connecting;
  const canUSB = mode === 'app' && !live;
  const canConnect = packageId.trim() !== '' && !busy && canUSB;
  const addressLabel = autoconnectAddresses?.join(' / ') || '暂无 IPv4';
  const address = autoconnectAddresses && (
    <span className="autoconnect-address mono" title={`本机 IP ${addressLabel}`}>
      本机 IP <span>{addressLabel}</span>
    </span>
  );

  return (
    <div className="connect-bar">
      <div className="connection-modes" role="group" aria-label="连接模式">
        <button type="button" disabled={busy} aria-pressed={mode === 'mini'} onClick={() => onModeChange('mini')}>小程序</button>
        <button type="button" disabled={busy} aria-pressed={mode === 'app'} onClick={() => onModeChange('app')}>App</button>
      </div>
      {mode === 'app' && <input
        className="input package-id-input"
        value={packageId}
        onChange={(e) => onPackageIdChange(e.target.value)}
        placeholder="com.company.game"
        aria-label="应用包名"
        title="Android 应用包名，用于 adb forward 到 localabstract:Unity-{包名}"
        spellCheck={false}
        disabled={busy}

      />}
      {live ? (
        <>
          <span className={`conn-dot ${status.connected ? 'on' : 'wait'}`} aria-hidden />
          <span className="conn-info">
            {connecting ? '正在连接…' : status.reconnecting && !status.connected
              ? (auto ? '等待小游戏连接 · WebSocket 37100' : '等待游戏恢复')
              : status.device.deviceName}
            {connecting ? '' : status.transport === 'adb' ? ' · USB' : status.transport === 'tcp' ? ' · 局域网' : ''}
            {!connecting && (!auto || status.connected) && (
              <>
                {' · '}
                <span
                  className={status.unitySupported ? undefined : 'unity-unsupported'}
                  title={status.unitySupported ? undefined : '仅官方支持 Unity 2022 Development Build'}
                >
                  {unityLabel}
                </span>
              </>
            )}
          </span>
          {auto && !connecting && address}
          {auto && !connecting ? (
            <button type="button" className="btn minigame-listener-button" disabled={disconnecting} onClick={onDisconnect}
              title={status.connected ? '断开小游戏并关闭 WebSocket 37100，已录数据保留' : '关闭 WebSocket 37100，不再接收小游戏连接'}>
              {status.connected ? '断开小游戏并停止监听' : '关闭小游戏监听'}
            </button>
          ) : (
            <button type="button" className="btn" disabled={disconnecting} onClick={onDisconnect} title={connecting ? '放弃正在建立的连接' : '断开后已录数据保留'}>
              <Unplug size={16} aria-hidden /> {disconnecting ? '正在断开…' : connecting ? '取消连接' : '断开连接'}
            </button>
          )}
        </>
      ) : (
        <>
          <span className="conn-dot" aria-hidden />
          {mode === 'mini' && onAutoconnect && (
            <>
              <button type="button" className="btn minigame-listener-button" disabled={busy} onClick={onAutoconnect}
                title="监听 WebSocket 37100，接收 Autoconnected Player 实时采样">
                开启小游戏监听
              </button>
              {address}
            </>
          )}
        </>
      )}
      {canUSB && (
        <button
          type="button"
          className="btn primary"
          disabled={!canConnect}
          onClick={onUSB}
          title="USB 连接（adb forward 到 localabstract:Unity-{包名}）"
          aria-label="USB 连接"
        >
          <Usb size={16} aria-hidden /> USB 连接
        </button>
      )}
      {onDirect && canUSB && (
        <form className="direct-connect" onSubmit={(event) => {
          event.preventDefault();
          const host = deviceIP.trim();
          if (host && !busy) onDirect(host);
        }}>
          <input className="input host" value={deviceIP} onChange={(event) => { setDeviceIP(event.target.value); writeSetting('appIP', event.target.value); }}
            placeholder="手机 IP" aria-label="手机 IP" spellCheck={false} disabled={busy} />
          <button type="submit" className="btn" disabled={busy || !deviceIP.trim()}>IP 直连</button>
        </form>
      )}
      {mode === 'mini' && onConnectPhoneIP && <details className="phone-details"><summary>Connect App</summary>
        <form className="phone-panel" onSubmit={async e => {
          e.preventDefault();
          if (applyingIP || busy) return;
          const ip = connectPhoneIP.trim();
          setApplyingIP(true);
          setFeedback(undefined);
          try {
            await onConnectPhoneIP(ip);
            setConnectPhoneIP(ip);
            setFeedback({ error: false, text: ip ? `已应用手机 IP ${ip}` : '已清除指定 IP，允许 Connect App 自动连接' });
          } catch (reason) {
            setFeedback({ error: true, text: formatErrorMessage(reason) });
          } finally {
            setApplyingIP(false);
          }
        }}>
          <label>Connect App 手机 IP <input className="input" placeholder="可选，留空自动连接" value={connectPhoneIP} disabled={busy || applyingIP} onChange={e => { setConnectPhoneIP(e.target.value); setFeedback(undefined); }} /></label>
          <button type="submit" className="btn" disabled={busy || applyingIP}>{applyingIP ? '正在应用…' : '应用'}</button>
          {feedback && <p role={feedback.error ? 'alert' : 'status'}>{feedback.text}</p>}
          <p>默认自动接收 Connect App。只想接收某台手机时可填写其 IP。手机端目标填写本机 IP，端口 37100。</p>
        </form></details>}
      <details className="phone-details" onToggle={event => setShowPhones(event.currentTarget.open)}><summary>手机信息</summary>{showPhones && <div className="phone-panel">
        {status.connected && <p>当前 Player · {status.device.deviceName} {status.device.deviceModel} {phones?.ip} · {status.device.os} · Unity {status.device.unityVersion || '未知'} · 应用 {status.device.appVersion || '未知'}</p>}
        {phones?.devices.map(phone => <section key={phone.serial}>
          <strong>{phone.brand} {phone.model || 'Android 手机'}</strong>
          <div>ADB 设备　{phone.serial}</div><div>Wi-Fi IP　{phone.ip || '未知'}</div>
          <div>无线 ADB 地址　{phone.endpoint || '未知'}</div><div>Android　{phone.android || '未知'}（API {phone.sdk || '未知'}）</div>
          <div>CPU 架构　{phone.abi || '未知'}</div><div>屏幕　{phone.screen || '未知'}</div><div>总内存　{phone.memory || '未知'}</div>
        </section>)}
        {!phones?.devices.length && <p>{phones?.error || '暂无在线 ADB 手机'}</p>}
      </div>}</details>
      <div className="connect-bar-spacer" />
      {onUnityLogs && <button type="button" className="btn" onClick={onUnityLogs}>Unity 日志</button>}
      {onMemory && <button type="button" className="btn" onClick={onMemory}>Memory Profile</button>}
      {onFrameDebugger && <button type="button" className="btn" onClick={onFrameDebugger}>Frame Debugger</button>}
      {onADBLogs && <button type="button" className="btn" onClick={onADBLogs}>ADB 日志</button>}
      <span className="frame-counter mono" title="累计采集帧数">
        {status.totalFrames.toLocaleString()} 帧
      </span>
      <button type="button" className="btn ghost" onClick={onClear} title="清空数据" aria-label="清空数据">
        <Trash2 size={16} aria-hidden />
      </button>
    </div>
  );
}
