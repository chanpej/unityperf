import { useEffect, useRef, useState } from 'react';
import { Copy, MonitorSmartphone, Radio, Smartphone, Unplug } from 'lucide-react';
import type { DeviceGames, IPhoneList, LANGame } from '../../bindings/unityperf/services/models';
import { copyText } from '../lib/clipboard';
import { connectRows, phoneRows, type ConnectRow, type PhoneList } from '../lib/connectTargets';
import { readSetting, writeSetting } from '../lib/connectionPreferences';
import { formatErrorMessage } from '../lib/userCancel';
import type { Status } from '../types';
import './ConnectPage.css';

interface Props {
  status: Status;
  /** 有其他操作在进行，暂时不能发起连接。断开不受影响。 */
  busy: boolean;
  disconnecting: boolean;
  phones?: PhoneList;
  packageId: string;
  addresses: string[];
  findDeviceGames: () => Promise<DeviceGames[]>;
  findLANGames: () => Promise<LANGame[]>;
  findIPhones: () => Promise<IPhoneList>;
  onConnectIPhone: (serial: string) => void;
  onConnectADB: (serial: string, packageId: string) => void;
  onConnectIP: (host: string, port: number) => void;
  onListen: () => void;
  onDisconnect: () => void;
  onDisconnectWireless: (serial: string) => void;
  closingWireless: string;
  onConnectPhoneIP: (ip: string) => Promise<void>;
}

/** 反复执行查找，上一次结束后再等一会儿。停用时保留最近的结果。 */
function usePolled<T>(find: () => Promise<T[]>, enabled: boolean, pause: number) {
  const [items, setItems] = useState<T[]>([]);
  const [error, setError] = useState('');
  const [searched, setSearched] = useState(false);
  const findRef = useRef(find);
  findRef.current = find;
  useEffect(() => {
    if (!enabled) return;
    let stopped = false;
    let timer: number;
    const run = async () => {
      try {
        const found = await findRef.current();
        if (stopped) return;
        setItems(found);
        setError('');
      } catch (reason) {
        if (stopped) return;
        setItems([]);
        setError(formatErrorMessage(reason));
      }
      setSearched(true);
      timer = window.setTimeout(run, pause);
    };
    void run();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [enabled, pause]);
  return { items, error, searched };
}

export function ConnectPage(props: Props) {
  const { status, disconnecting, phones, onDisconnect } = props;
  const listening = !!status.reconnecting && status.transport === 'autoconnect' && !status.connected;
  const connecting = !!status.connecting && !status.connected;
  const occupied = !listening && (status.connected || connecting || !!status.reconnecting);
  const device = usePolled(props.findDeviceGames, !occupied, 3000);
  const lan = usePolled(props.findLANGames, !occupied, 1500);
  // 刚插线时 Apple 服务会晚几秒列出手机，连续两次都没有才提示。
  const missed = useRef(0);
  const apple = usePolled(async () => {
    const list = await props.findIPhones();
    missed.current = list.detected && !list.devices?.length ? missed.current + 1 : 0;
    return [{ ...list, missed: missed.current >= 2 }];
  }, !occupied, 3000).items[0];
  const rows = occupied ? phoneRows(phones) : connectRows(phones, device.items, lan.items, apple?.devices ?? []);
  const adbError = device.error || phones?.error;

  return (
    <div className="connect-page">
      {occupied && <CurrentDevice status={status} connecting={connecting} disconnecting={disconnecting} onDisconnect={onDisconnect} />}

      <section className="connect-section" aria-label="发现的游戏">
        <h2><MonitorSmartphone size={17} aria-hidden />{occupied ? '手机' : '发现的游戏'}
          <small>{occupied ? '断开当前设备后可以连接其他游戏' : '自动刷新'}</small></h2>
        {rows.map((row) => <GameRow key={row.key} row={row} {...props} canConnect={!occupied} />)}
        {rows.length === 0 && <p className="connect-empty">{occupied ? '没有通过 ADB 连接的手机' : !device.searched || !lan.searched
          ? '正在查找手机和游戏…'
          : '没有找到游戏。用 USB 连接手机并打开 Unity 2022 Development Build，安卓手机要允许 USB 调试；也可以让手机和电脑接入同一个局域网。'}</p>}
        {adbError && <p className="connect-note" role="alert">ADB 不可用，找不到 USB 连接的安卓手机：{adbError}</p>}
        {!occupied && !apple?.devices?.length && <IPhoneHelp key={apple?.missed ? 'missed' : 'idle'} service={apple?.service} error={apple?.error} missed={!!apple?.missed} />}
      </section>

      {!(occupied && status.transport === 'autoconnect') &&
        <MiniGame {...props} listening={listening} occupied={occupied} />}
      {!occupied && <ManualConnect {...props} />}
    </div>
  );
}

function IPhoneHelp({ service, error, missed }: { service?: boolean; error?: string; missed: boolean }) {
  // Windows 已识别到手机，问题在 Apple 的服务，直接把处理步骤展开。
  if (missed && service) return (
    <details className="connect-more" open><summary role="alert">Windows 已识别到 iPhone，但 Apple 的 USB 服务没有认出它</summary>
      <ol className="connect-steps">
        <li>解锁手机，拔下数据线再重新插上，最好换一个 USB 口。弹出提示时点「信任」。</li>
        <li>还不行，在 Windows 的「服务」里重新启动「Apple Mobile Device Service」。用「Apple 设备」应用的，退出应用再打开。然后重新插线。</li>
        <li>仍然没有出现，重启电脑。</li>
      </ol>
    </details>
  );
  if (missed) return (
    <details className="connect-more" open><summary role="alert">Windows 已识别到 iPhone，但没有检测到 Apple 的 USB 服务</summary>
      <ol className="connect-steps">
        <li>没有安装过的，请安装 iTunes 或「Apple 设备」应用，装好后重新插线。</li>
        <li>已经安装的，打开一次「Apple 设备」应用，或在 Windows 的「服务」里启动「Apple Mobile Device Service」。</li>
      </ol>
    </details>
  );
  return (
    <details className="connect-more"><summary>iPhone 插线后没有出现？</summary>
      <ol className="connect-steps">
        <li>{service === false
          ? <>这台电脑没有检测到 Apple 的 USB 服务。请安装 iTunes 或「Apple 设备」应用，装好后重新插线。</>
          : <>Apple 的 USB 服务在运行，但 Windows 没有识别到 iPhone，请检查数据线和 USB 口。{error}</>}</li>
        <li>解锁 iPhone，在弹出的提示里点「信任」。没有弹出时，换一根能传数据的线或换个 USB 口。</li>
        <li>游戏必须是 Unity 2022 的 Development Build，正式包连不上。连接时让游戏保持在前台。</li>
      </ol>
    </details>
  );
}

function CurrentDevice({ status, connecting, disconnecting, onDisconnect }: Pick<Props, 'status' | 'disconnecting' | 'onDisconnect'> & { connecting: boolean }) {
  const { device } = status;
  const mini = status.transport === 'autoconnect';
  const via = mini ? '微信小游戏' : status.transport === 'adb' ? 'ADB' : status.transport === 'ios' ? 'iPhone USB' : '局域网';
  const label = connecting ? '取消连接' : !status.connected ? '停止重连' : mini ? '断开并停止监听' : '断开连接';
  return (
    <section className="connect-current" aria-label="当前设备">
      <span className={`conn-dot ${status.connected ? 'on' : 'wait'}`} aria-hidden />
      <div className="connect-main">
        <strong>{connecting ? '正在连接…' : status.connected ? device.deviceModel || device.deviceName || '已连接' : '等待游戏恢复'}</strong>
        <small>{connecting ? '手机没有响应时可以取消' : <>
          {via}
          {device.os && ` · ${device.os}`}
          {' · '}<span className={status.unitySupported ? undefined : 'unity-unsupported'}
            title={status.unitySupported ? undefined : '仅支持 Unity 2022 Development Build'}>Unity {device.unityVersion || '版本未知'}</span>
          {device.appVersion && ` · 应用 ${device.appVersion}`}
        </>}</small>
      </div>
      <button type="button" className="btn" disabled={disconnecting} onClick={onDisconnect} title={connecting ? undefined : '已录数据会保留'}>
        <Unplug size={15} aria-hidden />{disconnecting ? '正在断开…' : label}
      </button>
    </section>
  );
}

function GameRow({ row, canConnect, busy, onConnectADB, onConnectIP, onConnectIPhone, onDisconnectWireless, closingWireless }: Props & { row: ConnectRow; canConnect: boolean }) {
  const { target } = row;
  return (
    <div className="connect-row">
      <Smartphone size={24} strokeWidth={1.55} aria-hidden />
      <div className="connect-main" title={row.tooltip}><strong>{row.title}</strong><small>{row.detail}</small></div>
      <span className="connect-badge">{row.badge}</span>
      {row.wireless.map((serial) => <button key={serial} type="button" className="btn" disabled={closingWireless !== ''}
        title={`断开 ${serial}，正在使用它的采集会停止，USB 连接不受影响`} onClick={() => onDisconnectWireless(serial)}>
        {closingWireless === serial ? '正在断开…' : '断开无线 ADB'}
      </button>)}
      {canConnect && target && <button type="button" className={row.uncertain ? 'btn' : 'btn primary'} disabled={busy} aria-label={`连接 ${row.title}`}
        onClick={() => 'host' in target ? onConnectIP(target.host, target.port) : 'iphone' in target ? onConnectIPhone(target.iphone) : onConnectADB(target.serial, target.packageId)}>
        {row.uncertain ? '尝试连接' : '连接'}
      </button>}
    </div>
  );
}

function MiniGame({ addresses, listening, occupied, busy, disconnecting, onListen, onDisconnect, onConnectPhoneIP }: Props & { listening: boolean; occupied: boolean }) {
  const [copied, setCopied] = useState('');
  const copy = async (address: string) => {
    setCopied(await copyText(address) ? `已复制 ${address}` : '复制失败，请手动输入');
  };
  return (
    <section className="connect-section" aria-label="微信小游戏">
      <h2><Radio size={17} aria-hidden />微信小游戏</h2>
      <div className="connect-row">
        <div className="connect-main">
          <strong>{listening ? '正在等待小游戏连接' : '没有在监听'}</strong>
          <small>{listening ? '在手机端填写下面任意一个地址，端口 37100，然后重新进入小游戏' : occupied ? '断开当前设备后可以开始监听' : '开始监听后，小游戏会主动连接到这台电脑'}</small>
        </div>
        {listening
          ? <button type="button" className="btn" disabled={disconnecting} onClick={onDisconnect}>{disconnecting ? '正在停止…' : '停止监听'}</button>
          : !occupied && <button type="button" className="btn" disabled={busy} onClick={onListen}>开始监听</button>}
      </div>
      {listening && <div className="connect-addresses">
        {addresses.map((address) => <button key={address} type="button" className="btn mono" aria-label={`复制 ${address}`} onClick={() => void copy(address)}>
          {address}<Copy size={13} aria-hidden /></button>)}
        {addresses.length === 0 && <span>这台电脑没有可用的局域网地址，请检查网络。</span>}
        <span role="status">{copied}</span>
      </div>}
      <PhoneFilter apply={onConnectPhoneIP} busy={busy} />
    </section>
  );
}

function PhoneFilter({ apply, busy }: { apply: (ip: string) => Promise<void>; busy: boolean }) {
  const [ip, setIP] = useState(() => readSetting('connectPhoneIP') ?? '');
  const [startOpen] = useState(ip !== '');
  const [applying, setApplying] = useState(false);
  const [feedback, setFeedback] = useState<{ error: boolean; text: string }>();
  return (
    <details className="connect-more" open={startOpen}><summary>只接收指定的手机</summary>
      <form onSubmit={async (event) => {
        event.preventDefault();
        if (applying || busy) return;
        const value = ip.trim();
        setApplying(true);
        setFeedback(undefined);
        try {
          await apply(value);
          setIP(value);
          setFeedback({ error: false, text: value ? `只接收 ${value} 的连接` : '已取消限制，接收所有手机' });
        } catch (reason) {
          setFeedback({ error: true, text: formatErrorMessage(reason) });
        } finally {
          setApplying(false);
        }
      }}>
        <input className="input" aria-label="Connect App 手机 IP" placeholder="Connect App 手机 IP，留空不限制" value={ip} disabled={applying}
          onChange={(event) => { setIP(event.target.value); setFeedback(undefined); }} />
        <button type="submit" className="btn" disabled={busy || applying}>{applying ? '正在应用…' : '应用'}</button>
        {feedback && <span role={feedback.error ? 'alert' : 'status'}>{feedback.text}</span>}
      </form>
    </details>
  );
}

function ManualConnect({ busy, packageId, onConnectADB, onConnectIP }: Props) {
  const [pkg, setPkg] = useState(packageId);
  const [ip, setIP] = useState(() => readSetting('appIP') ?? '');
  useEffect(() => setPkg(packageId), [packageId]);
  return (
    <details className="connect-more connect-manual"><summary>找不到游戏？手动输入包名或 IP</summary>
      <form onSubmit={(event) => { event.preventDefault(); if (pkg.trim() && !busy) onConnectADB('', pkg.trim()); }}>
        <input className="input" aria-label="应用包名" placeholder="com.company.game" spellCheck={false} value={pkg} onChange={(event) => setPkg(event.target.value)} />
        <button type="submit" className="btn" disabled={busy || !pkg.trim()}>通过 ADB 连接</button>
        <span>仅限安卓。手机需要用 USB 或无线 ADB 连接，游戏在前台运行</span>
      </form>
      <form onSubmit={(event) => {
        event.preventDefault();
        const host = ip.trim();
        if (!host || busy) return;
        writeSetting('appIP', host);
        onConnectIP(host, 0);
      }}>
        <input className="input" aria-label="手机 IP" placeholder="手机 IP" spellCheck={false} value={ip} onChange={(event) => setIP(event.target.value)} />
        <button type="submit" className="btn" disabled={busy || !ip.trim()}>IP 直连</button>
        <span>路由器屏蔽自动发现时使用，端口自动查找</span>
      </form>
    </details>
  );
}
