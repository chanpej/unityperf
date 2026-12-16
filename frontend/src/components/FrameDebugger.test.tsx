import {act,fireEvent,render,screen,waitFor} from '@testing-library/react';
import {afterEach,it,expect,vi} from 'vitest';
import {FrameDebugger} from './FrameDebugger';

afterEach(() => {vi.useRealTimers();});

async function startPreview(readDetail: Parameters<typeof FrameDebugger>[0]['readDetail']) {
  vi.useFakeTimers();
  const capture = vi.fn().mockResolvedValue([{name:'Ground',kind:14},{name:'UI',kind:14}]);
  const release = vi.fn().mockResolvedValue(undefined);
  render(<FrameDebugger connected capture={capture} readDetail={readDetail}
    setLimit={vi.fn().mockResolvedValue(undefined)} release={release}/>);
  await act(async () => {fireEvent.click(screen.getByText('抓取渲染帧'));});
}

it('continues waiting for slow wireless previews after twelve seconds', async () => {
  const read = vi.fn().mockResolvedValue(null);
  await startPreview(read);
  await act(() => vi.advanceTimersByTimeAsync(15_000));
  read.mockResolvedValue({limit:2,output:'data:image/png;base64,AAAA'});
  await act(() => vi.advanceTimersByTimeAsync(200));
  expect(screen.getByRole('img')).toHaveAccessibleName('事件 2 渲染输出');
  const calls = read.mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(70_000));
  expect(read).toHaveBeenCalledTimes(calls);
  expect(screen.queryByText(/未收到该事件/)).toBeNull();
});

it('ignores a pending reply from a prior selection and mismatched cached previews', async () => {
  let finish!: (value: unknown) => void;
  const read = vi.fn().mockReturnValueOnce(new Promise(resolve => {finish = resolve;}))
    .mockResolvedValueOnce({limit:2,output:'old'}).mockResolvedValueOnce({limit:1,output:'new'});
  await startPreview(read);
  await act(() => vi.advanceTimersByTimeAsync(75));
  await act(async () => {fireEvent.click(screen.getByLabelText('上一个渲染事件'));});
  await act(() => vi.advanceTimersByTimeAsync(75));
  expect(screen.queryByRole('img')).toBeNull();
  await act(() => vi.advanceTimersByTimeAsync(150));
  await act(async () => finish({limit:2,output:'old'}));
  expect(screen.getByRole('img')).toHaveAttribute('src','new');
});

it('times out even when a bridge call stalls and discards its late reply', async () => {
  let finish!: (value: unknown) => void;
  const read = vi.fn().mockReturnValue(new Promise(resolve => {finish = resolve;}));
  await startPreview(read);
  await act(() => vi.advanceTimersByTimeAsync(66_000));
  expect(screen.getByText(/未收到该事件的预览/)).toBeVisible();
  await act(async () => finish({limit:2,output:'late'}));
  expect(screen.queryByRole('img')).toBeNull();
  expect(read).toHaveBeenCalledOnce();
});

it('steps the Player to the selected draw limit and releases on close',async()=>{
 const capture=vi.fn().mockResolvedValue([{name:'Color',kind:1},{name:'Ground',kind:14}]);
 const setLimit=vi.fn().mockResolvedValue(undefined), release=vi.fn().mockResolvedValue(undefined);
 const panel=render(<FrameDebugger connected capture={capture} setLimit={setLimit} release={release}/>);
 fireEvent.click(screen.getByRole('button',{name:'抓取渲染帧'}));
 await screen.findByText('Event #2');fireEvent.click(screen.getByRole('button',{name:'上一个渲染事件'}));
 await screen.findByText('Event #1');expect(setLimit).toHaveBeenCalledWith(1);
 fireEvent.change(screen.getByLabelText('查找渲染事件'),{target:{value:'Ground'}});
 expect(screen.getByRole('button',{name:'Mesh Ground'})).toBeInTheDocument();
 panel.unmount();await waitFor(()=>expect(release).toHaveBeenCalledOnce());
});

it('keeps the slider active and sends the final drag position while a Player request is pending', async()=>{
 const capture=vi.fn().mockResolvedValue(Array.from({length:8},()=>({name:'Ground',kind:14})));
 let finish!:()=>void;
 const setLimit=vi.fn().mockImplementationOnce(()=>new Promise<void>(resolve=>{finish=resolve;})).mockResolvedValue(undefined);
 render(<FrameDebugger connected capture={capture} setLimit={setLimit} release={vi.fn().mockResolvedValue(undefined)}/>);
 fireEvent.click(screen.getByRole('button',{name:'抓取渲染帧'}));
 const slider=await screen.findByRole('slider');
 fireEvent.change(slider,{target:{value:'2'}});
 expect(slider).toBeEnabled();
 fireEvent.change(slider,{target:{value:'3'}});
 fireEvent.change(slider,{target:{value:'6'}});
 expect(screen.getByText('Event #6')).toBeInTheDocument();
 expect(setLimit.mock.calls).toEqual([[2]]);
 finish();await waitFor(()=>expect(setLimit.mock.calls).toEqual([[2],[6]]));
});

it('collapses contiguous render scopes without changing the draw index after a hierarchy break',async()=>{
 const events=[{name:'Camera/Opaque',kind:14},{name:'Camera/Opaque',kind:28},{name:'Camera/UI',kind:27}];
 const setLimit=vi.fn().mockResolvedValue(undefined);
 render(<FrameDebugger connected capture={vi.fn().mockResolvedValue(events)} setLimit={setLimit} release={vi.fn().mockResolvedValue(undefined)}/>);
 fireEvent.click(screen.getByText('抓取渲染帧'));const group=await screen.findByRole('button',{name:/▾ Camera/});
 fireEvent.click(group);expect(screen.queryByRole('button',{name:'SRPBatch Camera/UI'})).toBeNull();fireEvent.click(group);
 fireEvent.click(screen.getByRole('button',{name:'Mesh Camera/Opaque'}));await waitFor(()=>expect(setLimit).toHaveBeenCalledWith(1));
 fireEvent.click(screen.getByRole('button',{name:'SRPBatch Camera/UI'}));await waitFor(()=>expect(setLimit).toHaveBeenCalledWith(3));
});
