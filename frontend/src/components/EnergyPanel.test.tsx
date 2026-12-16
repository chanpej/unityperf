import { render,screen,fireEvent,waitFor,within } from '@testing-library/react';
import { vi,it,expect } from 'vitest';
import { EnergyPanel } from './EnergyPanel';

it('shows a measured zero, missing component, and interval peak in replay',async()=>{
  const api={processes:vi.fn().mockResolvedValue([{name:'WebContent',pid:12493,bundle:''}]),set:vi.fn(),read:vi.fn().mockResolvedValue({enabled:false,samples:2,bins:[0,0.08137].map(value=>({values:[value,null],durationMs:100,coveredMs:75,name:'WeChat',pid:7,seconds:1,segment:1}))})};
  render(<EnergyPanel api={api} start={0} count={2} selected={0} range={{start:0,end:1}} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay/>);
  expect(await screen.findByText('0 分')).toBeInTheDocument();expect(screen.getByText(/有效覆盖 0.15 s · 峰值 0.08137/)).toBeInTheDocument();fireEvent.click(screen.getByRole('checkbox',{name:'CPU'}));
  expect(screen.getByRole('toolbar')).toContainElement(screen.getByRole('button',{name:'说明'}));expect(screen.getAllByText(/评分无法直接换算为瓦特/)).toHaveLength(1);expect(screen.getByText('—')).toBeInTheDocument();expect(screen.getAllByRole('checkbox')).toHaveLength(5);
  expect(screen.getByLabelText('总能耗影响曲线')).toBeInTheDocument();
  expect(screen.getByLabelText('CPU曲线')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('checkbox',{name:'总能耗影响'}));
  expect(screen.queryByLabelText('总能耗影响曲线')).toBeNull();
  expect(screen.getByLabelText('CPU曲线')).toBeInTheDocument();
});
it('enables the process selected by the user',async()=>{
  const api={processes:vi.fn().mockResolvedValue([{name:'WebContent',pid:12493,bundle:''}]),set:vi.fn().mockResolvedValue(undefined),read:vi.fn().mockResolvedValue({enabled:false,samples:0,bins:[]})};
  render(<EnergyPanel api={api} start={0} count={0} selected={0} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay={false}/>);
  fireEvent.click(screen.getByText('刷新进程')); await screen.findByRole('option',{name:/WebContent/});
  fireEvent.change(screen.getByLabelText('iPhone 目标进程'),{target:{value:'12493'}});fireEvent.click(screen.getByRole('checkbox'));await waitFor(()=>expect(api.set).toHaveBeenCalledWith(true,'12493'));
});

it('draws sampled history when Unity frame count is zero', async()=>{
  const bins=[0,0.08137].map(value=>({values:[value],durationMs:100,coveredMs:100,name:'WeChat',pid:7,seconds:1,segment:1}));
  const api={processes:vi.fn(),set:vi.fn(),read:vi.fn().mockResolvedValue({sampleAxis:true,enabled:true,samples:2,bins,latest:bins[1]})};
  const ctx={measureText:vi.fn(()=>({width:18})),fillText:vi.fn(),fillRect:vi.fn(),save:vi.fn(),rect:vi.fn(),clip:vi.fn(),restore:vi.fn(),setLineDash:vi.fn(),scale:vi.fn(),beginPath:vi.fn(),lineTo:vi.fn(),moveTo:vi.fn(),stroke:vi.fn()};
  const context=vi.spyOn(HTMLCanvasElement.prototype,'getContext').mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
  const width=vi.spyOn(Element.prototype,'clientWidth','get').mockReturnValue(400);
  try {
    render(<EnergyPanel api={api} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay/>);
    await screen.findByText(/最近 30 秒/);expect(ctx.lineTo).toHaveBeenCalled();expect(ctx.stroke).toHaveBeenCalled();expect(ctx.fillText.mock.calls.map(call=>call[0])).toEqual(expect.arrayContaining(['0 分','0.05 分','0.1 分']));
    const curve=screen.getByLabelText('总能耗影响曲线');
    fireEvent.pointerDown(curve,{button:0,pointerId:1,clientX:50});
    expect(screen.getByText('0 分')).toBeInTheDocument();
    expect(ctx.fillText).toHaveBeenLastCalledWith('0 分',expect.any(Number),12);
    fireEvent.pointerMove(curve,{pointerId:1,clientX:980});
    expect(screen.getByText('0.08137 分')).toBeInTheDocument();
    fireEvent.pointerUp(curve,{pointerId:1,clientX:980});
    fireEvent.keyDown(curve,{key:'ArrowLeft',repeat:true});
    expect(screen.getByText('0 分')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button',{name:'返回最新采样'}));
    expect(screen.getByText('0.08137 分')).toBeInTheDocument();
  } finally {context.mockRestore();width.mockRestore();}
});

it('loads an earlier shared time window and returns to live sampling',async()=>{
  const read=vi.fn(async (_start:number,_count:number,position:number)=>({sampleAxis:true,samples:501,enabled:true,status:'',target:'',historyMaxMs:60000,windowStartMs:position<0?60000:position,bins:[]}));
  render(<EnergyPanel api={{read,set:vi.fn(),processes:vi.fn()}} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay/>);
  fireEvent.change(await screen.findByRole('slider'),{target:{value:'10000'}});
  await screen.findByText(/历史区间 · 10.0 至 40.0 秒/);
  fireEvent.click(screen.getByRole('button',{name:'返回最新采样'}));
  await waitFor(()=>expect(read).toHaveBeenLastCalledWith(0,0,-1));
});

it('only captures Ctrl+wheel on the energy plot on the Unity frame timeline', async () => {
  const api = { processes: vi.fn(), set: vi.fn(), read: vi.fn().mockResolvedValue({ samples: 1, bins: [] }) };
  const onWheel = vi.fn();
  render(<EnergyPanel api={api} start={0} count={2} selected={0} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={onWheel} replay />);
  const plot = await screen.findByLabelText('总能耗影响曲线');
  for (const shiftKey of [false, true]) {
    expect(fireEvent.wheel(plot, { deltaY: 120, shiftKey, cancelable: true })).toBe(true);
  }
  expect(onWheel).not.toHaveBeenCalled();
  expect(fireEvent.wheel(plot, { deltaY: -120, ctrlKey: true, cancelable: true })).toBe(false);
  expect(onWheel).toHaveBeenCalledWith(expect.objectContaining({ ctrlKey: true }), plot);
});

it('selects Android through ADB and starts device-wide sampling',async()=>{
 const api={devices:vi.fn().mockResolvedValue([{serial:'192.168.1.8:5555',model:'Xiaomi'}]),processes:vi.fn(),set:vi.fn().mockResolvedValue(undefined),read:vi.fn().mockResolvedValue({samples:0,enabled:false,bins:[]})};
 render(<EnergyPanel api={api} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay={false}/>);
 fireEvent.change(screen.getByLabelText('能耗来源'),{target:{value:'Android'}});fireEvent.click(screen.getByText('刷新设备'));await screen.findByRole('option',{name:/Xiaomi/});fireEvent.click(screen.getByRole('checkbox'));await waitFor(()=>expect(api.set).toHaveBeenCalledWith(true,'android:192.168.1.8:5555'));expect(api.processes).not.toHaveBeenCalled();
});
it('replays Android power in W, mA and V without iPhone score units',async()=>{
 const latest={values:[0.554226,142,3.903],name:'整机电池',pid:0,seconds:1};
 const api={processes:vi.fn(),set:vi.fn(),read:vi.fn().mockResolvedValue({source:'android-battery',sampleAxis:true,samples:1,enabled:false,bins:[],latest})};
 render(<EnergyPanel api={api} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay/>);
 expect(await screen.findByText('0.5542 W')).toBeInTheDocument();fireEvent.click(screen.getByRole('checkbox',{name:'电池电流'}));fireEvent.click(screen.getByRole('checkbox',{name:'电池电压'}));expect(screen.getByText('142 mA')).toBeInTheDocument();expect(screen.getByText('3.903 V')).toBeInTheDocument();expect(screen.queryByRole('checkbox',{name:'GPU'})).toBeNull();
});

it('compact mode moves Android capture controls into the 功耗 menu and starts on the chosen wireless device', async () => {
  const host = document.createElement('span');
  document.body.appendChild(host);
  const api = { devices: vi.fn().mockResolvedValue([{ serial: '192.168.1.8:5555', model: 'SM-G9650' }]), processes: vi.fn(),
    set: vi.fn().mockResolvedValue(undefined), read: vi.fn().mockResolvedValue({ samples: 0, enabled: false, bins: [] }) };
  try {
    render(<EnergyPanel controlHost={host} api={api} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay={false}/>);
    expect(screen.queryByRole('toolbar')).toBeNull();
    const chip = screen.getByRole('button', { name: '功耗' });
    expect(host).toContainElement(chip);
    fireEvent.click(chip);
    const panel = screen.getByRole('dialog', { name: '功耗' });
    expect(within(panel).getByRole('button', { name: '开始采集' })).toBeEnabled();
    fireEvent.change(within(panel).getByLabelText('能耗来源'), { target: { value: 'Android' } });
    await within(panel).findByRole('option', { name: /SM-G9650/ });
    expect(api.devices).toHaveBeenCalledOnce();
    fireEvent.click(within(panel).getByRole('button', { name: '开始采集' }));
    await waitFor(() => expect(api.set).toHaveBeenCalledWith(true, 'android:192.168.1.8:5555'));
  } finally { host.remove(); }
});

it.each(['功耗页', '多轨菜单'])('%s 仅在外部供电时突出显示拔线提示', async (location) => {
  const warning = '检测到外部供电，请拔线并移开无线充电器，放电后自动采集';
  const view = { source: 'android-battery', enabled: true, status: warning, samples: 0, bins: [] };
  const read = vi.fn().mockResolvedValue(view);
  const api = { processes: vi.fn(), set: vi.fn(), read };
  const host = location === '多轨菜单' ? document.createElement('span') : undefined;
  if (host) document.body.appendChild(host);
  try {
    render(<EnergyPanel controlHost={host} api={api} start={0} count={0} selected={-1} range={null}
      onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay={false}/>);
    if (host) fireEvent.click(await screen.findByRole('button', { name: '功耗：已暂停' }));
    expect(await screen.findByText(warning)).toHaveClass('is-external-power');
    const status = '无线 ADB · 电池放电中';
    read.mockResolvedValue({ ...view, status });
    expect(await screen.findByText(status)).not.toHaveClass('is-external-power');
  } finally { host?.remove(); }
});

it('compact mode shows the latest Android power on the 功耗 chip while sampling', async () => {
  const host = document.createElement('span');
  document.body.appendChild(host);
  const latest = { values: [4.532, 1185, 3.824], name: '整机电池', pid: 0, seconds: 1 };
  const api = { processes: vi.fn(), set: vi.fn(), read: vi.fn().mockResolvedValue({ source: 'android-battery', enabled: true, status: '无线 ADB · 电池放电中', samples: 4, bins: [], latest }) };
  try {
    render(<EnergyPanel controlHost={host} api={api} start={0} count={0} selected={-1} range={null} onRange={vi.fn()} onSelect={vi.fn()} onWheel={vi.fn()} replay={false}/>);
    const chip = await screen.findByRole('button', { name: '功耗：4.532 W' });
    expect(chip).toHaveClass('tone-live');
    fireEvent.click(chip);
    expect(screen.getByRole('button', { name: '停止采集' })).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: '电池功率' })).toBeChecked();
  } finally { host.remove(); }
});
