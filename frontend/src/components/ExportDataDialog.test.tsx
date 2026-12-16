import {fireEvent,render,screen} from '@testing-library/react';
import {it,expect,vi} from 'vitest';
import {ExportDataDialog} from './ExportDataDialog';

it('exports just the checked available types and prevents an empty export',()=>{
 const save=vi.fn(); const available={frames:true,screens:false,snapshots:false,pss:false,energy:true};
 render(<ExportDataDialog available={available} onClose={vi.fn()} onSave={save}/>);
 expect(screen.getByRole('checkbox',{name:/截图/})).toBeDisabled();
 fireEvent.click(screen.getByLabelText('性能帧'));const submit=screen.getByRole('button',{name:/选择保存位置/});fireEvent.click(submit);
 expect(save).toHaveBeenCalledWith({...available,frames:false});fireEvent.click(screen.getByLabelText('能耗'));expect(submit).toBeDisabled();
});

it('keeps the snapshot preview by default and prevents an orphan thumbnail export', () => {
  const save = vi.fn();
  const available = {frames:false, screens:true, thumbnailsOnly:true, snapshots:true, pss:false, energy:false};
  render(<ExportDataDialog available={available} onClose={vi.fn()} onSave={save} />);
  const images = screen.getByRole('checkbox', {name:/内存缩略图/});
  expect(images).toBeChecked();
  fireEvent.click(screen.getByLabelText('内存快照'));
  expect(images).toBeDisabled();
  expect(images).not.toBeChecked();
  expect(screen.getByRole('button',{name:/选择保存位置/})).toBeDisabled();
});
