import { StrictMode } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { GPUCounters } from './GPUCounters';

const query = vi.hoisted(() => vi.fn());
vi.mock('../lib/gpuQuery', () => ({gpuQuery: query}));
const action = {eventId: 4, name: 'Terrain', kind: 'draw', depth: 1, vertices: 24, instances: 2};
const props = {session: 'a', action, onEvent: vi.fn()};
const duration = {id: 1, name: 'GPU Duration', description: 'Duration in seconds', category: 'GPU', unit: 's'};
const bytes = {id: 4000000, name: 'Bytes Read', description: 'Traffic', category: 'Bandwidth', unit: 'B'};
const catalog = {counters: [duration, bytes], rows: [], vendor: 'nVidia', degraded: false};
const result = {...catalog, rows: [
  {eventId: 5, name: 'Skybox', values: [0, '9007199254740993']},
  {eventId: 4, name: 'Terrain', values: [0.000004, '9007199254740992']},
  {eventId: 9, name: 'Blit', values: [0.000022, null]},
]};
const measure = () => screen.getByRole('button', {name:'采集计数器'});
const order = () => within(screen.getByRole('table')).getAllByRole('button', {name:/选择事件/}).map(b => b.textContent);

beforeEach(() => {vi.resetAllMocks();});

describe('GPUCounters', () => {
  it('enumerates once and measures only the selected counters on demand', async () => {
    query.mockResolvedValueOnce(catalog).mockResolvedValueOnce(result);
    const view = render(<StrictMode><GPUCounters {...props}/></StrictMode>);
    expect(await screen.findByText('本机回放 GPU · NVIDIA')).toBeVisible();
    expect(screen.getByText(/不能代表手机 GPU/)).toBeVisible();
    expect(query).toHaveBeenCalledExactlyOnceWith('a', 4, 'counters', {});
    expect(screen.getByLabelText('GPU Duration')).toBeChecked();
    fireEvent.change(screen.getByLabelText('搜索计数器'), {target: {value: 'bandwidth'}});
    expect(screen.queryByLabelText('GPU Duration')).toBeNull();
    fireEvent.click(screen.getByLabelText('Bytes Read'));
    fireEvent.click(measure());
    expect(await screen.findByText('0.004')).toBeVisible();
    expect(query).toHaveBeenLastCalledWith('a', 4, 'counters', {counterIds: [1, 4000000]});
    expect(screen.getByText('0')).toBeVisible();
    expect(screen.getByText('—')).toHaveAttribute('title', '无有效读数');
    expect(screen.getByText('9,007,199,254,740,993')).toBeVisible();
    expect(screen.getByRole('button', {name: '按GPU Duration (ms)排序'})).toBeVisible();
    expect(order()).toEqual(['#4', '#5', '#9']);
    const sort = screen.getByRole('button', {name: '按Bytes Read (B)排序'});
    fireEvent.click(sort);
    expect(order()).toEqual(['#5', '#4', '#9']);
    fireEvent.click(sort);
    expect(order()).toEqual(['#4', '#5', '#9']);
    fireEvent.change(screen.getByLabelText('筛选计数器事件'), {target: {value: 'sky'}});
    expect(order()).toEqual(['#5']);
    fireEvent.click(screen.getByText('Skybox'));
    expect(props.onEvent).toHaveBeenCalledWith(5);
    view.rerender(<StrictMode><GPUCounters {...props} action={{...action, eventId: 5}}/></StrictMode>);
    expect(screen.getByText('#5')).toHaveAttribute('aria-pressed', 'true');
    expect(query).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByLabelText('Bytes Read'));
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('filters the chosen column using displayed milliseconds and exact 64-bit counts', async () => {
    query.mockResolvedValueOnce(catalog).mockResolvedValueOnce(result);
    render(<GPUCounters {...props}/>);
    fireEvent.click(await screen.findByLabelText('Bytes Read'));
    fireEvent.click(measure());
    const column = await screen.findByLabelText('按计数器筛选');
    fireEvent.change(column, {target:{value:'0'}});
    const minimum = screen.getByLabelText('计数器最小值');
    fireEvent.change(minimum, {target:{value:'0.01'}});
    expect(order()).toEqual(['#9']);
    fireEvent.change(column, {target:{value:'1'}});
    fireEvent.change(minimum, {target:{value:'9007199254740993'}});
    expect(order()).toEqual(['#5']);
    fireEvent.change(column, {target:{value:'-1'}});
    expect(order()).toEqual(['#4','#5','#9']);
    expect(query).toHaveBeenCalledTimes(2);
  });

  it('retries enumeration and handles an unsupported replay driver', async () => {
    query.mockRejectedValueOnce(new Error('设备已断开')).mockResolvedValueOnce({...catalog, counters: [], degraded:true});
    render(<GPUCounters {...props}/>);
    expect(await screen.findByRole('alert')).toHaveTextContent('设备已断开');
    fireEvent.click(screen.getByRole('button', {name:'重试'}));
    expect(await screen.findByText(/没有提供可用/)).toBeVisible();
    expect(screen.getByText(/当前回放已降级/)).toBeVisible();
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('does not fabricate values on failure, empty selection or missing results', async () => {
    query.mockResolvedValueOnce(catalog).mockRejectedValueOnce(new Error('采集失败')).mockResolvedValueOnce(catalog);
    render(<GPUCounters {...props}/>);
    const checkbox = await screen.findByLabelText('GPU Duration');
    fireEvent.click(checkbox);
    expect(measure()).toBeDisabled();
    fireEvent.click(checkbox);
    fireEvent.click(measure());
    expect(await screen.findByRole('alert')).toHaveTextContent('采集失败');
    fireEvent.click(measure());
    expect(await screen.findByText(/未返回所选计数器/)).toBeVisible();
    expect(screen.queryByRole('table')).toBeNull();
  });

  it('ignores a stale catalog after switching captures', async () => {
    let finish!: (data: typeof catalog) => void;
    query.mockImplementationOnce(() => new Promise(resolve => {finish = resolve;})).mockResolvedValueOnce({...catalog, vendor:'AMD'});
    const view = render(<GPUCounters {...props}/>);
    await waitFor(() => expect(query).toHaveBeenCalledOnce());
    view.rerender(<GPUCounters {...props} session="b"/>);
    await screen.findByText('本机回放 GPU · AMD');
    finish(catalog);
    await waitFor(() => expect(screen.getByText('本机回放 GPU · AMD')).toBeVisible());
    expect(query).toHaveBeenLastCalledWith('b', 4, 'counters', {});
  });
});
