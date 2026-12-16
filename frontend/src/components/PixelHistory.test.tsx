import {act, fireEvent, render, screen, waitFor} from '@testing-library/react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import {PixelHistory} from './PixelHistory';

const query = vi.hoisted(() => vi.fn());
vi.mock('../lib/gpuQuery', () => ({gpuQuery: query}));
const texture = {id:'8123456789012345678', name:'Color', width:640, height:360, format:'RGBA8'};
const action = {eventId:104, depth:0, name:'Draw', kind:'draw', vertices:3, instances:1};
const props = {session:'one', texture, action, onPixel:vi.fn(), onEvent:vi.fn(), onDebug:vi.fn()};
const row = {eventId:100, name:'DrawIndexed', draw:true, before:{rgba:[0, 0.2, 0, 1]}, after:{rgba:[0.5, 0.2, 1, 1]}};
const observed = {mode:'observed', rows:[row], checked:64, total:80, truncated:true};
const run = () => screen.getByRole('button', {name:'查询像素历史'});
beforeEach(() => {vi.resetAllMocks(); query.mockResolvedValue(observed);});

describe('PixelHistory', () => {
  it('uses exact texture IDs and top-left integer coordinates, reports native fragment results and locates draws', async () => {
    query.mockResolvedValue({
      mode:'native', total:2, checked:2, truncated:false, rows:[
        {...row, passed:false, reason:'深度测试', fragment:1, primitive:9,
          shader:{rgba:[1,0,0,1], depth:0.25, stencil:0}},
        {...row, eventId:99, passed:true, name:'Clear', draw:false},
      ],
    });
    render(<PixelHistory {...props} pixel={{x:5,y:7}}/>);
    expect(screen.getByLabelText('像素 X')).toHaveValue(5);
    expect(screen.getByLabelText('像素 Y')).toHaveValue(7);
    fireEvent.click(run());
    await screen.findByText('失败 · 深度测试');
    expect(query).toHaveBeenCalledExactlyOnceWith('one',104,'pixel',{textureId:texture.id,x:5,y:7,offset:0});
    expect(screen.getByText('片元 1 · 图元 9')).toBeVisible();
    expect(screen.getByText('深度 0.25')).toBeVisible();
    expect(screen.getByText('模板 0')).toBeVisible();
    expect(screen.getByText('通过')).toBeVisible();
    expect(screen.queryByLabelText('调试事件 99')).toBeNull();
    fireEvent.click(screen.getByLabelText('仅看失败'));
    expect(screen.queryByText('通过')).toBeNull();
    fireEvent.click(screen.getByLabelText('定位事件 100'));
    fireEvent.click(screen.getByLabelText('调试事件 100'));
    expect(props.onEvent).toHaveBeenCalledWith(100);
    expect(props.onDebug).toHaveBeenCalledWith(100);
  });

  it('labels observed changes without inventing pass, failure or shader data, and continues at the candidate offset', async () => {
    render(<PixelHistory {...props}/>);
    expect(screen.getByLabelText('像素 X')).toHaveValue(320);
    fireEvent.change(screen.getByLabelText('像素 Y'), {target:{value:'0'}});
    fireEvent.click(run());
    await screen.findByText('仅观测颜色变化');
    expect(props.onPixel).toHaveBeenCalledWith({x:320,y:0});
    expect(screen.getByText('0 · 0.2 · 0 · 1')).toBeVisible();
    expect(screen.getByText('0.5 · 0.2 · 1 · 1')).toBeVisible();
    expect(screen.queryByText('着色器输出')).toBeNull();
    expect(screen.queryByText('仅看失败')).toBeNull();
    expect(screen.queryByText('通过')).toBeNull();
    query.mockResolvedValueOnce({...observed, checked:16, truncated:false, rows:[{...row, eventId:3}]});
    fireEvent.click(screen.getByText('检查更早的事件'));
    await screen.findByText('已检查 80 / 80 · 2 条记录');
    expect(query).toHaveBeenLastCalledWith('one',104,'pixel',{textureId:texture.id,x:320,y:0,offset:64});
    expect(screen.getByLabelText('定位事件 100')).toBeVisible();
    expect(screen.getByLabelText('定位事件 3')).toBeVisible();
    expect(screen.queryByText('检查更早的事件')).toBeNull();
  });

  it('prevents out-of-bounds requests and reports missing textures and replay failures', async () => {
    const view = render(<PixelHistory {...props} texture={undefined}/>);
    expect(screen.getByText(/请选择|请先在/)).toBeVisible();
    view.rerender(<PixelHistory {...props}/>);
    for (const value of ['640','-1','0.25','']) {
      fireEvent.change(screen.getByLabelText('像素 X'), {target:{value}});
      expect(run()).toBeDisabled();
    }
    expect(query).not.toHaveBeenCalled();
    fireEvent.click(screen.getByLabelText('选择纹理中心'));
    query.mockRejectedValueOnce(new Error('此回放设备只能观察颜色变化'));
    fireEvent.click(run());
    expect(await screen.findByRole('alert')).toHaveTextContent('此回放设备只能观察颜色变化');
  });

  it('ignores late histories after the selected event changes', async () => {
    let finish!: (value: typeof observed) => void;
    query.mockReturnValueOnce(new Promise(resolve => {finish = resolve;}));
    const view = render(<PixelHistory {...props}/>);
    fireEvent.click(run());
    await waitFor(() => expect(query).toHaveBeenCalledOnce());
    view.rerender(<PixelHistory {...props} action={{...action, eventId:70}}/>);
    await act(async () => finish(observed));
    expect(screen.queryByText('DrawIndexed')).toBeNull();
    query.mockResolvedValueOnce({...observed, rows:[]});
    fireEvent.click(run());
    expect(await screen.findByText(/未观测到颜色变化/)).toBeVisible();
  });
});
