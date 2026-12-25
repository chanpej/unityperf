import {fireEvent,render,screen} from '@testing-library/react';
import {it,expect,vi,beforeEach} from 'vitest';
import {ExportDataDialog,planExport} from './ExportDataDialog';
import type { ExportSelection, UPACExportInfo } from '../../bindings/unityperf/services/models';

const sample = (available: ExportSelection): UPACExportInfo => ({
  available, frameCount:2406, screens:0, thumbnails:1, snapshots:3, pss:5, energyMs:80000,
  energySamples:320, gpuMs:0, gpuSamples:0, logCount:8, logsDropped:0, stamp:'2026-12-17-153026', revision:'a',
});
beforeEach(()=>localStorage.removeItem('unityperf.export.mode'));

it('keeps the selected tracks and filenames in sync for every combination',()=>{
  const all={frames:true,snapshots:true,pss:true,energy:true,gpu:false,screens:true,logs:true};
  const info={...sample(all), screens:32};
  const keys=Object.keys(all) as (keyof ExportSelection)[];
  for (let mask=0;mask<64;mask++) {
    const selected={...all};
    keys.forEach((key,i)=>{selected[key]=!!(mask & (1<<i));});
    const split=planExport(info,selected,true);
    const combined=planExport(info,selected,false);
    expect(split.files.length).toBe(keys.filter(key=>selected[key]).length);
    expect(combined.files.length).toBe(mask ? 1 : 0);
    if(mask) {
      const names=split.files.map(f=>f.split('-')[0]).join('+');
      expect(combined.files[0]).toBe(`${names}-${info.stamp}.upac`);
    }
  }
});

it('previews the same selections in both modes and remembers independent export',()=>{
  const info=sample({frames:true,energy:true,gpu:false,snapshots:true,screens:false,pss:false,logs:false});
  const save=vi.fn();
  const dialog=<ExportDataDialog info={info} onClose={vi.fn()} onSave={save}/>;
  const view=render(dialog);
  expect(screen.getByDisplayValue('内存+功耗+性能帧-2026-12-17-153026')).toBeInTheDocument();
  expect(screen.getByText('1 分 20 秒')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:'独立导出'}));
  expect(screen.getAllByRole('listitem')).toHaveLength(3);
  expect(screen.getByDisplayValue('功耗-2026-12-17-153026')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:'选择文件夹…'}));
  expect(save).toHaveBeenCalledWith(planExport(info, info.available,true));
  fireEvent.click(screen.getByText('取消全选'));
  expect(screen.getByText('选择文件夹…')).toBeDisabled();
  fireEvent.click(screen.getByText('全选'));
  expect(screen.getAllByRole('listitem')).toHaveLength(3);
  view.unmount();
  render(dialog);
  expect(screen.getByText('独立导出')).toHaveAttribute('aria-pressed','true');
});

it('keeps edits by track and mode and can restore a generated name',()=>{
  const info=sample({frames:true,energy:true,gpu:false,snapshots:false,screens:false,pss:false,logs:false});
  const save=vi.fn();
  render(<ExportDataDialog info={info} onClose={vi.fn()} onSave={save}/>);
  const input=(name:string)=>screen.getByRole('textbox',{name});
  fireEvent.change(input('组合文件名'),{target:{value:'  城市场景.UPAC  '}});
  fireEvent.blur(input('组合文件名'));
  expect(input('组合文件名')).toHaveValue('城市场景');
  fireEvent.click(screen.getByText('独立导出'));
  fireEvent.change(input('功耗文件名'),{target:{value:'功耗测试'}});
  fireEvent.change(input('性能帧文件名'),{target:{value:'主城-帧数据'}});
  fireEvent.click(screen.getByRole('checkbox',{name:'功耗'}));
  expect(input('性能帧文件名')).toHaveValue('主城-帧数据');
  fireEvent.click(screen.getByRole('checkbox',{name:'功耗'}));
  expect(input('功耗文件名')).toHaveValue('功耗测试');
  fireEvent.click(screen.getByText('选择文件夹…'));
  expect(save.mock.calls[0][0].splitNames).toEqual({energy:'功耗测试.upac',frames:'主城-帧数据.upac'});
  fireEvent.click(screen.getByRole('button',{name:'恢复功耗默认名称'}));
  expect(input('功耗文件名')).toHaveValue('功耗-2026-12-17-153026');
  fireEvent.click(screen.getByText('组合导出'));
  fireEvent.click(screen.getByText('选择保存位置…'));
  expect(save.mock.calls[1][0].files).toEqual(['城市场景.upac']);
});

it('rejects invalid or duplicate Windows filenames before opening the picker',()=>{
  const info=sample({frames:true,energy:true,gpu:false,snapshots:false,screens:false,pss:false,logs:false});
  render(<ExportDataDialog info={info} onClose={vi.fn()} onSave={vi.fn()}/>);
  fireEvent.click(screen.getByText('独立导出'));
  const frame=screen.getByRole('textbox',{name:'性能帧文件名'});
  const submit=screen.getByText('选择文件夹…');
  fireEvent.change(screen.getByRole('textbox',{name:'功耗文件名'}),{target:{value:'Example'}});
  for(const value of ['  ','.upac','../test','bad:name','NUL','com1.txt','name.','a'.repeat(251),'example','Example.upac']) {
    fireEvent.change(frame,{target:{value}});
    expect(submit).toBeDisabled();
    expect(frame).toHaveAttribute('aria-invalid','true');
  }
  fireEvent.change(frame,{target:{value:'可用 1.0'}});
  expect(submit).toBeEnabled();
});

it('includes Unity logs by default, supports log-only saves and allows opting out',()=>{
  const save=vi.fn();
  const available={frames:true, screens:false, snapshots:false, pss:false, energy:false,gpu:false, logs:true};
  render(<ExportDataDialog info={sample(available)} onClose={vi.fn()} onSave={save}/>);
  const logs=screen.getByRole('checkbox',{name:/Unity 日志/});
  expect(logs).toBeChecked();
  expect(screen.getByText(/敏感信息/)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText('性能帧'));
  const submit=screen.getByRole('button',{name:/选择保存位置/});
  fireEvent.click(submit);
  expect(save).toHaveBeenCalledWith(expect.objectContaining({selection:{...available,frames:false}}));
  fireEvent.click(logs);
  expect(submit).toBeDisabled();
  expect(screen.queryByText(/敏感信息/)).toBeNull();
});

it('exports just the checked available types and prevents an empty export',()=>{
 const save=vi.fn(); const available={frames:true,screens:false,snapshots:false,pss:false,energy:true,gpu:false,logs:false};
 render(<ExportDataDialog info={sample(available)} onClose={vi.fn()} onSave={save}/>);
 expect(screen.getByRole('checkbox',{name:/截图/})).toBeDisabled();
 fireEvent.click(screen.getByLabelText('性能帧'));const submit=screen.getByRole('button',{name:/选择保存位置/});fireEvent.click(submit);
 expect(save).toHaveBeenCalledWith(expect.objectContaining({selection:{...available,frames:false}}));fireEvent.click(screen.getByLabelText('功耗'));expect(submit).toBeDisabled();
});

it('keeps the snapshot preview by default and prevents an orphan thumbnail export', () => {
  const save = vi.fn();
  const available = {frames:false, screens:true, snapshots:true, pss:false, energy:false,gpu:false, logs:false};
  render(<ExportDataDialog info={sample(available)} onClose={vi.fn()} onSave={save} />);
  expect(planExport(sample(available),available,true).files).toEqual(['内存-2026-12-17-153026.upac']);
  const images = screen.getByRole('checkbox', {name:/内存缩略图/});
  expect(images).toBeChecked();
  fireEvent.click(screen.getByLabelText('内存快照'));
  expect(images).toBeDisabled();
  expect(images).not.toBeChecked();
  expect(screen.getByRole('button',{name:/选择保存位置/})).toBeDisabled();
});
