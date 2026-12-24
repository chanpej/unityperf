import { FolderOpen, Pause, Play, Radio, Share, Smartphone, ChevronDown, Unplug, BatteryCharging, Scan } from 'lucide-react';
import { EnergyPanel } from './components/EnergyPanel';
import { MemoryCaptureButton, snapshotCaptured } from './components/MemoryCaptureButton';
import { MemoryWindow } from './components/MemoryWindow';
import { ExportDataDialog, type ExportPlan } from './components/ExportDataDialog';
import { FrameDebugger } from './components/FrameDebugger';
import { RenderDocPanel } from './components/RenderDocPanel';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Events, Window } from '@wailsio/runtime';
import { api } from './api';
import { captureDialogs } from './lib/captureDialog';
import { loadPackageId, savePackageId } from './lib/packageIdStorage';
import { createWindowControls } from './lib/window';
import { formatErrorMessage, isUserCancelled } from './lib/userCancel';
import { initialImportProgress } from './lib/importProgress';
import type { ImportProgressEvent, Status } from './types';
import { TitleBar } from './components/TitleBar';
import { MenuBar } from './components/MenuBar';
import { AppDialog } from './components/AppDialog';
import { ErrorPopup } from './components/ErrorPopup';
import { UnsavedDialog } from './components/UnsavedDialog';
import { ProgressPopup, type SaveProgress } from './components/ProgressPopup';
import { ConnectBar } from './components/ConnectBar';
import { FrameTable } from './components/FrameTable';
import { ProfilerView, type FrameFocus } from './components/ProfilerView';
import { StatusBar } from './components/StatusBar';
import { disconnectLabel } from './lib/statusBar';
import { LogFiles } from './components/LogFiles';
import { ADBLogView } from './components/ADBLogView';
import { IOSLogView } from './components/IOSLogView';
import { UnityLogView } from './components/UnityLogView';

const sections = ['概览','多轨','内存','帧调试','功耗','日志'] as const;
type Section = typeof sections[number] | '设备';
const LIVE_REFRESH_MS = 200;
const IDLE_REFRESH_MS = 500;

const emptyStatus: Status = {
  connected: false,
  mode: 'profiler',
  device: { deviceName: '', deviceModel: '', os: '', unityVersion: '', appVersion: '' },
  totalFrames: 0,
  retained: 0,
  unitySupported: false,
  recording: true,
  sourceFile: '',
  deepProfiling: false,
  callStacks: false,
};

const windowControls = createWindowControls(Window as unknown as import('./lib/window').WindowAPI);

import { loadMode, readSetting, writeSetting, type ConnectionMode } from './lib/connectionPreferences';

function App() {
  const [mode, setMode] = useState(loadMode);
  const started = useRef(false);
  const [framesOpen, setFramesOpen] = useState(false);
  const [status, setStatus] = useState<Status>(emptyStatus);
  const [loadRevision, setLoadRevision] = useState(0);
  const [frameFocus, setFrameFocus] = useState<FrameFocus>();
  useEffect(()=>setFrameFocus(undefined),[loadRevision]);
  const [section, setSection] = useState<Section>('概览');
  const [logTab, setLogTab] = useState<'unity'|'adb'|'ios'|'files'>('unity');
  const [frameTab, setFrameTab] = useState<'unity'|'renderdoc'>('unity');
  const [hasEnergy, setHasEnergy] = useState(false);
  const [busy, setBusy] = useState(false);
  const [disconnecting, setDisconnecting] = useState(false);
  const [phonesRevision, setPhonesRevision] = useState(0);
  const [phones, setPhones] = useState<Awaited<ReturnType<typeof api.connectedPhones>>>();
  useEffect(() => {
    let stopped = false;
    let timer: number;
    const load = async () => {
      try { const result = await api.connectedPhones(); if (!stopped) setPhones(result); }
      catch { if (!stopped) setPhones(undefined); }
      if (!stopped) timer = window.setTimeout(load, 8000);
    };
    void load();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [status.connected, status.transport, phonesRevision]);
  const [packageId, setPackageId] = useState(loadPackageId);
  const [autoconnectAddresses, setAutoconnectAddresses] = useState<string[]>([]);
  const [error, setError] = useState('');
  const [importProgress, setImportProgress] = useState<ImportProgressEvent | null>(null);
  const [saveProgress, setSaveProgress] = useState<SaveProgress | null>(null);
  const [exportOptions,setExportOptions] = useState<Awaited<ReturnType<typeof api.exportInfo>> | null>(null);
  const saving = useRef(false);
  const lastRefresh = useRef(0);
  const statusRef = useRef(status);
  const shownLastError = useRef('');
  const importing = useRef(false);
  statusRef.current = status;

  const refresh = useCallback(async () => {
    setStatus(await api.status());
  }, []);

  useEffect(() => {
    refresh().catch(() => {});
    const offTick = api.onTick(() => {
      const now = Date.now();
      const live = statusRef.current.connected && statusRef.current.recording !== false;
      const interval = live ? LIVE_REFRESH_MS : IDLE_REFRESH_MS;
      if (now - lastRefresh.current < interval) return;
      lastRefresh.current = now;
      refresh().catch(() => {});
    });
    const offImport = api.onImportProgress((ev) => {
      if (importing.current) setImportProgress(ev);
    });
    const offExport = api.onExportProgress(({ path, percent }) => {
      setSaveProgress((current) => current?.path === path && current.percent !== null && percent < 100 && percent > current.percent
        ? { ...current, percent } : current);
    });
    return () => {
      offTick();
      offImport();
      offExport();
    };
  }, [refresh]);

  useEffect(() => {
    const le = (status.lastError ?? '').trim();
    if (!le) {
      shownLastError.current = '';
      return;
    }
    if (le !== shownLastError.current) {
      shownLastError.current = le;
      setError(le);
    }
  }, [status.lastError]);

  useEffect(() => {
    let request = 0;
    const refreshAddresses = () => {
      const current = ++request;
      api.autoconnectAddresses().then((addresses) => {
        if (current === request) setAutoconnectAddresses(addresses);
      }).catch(() => {});
    };
    refreshAddresses();
    window.addEventListener('focus', refreshAddresses);
    return () => {
      request++;
      window.removeEventListener('focus', refreshAddresses);
    };
  }, [status.transport]);

  const guard = useCallback(async (fn: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await fn();
      await refresh();
    } catch (e) {
      if (!isUserCancelled(e)) setError(formatErrorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [refresh]);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void guard(async () => {
      await api.setConnectPhoneIP(readSetting('connectPhoneIP') ?? '');
      const current = await api.status();
      if (current.connected || current.reconnecting) {
        const activeMode = current.transport === 'autoconnect' ? 'mini' : 'app';
        setMode(activeMode);
        writeSetting('mode', activeMode);
      } else if (loadMode() === 'mini' && !current.unsaved) {
        await api.startAutoconnect(37100);
      }
    });
  }, [guard]);

  // 不经过 guard：连接或其他操作还没返回时也必须能断开。
  const disconnect = async () => {
    setDisconnecting(true);
    try {
      await api.disconnect();
      await refresh();
    } catch (e) {
      setError(formatErrorMessage(e));
    } finally {
      setDisconnecting(false);
    }
  };
  const [closingADB, setClosingADB] = useState('');
  const disconnectWirelessADB = async (serial: string) => {
    setClosingADB(serial);
    try {
      await api.disconnectWirelessADB(serial);
      await refresh();
      setPhones(await api.connectedPhones());
    } catch (e) {
      setError(formatErrorMessage(e));
    } finally {
      setClosingADB('');
      setPhonesRevision((v) => v + 1);
    }
  };
  const wirelessButton = (serial: string) => <button key={serial} type="button" className="btn" disabled={closingADB !== ''}
    title={`执行 adb disconnect ${serial}，正在使用它的采集会停止，USB 连接不受影响`} onClick={() => void disconnectWirelessADB(serial)}>
    <Unplug size={15} aria-hidden/>{closingADB === serial ? '正在断开…' : '断开无线 ADB'}
  </button>;

  const changeMode = (next: ConnectionMode) => {
    if (next === mode || busy) return;
    void guard(async () => {
      await api.disconnect();
      setMode(next);
      writeSetting('mode', next);
    });
  };

  const onPackageIdChange = useCallback((value: string) => {
    setPackageId(value);
    savePackageId(value);
  }, []);

  const fetchRange = useCallback((offset: number, limit: number) => api.frames(offset, limit), []);
  const getFrame = useCallback((index: number) => api.frameAt(index), []);
  // 调用树可能要从存档现读，文件失效时要提示，不能只显示空白。
  const getHierarchy = useCallback((index: number) => api.frameHierarchy(index).catch((e) => {
    setError(formatErrorMessage(e));
    throw e;
  }), []);
  const getTimeline = useCallback((index: number, frameIndex: number) => api.frameTimeline(index, frameIndex).catch((e) => {
    setError(formatErrorMessage(e));
    throw e;
  }), []);
  const recording = status.recording !== false;
  const [confirmLive, setConfirmLive] = useState(false);
  const onPause = () => {
    if (!status.connected || busy) return;
    if (status.sourceFile) { setConfirmLive(true); return; }
    void guard(() => api.setRecording(!recording));
  };

  const onReturnToLive = () => guard(async () => {
    await api.returnToLive();
    setLoadRevision(v => v + 1);
    navigate('概览');
  });

  const onImport = () => guard(async () => {
    if (saving.current) return;
    const path = await captureDialogs.open();
    if (!path) return;
    importing.current = true;
    setImportProgress(initialImportProgress(path));
    try {
      const count = await api.importCapture(path);
      const tracks = count ? undefined : (await api.exportInfo()).available;
      if (tracks?.snapshots || tracks?.pss) {
        navigate('内存');
      } else if (tracks?.energy) {
        navigate('功耗');
      } else if (tracks?.logs) {
        setLogTab('unity');
        navigate('日志');
      } else if (tracks?.screens) {
        navigate('多轨');
      } else {
        navigate('概览');
      }
      setLoadRevision(current => current + 1);
    } finally {
      importing.current = false;
      setImportProgress(null);
    }
  });
  const saveRecording = (unityData: boolean, plan?: ExportPlan) => {
    if (saving.current || busy) return;
    if (!unityData && !plan) {
      void guard(async () => setExportOptions(await api.exportInfo()));
      return;
    }
    saving.current = true;
    void guard(async () => {
      try {
        const path = plan?.split ? await captureDialogs.pickExportFolder()
          : await captureDialogs.save(unityData ? 'data' : 'upac', plan?.files[0]);
        if (!path) return;
        setExportOptions(null);
        const editor = unityData ? await captureDialogs.pickEditor() : undefined;
        if (unityData && !editor) return;
        setSaveProgress({ path, percent: editor ? null : 0, count: plan?.files.length });
        if (editor) {
          await api.exportUnityData(path, editor);
          setSaveProgress({ path, percent: 100 });
        } else if (plan && exportOptions) {
          const result = await api.exportUPAC(path, plan.selection, plan.split, exportOptions.stamp, exportOptions.revision, plan.splitNames);
          const paths = result.paths ?? [];
          setSaveProgress({ path: paths[0] ?? path, percent: 100, paths });
        }
      } catch (err) {
        setSaveProgress(null);
        throw err;
      } finally {
        saving.current = false;
      }
    });
  };
  const onClear = () => guard(async () => { await api.clear(); setLoadRevision(v => v+1); });
  const onDeepProfiling = (on: boolean) => {
    guard(() => api.setDeepProfiling(on));
  };
  const onCallStacks = (on: boolean) => {
    guard(() => api.setCallStacks(on));
  };
  const showExample = () => guard(async () => {
    await api.openExample();
    setLoadRevision(v => v+1);
    navigate('概览');
  });
  const connect = (fn: () => Promise<unknown>) => guard(async () => {
    await fn();
    setLoadRevision(v => v+1);
    navigate('概览');
  });
  // 新建连接会清空当前录制，有未保存的数据时先让用户决定。
  const [pendingConnect, setPendingConnect] = useState<{ run: () => void } | null>(null);
  const beforeConnect = async (run: () => void) => {
    let unsaved: boolean | undefined;
    try { unsaved = (await api.status()).unsaved; } catch { unsaved = status.unsaved; }
    if (unsaved) setPendingConnect({ run });
    else run();
  };
  const [analysisPage, setAnalysisPage] = useState<'概览'|'多轨'>('概览');
  useEffect(() => {
    const pages = {overview:'概览', tracks:'多轨', memory:'内存', power:'功耗', devices:'设备',
      unity:'帧调试', renderdoc:'帧调试', logs:'日志', adb:'日志', ios:'日志', files:'日志'} as const;
    type Control = FrameFocus & {page?:keyof typeof pages; reset?:boolean; memory?:boolean; gpu?:boolean};
    let active = true;
    let queue = Promise.resolve();
    const off = Events.On('perf:control', (ev: {data:Control}) => {
      // Preserve command order even when a second request arrives before
      // the new capture's frame count makes it through the normal tick.
      queue = queue.then(async()=>{
        const next = await api.status();
        if (!active) return;
        setStatus(next);
        const {page, reset, memory, gpu, index, follow, tab} = ev.data;
        if (reset) {
          setFrameFocus(undefined);
          setLoadRevision(v=>v+1);
          if (next.connected || next.reconnecting) setMode(next.transport==='autoconnect'?'mini':'app');
        }
        if (memory) window.dispatchEvent(new Event(snapshotCaptured));
        if (gpu) window.dispatchEvent(new Event('unityperf-gpu-refresh'));
        if (!page || !Object.prototype.hasOwnProperty.call(pages,page)) return;
        const target = pages[page];
        if (target==='概览' || target==='多轨') {
          setAnalysisPage(target);
          setFrameFocus({index, follow, tab});
        }
        if (page==='renderdoc' || page==='unity') setFrameTab(page);
        if (page==='logs') setLogTab('unity');
        if (page==='adb' || page==='ios' || page==='files') setLogTab(page);
        setSection(target);
      }).catch(reason=>{if(active)setError(formatErrorMessage(reason));});
    });
    return ()=>{active=false;off();};
  },[]);
  const navigate = (next: Section) => {
    if (next === '概览' || next === '多轨') setAnalysisPage(next);
    setSection(next);
  };
  const active = section === '概览' || section === '多轨';
  const deviceName = status.connected ? (status.device.deviceModel || '已连接')
    : status.connecting ? '正在连接…' : status.reconnecting && status.transport !== 'autoconnect' ? '等待游戏恢复' : '设备连接';
  const disconnectAction = disconnectLabel(status);
  const fileTitle = status.sourceFile?.split(/[\\/]/).pop();
  const handleEnergyRead = useCallback(async (start: number, count: number, pos: number) => {
    const view = await api.energy.read(start,count,pos);
    setHasEnergy(view.enabled || view.samples > 0);
    return view;
  }, []);
  const energyAPI = useMemo(() => ({ ...api.energy, read: handleEnergyRead }), [handleEnergyRead]);
  return (
    <div className="app">
      {exportOptions && <ExportDataDialog info={exportOptions} onClose={() => setExportOptions(null)} onSave={plan => saveRecording(false,plan)} />}
      <TitleBar controls={windowControls} title="UnityPerf">
        <div className="title-menu">
      <MenuBar checkUpdate={api.checkUpdate}
        onImport={onImport}
        onExport={() => saveRecording(false)}
        onExportUnityData={() => saveRecording(true)}
        unityDataAvailable={status.hasRaw === true}
        saving={busy}
        onClear={onClear}
        onFrames={() => setFramesOpen(true)}
      />
        </div>
      </TitleBar>
      <div className="workspace-head">
        <div className="session-label">
          <button className="tool-icon" aria-label="打开录制文件" title="打开录制文件" onClick={onImport} disabled={busy}><FolderOpen size={18}/></button>
          <div><strong title={fileTitle || deviceName}>{fileTitle || (status.connected ? deviceName : '性能分析')}</strong>
            <small>{fileTitle ? '离线回放' : status.connected ? recording ? '正在录制' : '已暂停' : status.reconnecting ? '等待连接' : 'Unity 2022'}</small>
          </div>
          {fileTitle && <button type="button" className="btn return-live" disabled={busy} onClick={onReturnToLive}
            title={status.connected ? '退出回放并开始新的实时录制' : '退出回放并回到实时概览'}>
            <Radio size={15} aria-hidden />回到实时
          </button>}
        </div>
        <nav className="switcher main-nav" aria-label="工作区">{sections.map(name=>
          <button key={name} aria-pressed={section===name} onClick={()=>navigate(name)}>{name}</button>)}</nav>
        <div className="quick-actions">
          <button className="quick-device" aria-pressed={section==='设备'} onClick={()=>setSection('设备')} title={deviceName}>
            <Smartphone size={17}/><span>{deviceName}</span><ChevronDown size={13}/>
          </button>
          {disconnectAction && <button type="button" className="btn head-disconnect" disabled={disconnecting} onClick={() => void disconnect()}
            aria-label={disconnectAction} title={status.connecting ? '放弃正在建立的连接' : `${disconnectAction}，已录数据保留`}>
            <Unplug size={15} aria-hidden/><span>{disconnecting ? '正在断开…' : disconnectAction}</span>
          </button>}
          <button className="tool-icon record-action" title={!status.connected?'先连接设备':fileTitle?'开始新的实时录制':recording?'暂停录制':'恢复录制'}
            disabled={busy || !status.connected} onClick={onPause} aria-label={fileTitle?'开始新的实时录制':recording?'暂停录制':'恢复录制'}>
            {status.connected ? recording ? <Pause size={17} fill="currentColor"/> : <Play size={17}/> : <i/>}
          </button>
          <button title="保存 UPAC" className="tool-icon" aria-label="保存 UPAC" disabled={busy} onClick={()=>saveRecording(false)}><Share size={18}/></button>
        </div>
      </div>
      <div className="app-body">
        <div className="app-main">
        {section==='设备' && <section className="workspace-page devices">
          <div className="page-head"><h1>设备连接</h1><span>Unity 2022 Development Build</span></div>
          <ConnectBar onConnectPhoneIP={async ip => { await api.setConnectPhoneIP(ip); writeSetting('connectPhoneIP', ip); }} phones={phones} mode={mode} onModeChange={changeMode}
            status={status}
            busy={busy}
            packageId={packageId}
            onPackageIdChange={onPackageIdChange}
            onDisconnect={() => void disconnect()} disconnecting={disconnecting}
            onUSB={() => void beforeConnect(() => void connect(() => api.connectUSB('', packageId.trim())))}
            onDirect={(host) => void beforeConnect(() => void connect(() => api.connectDirect(host)))}
            onAutoconnect={() => void beforeConnect(() => void guard(async () => {
              await api.startAutoconnect(37100);
              setLoadRevision(v => v+1);
            }))}
            autoconnectAddresses={autoconnectAddresses}
            onClear={onClear}
          />
          <div className="connected-list">
            <h2>在线 ADB 设备 <small>{phones?.devices.length ?? 0}</small></h2>
            {phones?.devices.map(phone=><div key={phone.serial} className="device-line">
              <Smartphone size={29} strokeWidth={1.55}/><div><strong>{phone.brand} {phone.model || phone.serial}</strong><small>Android {phone.android} · {phone.abi}</small></div>
              <div><span>屏幕</span><strong>{phone.screen || '未知'}</strong></div>
              <div><span>无线地址</span><strong>{phone.endpoint || '未知'}</strong></div>
              <div><span>设备标识</span><strong title={phone.serial}>{phone.serial}</strong></div>
              <div className="device-actions">{phones.wireless?.filter(link => link.phone === phone.serial).map(link => wirelessButton(link.serial))}</div>
            </div>)}
            {phones?.wireless?.filter(link => !link.phone).map(link=><div key={link.serial} className="device-line is-offline">
              <Smartphone size={29} strokeWidth={1.55}/><div><strong>{link.serial}</strong><small>无线 ADB · {link.online ? '未读到设备信息' : '离线或未授权'}</small></div>
              <div className="device-actions">{wirelessButton(link.serial)}</div>
            </div>)}
            {!phones?.devices.length && !phones?.wireless?.length && <p>{phones?.error || '暂无在线设备。请连接已授权 USB 调试的手机，或通过局域网直连。'}</p>}
          </div>
        </section>}
        {section==='内存' && <section className="workspace-page memory-page">
          <div className="page-head"><h1>内存快照</h1>
            {!status.sourceFile && <>
              <button className="btn" disabled={busy} onClick={()=>guard(async()=>{
                await api.capturePSS(); window.dispatchEvent(new Event(snapshotCaptured));
              })}>采集 PSS</button>
              <MemoryCaptureButton connected={status.connected} miniGame={mode==='mini'}/>
            </>}
          </div>
          <MemoryWindow embedded/>
        </section>}
        {section==='帧调试' && <section className="workspace-page render-page">
          <div className="page-head"><h1>帧调试</h1><div className="switcher">
            <button aria-pressed={frameTab==='unity'} onClick={()=>setFrameTab('unity')}>Unity</button>
            <button aria-pressed={frameTab==='renderdoc'} onClick={()=>setFrameTab('renderdoc')}>RenderDoc</button>
          </div></div>
          {frameTab==='renderdoc' ? <RenderDocPanel phones={phones?.devices ?? []} packageId={packageId}
            unityBusy={status.connected || !!status.reconnecting} onDevices={()=>setSection('设备')}/>
            : status.connected ? <FrameDebugger connected readDetail={api.renderDetail} capture={api.beginRenderDebug} setLimit={api.setRenderLimit} release={api.endRenderDebug}/>
            : <div className="page-empty"><Scan/><h2>连接 Player 后抓取渲染帧</h2><button className="btn primary" onClick={()=>setSection('设备')}>连接设备</button></div>}
        </section>}
        {section==='功耗' && <section className="workspace-page power-page">
          <div className="page-head"><h1>功耗分析</h1>
            {status.retained>0 && <button className="btn" onClick={()=>navigate('多轨')}>对照性能帧</button>}
          </div>
          <EnergyPanel key={loadRevision} api={energyAPI} start={0} count={0} selected={-1} range={null}
            onRange={()=>{}} onSelect={()=>{}} onWheel={()=>{}} replay={!!status.sourceFile} />
          {!hasEnergy && <div className="page-empty"><BatteryCharging/><h2>{status.sourceFile?'录制中没有能耗样本':'等待功耗采样'}</h2>
            <p>{status.sourceFile?'请选择包含能耗的 UPAC 文件。':'Android 需要无线 ADB 和电池供电，iPhone 需要 USB 连接。'}</p></div>}
        </section>}
        {section==='日志' && <section className="workspace-page log-page">
          <div className="page-head"><h1>日志</h1><div className="switcher">
            <button aria-pressed={logTab==='unity'} onClick={()=>setLogTab('unity')}>Unity 日志</button>
            <button aria-pressed={logTab==='adb'} onClick={()=>setLogTab('adb')}>ADB 日志</button>
            <button aria-pressed={logTab==='ios'} onClick={()=>setLogTab('ios')}>iOS 日志</button>
            <button aria-pressed={logTab==='files'} onClick={()=>setLogTab('files')}>日志文件</button>
          </div></div>
          {logTab==='files' ? <LogFiles phones={phones?.devices ?? []} miniGame={mode==='mini'} packageId={packageId}/>
            : logTab==='ios' ? <IOSLogView/>
            : logTab==='adb' ? <ADBLogView phones={phones?.devices ?? []} read={api.adbLogTail}/>
            : <UnityLogView key={loadRevision} fetchLogs={api.playerLogs} clearLogs={api.clearPlayerLogs}
                replay={!!status.sourceFile} dropped={status.logsDropped} miniGame={status.transport==='autoconnect'}/>}
        </section>}
        <div className="analysis-host" hidden={!active}>
          <ProfilerView suspended={!active} key={loadRevision} focus={frameFocus} energy={api.energy} replay={!!status.sourceFile} miniGame={mode === 'mini'}
            overview={analysisPage==='概览' ? { onExample:showExample,onImport,onAdvanced:()=>navigate('多轨'),
              onConnect:()=>setSection('设备'),connected:status.connected,busy,replay:!!status.sourceFile } : undefined}
            revision={status.totalFrames}
            totalCount={status.retained}
            fetchRange={fetchRange}
            getFrame={getFrame}
            getHierarchy={getHierarchy}
            getTimeline={getTimeline}
            getHeavyProfile={api.frameHeavyProfile}
            getScreenshots={api.screenFilmstrip}
            wirelessAddress={phones?.endpoint} setScreenCapture={api.setScreenCapture} startWireless={api.startWirelessScreenCapture} enableWireless={api.enableWirelessScreenADB}
            recording={recording}
            connected={status.connected}
            deepProfiling={status.deepProfiling === true}
            deepProfilerSupported={status.deepProfilerSupported === true}
            callStacks={status.callStacks === true}
            onClear={onClear}
            onToggleRecord={onPause}
            onPause={onPause}

            onImport={onImport}
            onDeepProfiling={onDeepProfiling}
            onCallStacks={onCallStacks}
          />
        </div>
        </div>
      </div>
      <StatusBar status={status} busy={busy} showProfilerLabel={section==='帧调试' && frameTab==='renderdoc'} />

      <AppDialog title="开始新的实时录制？" open={confirmLive} onClose={()=>setConfirmLive(false)}>
        <p>当前回放将从窗口中清除，磁盘上的录制文件不受影响。</p>
        <div className="upac-export-actions" style={{marginTop:18}}>
          <button className="btn" onClick={()=>setConfirmLive(false)}>取消</button>
          <button className="btn primary" disabled={busy || !status.connected} onClick={()=>{
            setConfirmLive(false);
            void guard(async()=>{ await api.setRecording(true); setLoadRevision(v=>v+1); });
          }}>开始新录制</button>
        </div>
      </AppDialog>
      <UnsavedDialog open={pendingConnect !== null} onClose={() => setPendingConnect(null)}
        onSave={() => { setPendingConnect(null); saveRecording(false); }}
        onDiscard={() => { setPendingConnect(null); pendingConnect?.run(); }} />
      <ErrorPopup message={error} open={error !== ''} onClose={() => setError('')} />
      <ProgressPopup key={saveProgress?.path} onReveal={api.revealExport} progress={importProgress} save={saveProgress} onClose={() => setSaveProgress(null)} />

      <AppDialog title="帧数据" open={framesOpen} onClose={() => setFramesOpen(false)} wide>
        <div className="frames-view">
          <FrameTable totalCount={status.retained} fetchRange={fetchRange} />
        </div>
      </AppDialog>
    </div>
  );
}

export default App;
