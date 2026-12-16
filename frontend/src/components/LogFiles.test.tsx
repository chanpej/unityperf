import { render, fireEvent, screen, waitFor } from '@testing-library/react';
import { describe, it, vi, expect, beforeEach } from 'vitest';
import { LogFiles } from './LogFiles';
import type { LogDirectory } from '../../bindings/unityperf/services/models';

const exec = vi.hoisted(() => ({
  BrowseAndroidLogs:vi.fn(), CopyAndroidLogFiles:vi.fn(), PreviewAndroidLog:vi.fn(),
  CopyLocalLogFiles:vi.fn(), RevealExport:vi.fn(),
}));
vi.mock('../../bindings/unityperf/services/perfservice',()=>exec);
const phones = [{serial:'usb1',model:'Android'}];
const folder:LogDirectory = {
  path:'/sdcard/log',parent:'/sdcard',entries:[
    {name:'old',directory:true,path:'/sdcard/log/old',size:0,modified:1},
    {name:'a.txt',directory:false,path:'/sdcard/log/a.txt',size:483,modified:2},
    {name:'b.txt',directory:false,path:'/sdcard/log/b.txt',size:579,modified:3},
  ],
};
beforeEach(()=>{
  vi.resetAllMocks();
  exec.BrowseAndroidLogs.mockResolvedValue(folder);
  exec.CopyAndroidLogFiles.mockResolvedValue({count:1,firstPath:'C:/Temp/a.txt'});
  exec.CopyLocalLogFiles.mockResolvedValue({count:2,firstPath:'C:/Temp/b.txt'});
  exec.RevealExport.mockResolvedValue(undefined);
});
function setup(){return render(<LogFiles phones={phones} miniGame={false} packageId="com.example.game"/>);}
describe('LogFiles',()=>{
  it('browses configured, foreground and WeChat folders, and clears selections when navigating',async()=>{
    setup();
    fireEvent.click(await screen.findByLabelText('选择 a.txt'));
    expect(exec.BrowseAndroidLogs).toHaveBeenCalledWith('usb1','app','com.example.game');
    fireEvent.click(screen.getByText('前台 App'));
    await waitFor(()=>expect(exec.BrowseAndroidLogs).toHaveBeenLastCalledWith('usb1','app',''));
    expect(await screen.findByLabelText('选择 a.txt')).not.toBeChecked();
    fireEvent.click(screen.getByText('微信 XLOG'));
    await waitFor(()=>expect(exec.BrowseAndroidLogs).toHaveBeenLastCalledWith('usb1','wechat',''));
    fireEvent.click(screen.getByText('微信小程序'));
    await waitFor(()=>expect(exec.BrowseAndroidLogs).toHaveBeenLastCalledWith('usb1','mini',''));
    fireEvent.click(await screen.findByText('进入目录'));
    expect(await screen.findByLabelText('手机日志目录')).toHaveValue('/sdcard/log/old');
  });
  it('copies an original file without opening it, and reveals the transferred file',async()=>{
    setup();
    fireEvent.click((await screen.findAllByText('复制文件'))[0]);
    expect(exec.CopyAndroidLogFiles).toHaveBeenCalledWith('usb1',['/sdcard/log/a.txt']);
    expect(exec.PreviewAndroidLog).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByText('打开所在位置'));
    expect(exec.RevealExport).toHaveBeenCalledWith('C:/Temp/a.txt');
  });
  it('selects files only, previews text, and reports copy failures',async()=>{
    exec.PreviewAndroidLog.mockResolvedValue('日志示例');
    exec.CopyAndroidLogFiles.mockRejectedValue(new Error('设备断开'));
    setup();
    fireEvent.click(await screen.findByText('b.txt'));
    expect(await screen.findByText('日志示例')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('全选当前列表'));
    fireEvent.click(screen.getByText('复制选中（2）'));
    expect(exec.CopyAndroidLogFiles).toHaveBeenCalledWith('usb1',['/sdcard/log/a.txt','/sdcard/log/b.txt']);
    expect(await screen.findByRole('alert')).toHaveTextContent('设备断开');
    expect(screen.queryByText('打开所在位置')).toBeNull();
  });
  it('ignores late folder replies from a previous device',async()=>{
    let finish!:(v:LogDirectory)=>void;
    exec.BrowseAndroidLogs.mockReturnValueOnce(new Promise(resolve=>{finish=resolve;}));
    const {rerender}=setup();
    rerender(<LogFiles phones={[{serial:'usb2',model:'Pixel'}]} packageId="" miniGame={false}/>);
    await screen.findByText('a.txt');
    finish({...folder,entries:[]});
    await waitFor(()=>expect(screen.getByText('a.txt')).toBeInTheDocument());
  });
  it('lets a user select local files without a phone',async()=>{
    render(<LogFiles phones={[]} miniGame packageId=""/>);
    fireEvent.click(screen.getByText('从电脑选文件'));
    expect(await screen.findByText(/已复制 2 个文件/)).toBeInTheDocument();
    expect(exec.BrowseAndroidLogs).not.toHaveBeenCalled();
  });
});