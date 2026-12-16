import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { RenderDocStudio } from './RenderDocStudio';

const service = vi.hoisted(()=>({
  OpenRenderDocStudio:vi.fn(), RenderDocStudioUpdate:vi.fn(), CloseRenderDocStudio:vi.fn(),
  CopyRenderDocFiles:vi.fn(), OpenRenderDoc:vi.fn(),
}));
vi.mock('../../bindings/unityperf/services/perfservice',()=>service);
const input = {tool:'C:/Tools/qrenderdoc.exe',path:'C:/demo.rdc', eventId:202, onBack:vi.fn()};
const ready = {session:'abc',phase:'ready',eventId:173,path:input.path,panel:'texture'};
const button = (name:string) => screen.getByRole('button',{name});
beforeEach(()=>{
  vi.resetAllMocks();
  service.OpenRenderDocStudio.mockResolvedValue({...ready,phase:'loading'});
  service.RenderDocStudioUpdate.mockResolvedValue(ready);
  service.CloseRenderDocStudio.mockResolvedValue(undefined);
});

it('opens once at the selected draw, dispatches native panels and restores the last selection',async()=>{
  const view=render(<StrictMode><RenderDocStudio {...input}/></StrictMode>);
  await screen.findByText('事件 #173');
  expect(service.OpenRenderDocStudio).toHaveBeenCalledExactlyOnceWith(input.tool,input.path,202,expect.any(Number));
  expect(button('纹理')).toHaveAttribute('aria-pressed','true');
  fireEvent.click(button('网格'));
  await waitFor(()=>expect(button('网格')).toBeEnabled());
  expect(service.RenderDocStudioUpdate).toHaveBeenCalledWith('abc',0,'mesh');
  fireEvent.change(screen.getByRole('combobox'),{target:{value:'counters'}});
  await waitFor(()=>expect(button('网格')).toBeEnabled());
  expect(service.RenderDocStudioUpdate).toHaveBeenCalledWith('abc',0,'counters');
  fireEvent.click(button('复制文件'));
  await screen.findByText(/已复制原文件/);
  expect(service.CopyRenderDocFiles).toHaveBeenCalledWith([input.path]);
  fireEvent.click(button('返回'));
  expect(input.onBack).toHaveBeenCalledWith(173);
  view.unmount();
  expect(service.CloseRenderDocStudio).toHaveBeenCalledExactlyOnceWith('abc');
});

it('does not transfer event numbers or copy the old file when the native file changes',async()=>{
  service.RenderDocStudioUpdate.mockResolvedValue({...ready,path:'C:/new.rdc'});
  render(<RenderDocStudio {...input}/>);
  await screen.findByText('new.rdc');
  fireEvent.click(button('复制文件'));
  await screen.findByText(/已复制原文件/);
  expect(service.CopyRenderDocFiles).toHaveBeenCalledWith(['C:/new.rdc']);
  fireEvent.click(button('返回'));
  expect(input.onBack).toHaveBeenCalledWith(202);
});

it('closes a late native session when returning during loading',async()=>{
  let finish!:(value:typeof ready)=>void;
  service.OpenRenderDocStudio.mockImplementation(()=>new Promise(resolve=>{finish=resolve;}));
  const view=render(<RenderDocStudio {...input}/>);
  await waitFor(()=>expect(service.OpenRenderDocStudio).toHaveBeenCalled());
  view.unmount();
  await act(async()=>finish(ready));
  expect(service.CloseRenderDocStudio).toHaveBeenCalledWith('abc');
  expect(service.RenderDocStudioUpdate).not.toHaveBeenCalled();
});

it('allows retry when embedding fails without silently falling back to external mode',async()=>{
  service.OpenRenderDocStudio.mockRejectedValueOnce(new Error('无法加载'));
  render(<RenderDocStudio {...input}/>);
  expect(await screen.findByRole('alert')).toHaveTextContent('无法加载');
  fireEvent.click(button('重试'));
  await screen.findByText('事件 #173');
  expect(service.OpenRenderDoc).not.toHaveBeenCalled();
});
