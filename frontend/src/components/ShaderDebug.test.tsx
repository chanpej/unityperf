import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ShaderDebug } from './ShaderDebug';

const gpuQuery = vi.hoisted(() => vi.fn());
vi.mock('../lib/gpuQuery', () => ({gpuQuery}));

const action = {name:'Draw', eventId:42, kind:'draw', depth:1, vertices:6, instances:2};
const base = {
  reason:'', supported:true, entry:'main', encoding:'SPIR-V', constants:[], inputs:[], steps:[], signature:[],
  files:[{index:0, name:'main.hlsl', text:'first\nsecond\nthird'}, {index:-1, name:'反汇编', text:'OpLoad\nOpStore'}],
};
const trace = {...base, inputs:[{name:'uv',value:'0.1, 0.2'}], steps:[
  {index:0, instruction:0, file:0, line:1, asmLine:1, stack:['main'], changes:[]},
  {index:1, instruction:6, file:0, line:3, asmLine:2, stack:['main','saturate'], changes:[{name:'r0', before:'0', after:'1'}]},
  {index:2, instruction:11, file:-1, asmLine:1, stack:[], changes:[]},
]};
const button = (name:string) => screen.getByRole('button', {name});
beforeEach(() => { gpuQuery.mockReset().mockResolvedValue(base); });

describe('ShaderDebug', () => {
  it('shows real shader data without offering unavailable stepping on GLES', async () => {
    gpuQuery.mockResolvedValue({...base, supported:false, reason:'OpenGL ES 不支持单步',
      files:[{index:0, name:'main.glsl', text:'void main() {}'}],
      signature:[{name:'color',value:'float × 4'}], constants:[{name:'u_Time',value:'42.5'}]});
    render(<StrictMode><ShaderDebug session="s" action={action}/></StrictMode>);
    expect(await screen.findByText('OpenGL ES 不支持单步')).toBeVisible();
    expect(screen.getByText('void main() {}')).toBeVisible();
    expect(screen.getByText('42.5')).toBeVisible();
    expect(screen.getByText('float × 4')).toBeVisible();
    expect(screen.queryByText('开始调试')).toBeNull();
    expect(gpuQuery).toHaveBeenCalledExactlyOnceWith('s',42,'shader',{stage:'pixel',trace:false});
  });

  it('steps and jumps within a bounded trace, highlights source and disassembly, and clears stale coordinates', async () => {
    gpuQuery.mockResolvedValueOnce(base).mockResolvedValueOnce({...trace,truncated:true});
    render(<ShaderDebug session="p" action={action} pixel={{x:19,y:8}}/>);
    fireEvent.click(await screen.findByText('开始调试'));
    expect(await screen.findByText('指令 #0')).toBeVisible();
    expect(screen.getByText('first').tagName).toBe('MARK');
    expect(gpuQuery).toHaveBeenLastCalledWith('p',42,'shader',{stage:'pixel',trace:true,x:19,y:8});
    expect(screen.getByText(/前 3 步/)).toBeVisible();
    expect(button('上一步')).toBeDisabled();
    fireEvent.click(button('下一步'));
    expect(screen.getByText('saturate')).toBeVisible();
    expect(screen.getByText('0 → 1')).toBeVisible();
    expect(screen.getByText('third').tagName).toBe('MARK');
    fireEvent.click(button('上一步'));
    const jump = screen.getByLabelText('跳转到步骤');
    fireEvent.change(jump,{target:{value:'2'}});
    fireEvent.blur(jump);
    expect(screen.getByText('OpLoad').tagName).toBe('MARK');
    expect(button('下一步')).toBeDisabled();
    fireEvent.change(screen.getByLabelText('执行进度'),{target:{value:'1'}});
    expect(screen.getByText('指令 #6')).toBeVisible();
    fireEvent.change(screen.getByLabelText('代码文件'),{target:{value:'-1'}});
    expect(screen.getByText('OpStore').tagName).toBe('MARK');
    fireEvent.click(button('跟随指令'));
    expect(screen.getByText('third').tagName).toBe('MARK');
    expect(gpuQuery).toHaveBeenCalledTimes(2);
    fireEvent.change(screen.getByLabelText('像素 X'),{target:{value:'20'}});
    expect(screen.queryByText('下一步')).toBeNull();
    expect(screen.queryByText('0.1, 0.2')).toBeNull();
  });

  it('switches stages without accepting a late fragment response', async () => {
    let finish!: (value:unknown) => void;
    gpuQuery.mockReturnValueOnce(new Promise(resolve => {finish=resolve;}));
    render(<ShaderDebug session="v" action={action}/>);
    await waitFor(() => expect(gpuQuery).toHaveBeenCalledOnce());
    fireEvent.click(button('顶点'));
    await screen.findByText('开始调试');
    await act(async () => finish({...base, supported:false, reason:'过期'}));
    expect(screen.queryByText('过期')).toBeNull();
    fireEvent.change(screen.getByLabelText('顶点序号'),{target:{value:'4'}});
    fireEvent.change(screen.getByLabelText('实例序号'),{target:{value:'1'}});
    gpuQuery.mockRejectedValueOnce(new Error('无可用调试轨迹'));
    fireEvent.click(button('开始调试'));
    expect(await screen.findByRole('alert')).toHaveTextContent('无可用调试轨迹');
    expect(gpuQuery).toHaveBeenLastCalledWith('v',42,'shader',{stage:'vertex',trace:true,vertex:4,instance:1});
  });

  it('only queries supported events and uses workgroup plus local thread coordinates for dispatches', async () => {
    const {rerender} = render(<ShaderDebug session="c" action={{...action,kind:'marker'}}/>);
    expect(gpuQuery).not.toHaveBeenCalled();
    rerender(<ShaderDebug session="c" action={{...action,kind:'dispatch',eventId:91}}/>);
    await screen.findByText('开始调试');
    fireEvent.change(screen.getByLabelText('组 X'),{target:{value:'2'}});
    fireEvent.change(screen.getByLabelText('线程 Z'),{target:{value:'-1'}});
    expect(button('开始调试')).toBeDisabled();
    fireEvent.change(screen.getByLabelText('线程 Z'),{target:{value:'5'}});
    gpuQuery.mockResolvedValueOnce(trace);
    fireEvent.click(button('开始调试'));
    await screen.findByText('指令 #0');
    expect(gpuQuery).toHaveBeenLastCalledWith('c',91,'shader',{stage:'compute',trace:true,
      groupX:2,groupY:0,groupZ:0,threadX:0,threadY:0,threadZ:5});
  });
});
