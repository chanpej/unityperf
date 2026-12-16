import {act,fireEvent,render,screen,waitFor} from '@testing-library/react';
import {beforeEach,expect,it,vi} from 'vitest';
import {IOSLogView} from './IOSLogView';
import {summarizeIOSReport} from '../lib/iosReport';

const api=vi.hoisted(()=>({
  StartIOSLogs:vi.fn(),StopIOSLogs:vi.fn(),IOSLogsAfter:vi.fn(),ClearIOSLogs:vi.fn(),
  IOSReports:vi.fn(),PreviewIOSReport:vi.fn(),CopyIOSReport:vi.fn(),RevealExport:vi.fn(),
  SaveADBLogText:vi.fn(),SaveFile:vi.fn(),copyText:vi.fn(),
}));
vi.mock('../../bindings/unityperf/services/perfservice',()=>api);
vi.mock('@wailsio/runtime',()=>({Dialogs:{SaveFile:api.SaveFile}}));
vi.mock('../lib/clipboard',()=>({copyText:api.copyText}));
const btn=(name:string)=>screen.getByRole('button',{name});
const report=JSON.stringify({app_name:'Game',app_version:'1.0'})+'\n'+JSON.stringify({
  procName:'ExampleGame',exception:{type:'EXC_BAD_ACCESS',signal:'SIGSEGV'},termination:{namespace:'SIGNAL',code:11},
  faultingThread:0,threads:[{frames:[{imageIndex:0,symbol:'PlayerLoop',symbolLocation:4},{imageIndex:1,imageOffset:4096}]}],
  usedImages:[{name:'UnityFramework'},{name:'Plugin'}],
});
const one={time:'11:15:03.012',level:'ERROR',process:'ExampleGame',pid:173,message:'渲染出错',image:'UnityFramework',category:'',id:1};
const two={...one,id:2,level:'INFO',process:'WeChat',pid:90,image:'WeChat',message:'正常'};
beforeEach(()=>{
  vi.resetAllMocks();
  api.StartIOSLogs.mockResolvedValue(4);api.StopIOSLogs.mockResolvedValue(undefined);
  api.IOSLogsAfter.mockResolvedValue({state:'live',error:'',rows:[one,two],dropped:0});
  api.ClearIOSLogs.mockResolvedValue(2);
  api.IOSReports.mockResolvedValue({device:'phone',names:['Game.ips','JetsamEvent.ips']});
  api.PreviewIOSReport.mockResolvedValue({text:report,size:report.length,truncated:false});
  api.CopyIOSReport.mockResolvedValue({firstPath:'D:/Game.ips',count:1});
  api.copyText.mockResolvedValue(true);
});

it('filters by module, process, PID and text, copies or exports matching records, then clears',async()=>{
  const page=render(<IOSLogView/>);
  await screen.findByText(/2 \/ 2 条/);
  fireEvent.click(btn('暂停刷新'));
  fireEvent.change(screen.getByLabelText('日志类型'),{target:{value:'unity'}});
  fireEvent.change(screen.getByLabelText('进程名或 PID'),{target:{value:'173'}});
  fireEvent.change(screen.getByLabelText('搜索 iOS 日志'),{target:{value:'出错'}});
  expect(screen.getByText(/1 \/ 2 条/)).toBeVisible();
  fireEvent.click(btn('复制结果'));
  await screen.findByText('已复制日志');
  const text=api.copyText.mock.calls[0][0];
  expect(text).toContain('ExampleGame[173]');expect(text).not.toContain('WeChat');
  api.SaveFile.mockResolvedValue('D:/ios.txt');
  fireEvent.click(btn('导出 TXT'));
  await waitFor(()=>expect(api.SaveADBLogText).toHaveBeenCalledWith('D:/ios.txt',text));
  fireEvent.change(screen.getByLabelText('进程名或 PID'),{target:{value:'WeChat'}});
  expect(screen.getByText('没有匹配的日志')).toBeVisible();
  fireEvent.click(btn('清空'));
  await screen.findByText(/0 \/ 0 条/);
  expect(api.ClearIOSLogs).toHaveBeenCalledWith(4);
  page.unmount();
  expect(api.StopIOSLogs).toHaveBeenCalledWith(4);
});

it('reports disconnects and restarts with a fresh cursor',async()=>{
  api.IOSLogsAfter.mockResolvedValueOnce({state:'error',error:'请解锁',rows:null,dropped:0});
  render(<IOSLogView/>);
  expect(await screen.findByRole('alert')).toHaveTextContent('请解锁');
  api.StartIOSLogs.mockResolvedValue(5);
  fireEvent.click(btn('重新连接'));
  await screen.findByText('接收中');
  expect(api.StopIOSLogs).toHaveBeenCalledWith(4);
  expect(api.IOSLogsAfter).toHaveBeenLastCalledWith(5,0);
});

it('releases a delayed stream after leaving the tab',async()=>{
  let finish!:(id:number)=>void;
  api.StartIOSLogs.mockImplementation(()=>new Promise(resolve=>{finish=resolve;}));
  const page=render(<IOSLogView/>);
  await waitFor(()=>expect(api.StartIOSLogs).toHaveBeenCalled());
  page.unmount();
  await act(async()=>finish(8));
  expect(api.StopIOSLogs).toHaveBeenCalledWith(8);
  expect(api.IOSLogsAfter).not.toHaveBeenCalled();
});

it('reads .ips metadata, faulting thread and original bytes for file copy',async()=>{
  render(<IOSLogView/>);
  await screen.findByText('接收中');
  fireEvent.click(btn('崩溃报告'));
  await screen.findByText('Game.ips');
  expect(api.StopIOSLogs).toHaveBeenCalledWith(4);
  fireEvent.change(screen.getByLabelText('筛选报告'),{target:{value:'game'}});
  expect(screen.queryByText('JetsamEvent.ips')).toBeNull();
  fireEvent.click(screen.getByText('Game.ips'));
  await screen.findByText('EXC_BAD_ACCESS · SIGSEGV');
  expect(screen.getByText(/PlayerLoop \+ 4/,{selector:'pre'})).toHaveTextContent('Plugin + 0x1000');
  fireEvent.click(btn('复制原文件'));
  await screen.findByText(/已复制原文件/);
  expect(api.CopyIOSReport).toHaveBeenCalledWith('phone','Game.ips');
  fireEvent.click(btn('复制文本'));
  await waitFor(()=>expect(api.copyText).toHaveBeenCalledWith(report));
});

it('discards a stale device preview and opens local reports without a device',async()=>{
  render(<IOSLogView/>);
  fireEvent.click(btn('崩溃报告'));
  await screen.findByText('Game.ips');
  let finish!:(data:unknown)=>void;
  api.PreviewIOSReport.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve;}));
  fireEvent.click(screen.getByText('Game.ips'));
  const file={name:'offline.ips',size:90,slice:()=>({text:async()=>JSON.stringify({processes:[{name:'App',reason:'per-process-limit'}]})})};
  fireEvent.change(screen.getByLabelText('本地 iOS 报告'),{target:{files:[file]}});
  await screen.findByText('App · per-process-limit');
  await act(async()=>finish({text:report,size:999}));
  expect(screen.queryByText('EXC_BAD_ACCESS · SIGSEGV')).toBeNull();
  expect(screen.queryByText('复制原文件')).toBeNull();
});

it('keeps legacy and truncated reports readable without inventing a crash reason',()=>{
  const legacy=summarizeIOSReport('Process: Game\nCrashed Thread: 1\nException Type: EXC_CRASH','Game.crash');
  expect(legacy.fields).toContainEqual(['崩溃线程','1']);
  expect(legacy.fields).toContainEqual(['异常','EXC_CRASH']);
  const truncated=summarizeIOSReport('{"app_name":"Test"}\n{"threads":[','Example.ips');
  expect(truncated.frames).toEqual([]);
  expect(truncated.fields).toEqual([['进程','Test']]);
});
