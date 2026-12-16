import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { RenderDocEvent, RenderDocIndex } from '../../bindings/unityperf/services/models';
import { RenderDocViewer } from './RenderDocViewer';

const api = vi.hoisted(() => ({
  AnalyzeRenderDocEvent: vi.fn(),
  OpenRenderDocReplay: vi.fn(), ReadRenderDocEvent: vi.fn(), CloseRenderDocReplay: vi.fn(),
  CopyRenderDocFiles: vi.fn(), OpenRenderDoc: vi.fn(),
}));
vi.mock('../../bindings/unityperf/services/perfservice', () => api);
const props = {tool: 'C:/RenderDoc/qrenderdoc.exe', path: 'D:\\Files\\frame-72.rdc', onBack: vi.fn()};
const texture = {id: '7123456789012345678', name: 'Color', width: 800, height: 600, format: 'RGBA8'};
const depth = {...texture, id: '7123456789012345679', name: 'Depth'};
const action = {eventId: 22, name: 'DrawIndexed', kind: 'draw', depth: 1, vertices: 24, instances: 2};
const index: RenderDocIndex = {
  session: 'one', version: '1.34', api: 'Vulkan', frame: 72, defaultEvent: 22, textures: [texture, depth],
  actions: [
    {...action, eventId: 2, depth: 0, name: 'Camera', kind: 'marker'},
    action, {...action, eventId: 33, name: 'Skybox'}, {...action, eventId: 40, depth: 0, name: 'Blit'},
  ],
};
const event = (eventId: number, textureId = ''): RenderDocEvent => ({
  eventId, textureId: textureId || texture.id, image: 'data:image/png;base64,AAAA', message: '', outputs: [texture.id],
  groups: [{name: 'Vertex shader', rows: [{name: 'Shader', value: 'Test Vertex ' + eventId}]}],
});
const button = (name: string) => screen.getByRole('button', {name});
beforeEach(() => {
  vi.resetAllMocks();
  api.OpenRenderDocReplay.mockResolvedValue(index);
  api.CloseRenderDocReplay.mockResolvedValue(undefined);
  api.ReadRenderDocEvent.mockImplementation(async (_session, id, textureId) => event(id, textureId));
});

describe('RenderDocViewer', () => {
  const tab = (name: string) => screen.getByRole('tab', {name});
  it('opens a textureless compute dispatch directly in the shader debugger',async()=>{
    api.OpenRenderDocReplay.mockResolvedValue({...index,textures:[],actions:[{...action,kind:'dispatch',name:'vkCmdDispatch'}]});
    api.AnalyzeRenderDocEvent.mockResolvedValue(JSON.stringify({
      supported:true,entry:'main',encoding:'SPIR-V',steps:[],constants:[],signature:[],inputs:[],files:[],
    }));
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    expect(await screen.findByText('计算着色器')).toBeVisible();
    expect(tab('Shader 调试')).toHaveAttribute('aria-selected','true');
    expect(await screen.findByLabelText('组 X')).toHaveValue(0);
    expect(screen.getByLabelText('线程 X')).toHaveValue(0);
  });
  it('ignores letterbox clicks, maps pixels to the source texture, and passes the chosen pixel to shader debugging', async () => {
    api.AnalyzeRenderDocEvent.mockResolvedValueOnce(JSON.stringify({
      mode:'native',total:1,checked:1,truncated:false,rows:[{eventId:22,name:'Draw',draw:true,passed:true}],
    })).mockResolvedValueOnce(JSON.stringify({
      supported:true,reason:'',files:[],entry:'main',encoding:'DXBC',inputs:[],signature:[],constants:[],steps:[],
    }));
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    const img = await screen.findByRole('img');
    Object.defineProperties(img, {naturalWidth:{value:400},naturalHeight:{value:300}});
    vi.spyOn(img,'getBoundingClientRect').mockReturnValue(new DOMRect(20,30,800,300));
    fireEvent.click(img,{clientX:100,clientY:105});
    expect(tab('纹理')).toHaveAttribute('aria-selected','true');
    fireEvent.click(img,{clientX:320,clientY:105});
    expect(tab('像素历史')).toHaveAttribute('aria-selected','true');
    expect(screen.getByLabelText('像素 X')).toHaveValue(200);
    expect(screen.getByLabelText('像素 Y')).toHaveValue(150);
    fireEvent.click(button('查询像素历史'));
    fireEvent.click(await screen.findByLabelText('调试事件 22'));
    expect(await screen.findByLabelText('像素 X')).toHaveValue(200);
    expect(screen.getByLabelText('像素 Y')).toHaveValue(150);
    expect(tab('Shader 调试')).toHaveAttribute('aria-selected','true');
  });
  it('uses observed color changes by default for the Android GLES replay',async()=>{
    api.OpenRenderDocReplay.mockResolvedValue({...index,api:'OpenGLES'});
    api.AnalyzeRenderDocEvent.mockResolvedValue(JSON.stringify({mode:'observed',total:1,checked:1,truncated:false,rows:[]}));
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    await screen.findByRole('img');
    fireEvent.click(tab('像素历史'));
    expect(screen.getByLabelText('对比颜色')).toBeChecked();
    fireEvent.click(button('查询像素历史'));
    await screen.findByText('仅观测颜色变化');
    expect(JSON.parse(api.AnalyzeRenderDocEvent.mock.calls[0][3])).toMatchObject({observe:true,textureId:texture.id});
  });
  it('preserves the same built-in replay, selected draw and full texture IDs across advanced and quick views', async () => {
    render(<RenderDocViewer {...props} tool="builtin"/>);
    await screen.findByText('Test Vertex 22');
    fireEvent.click(button('下一个事件'));
    await screen.findByText('Test Vertex 33');
    fireEvent.click(button('高级分析'));
    expect(tab('纹理')).toHaveAttribute('aria-selected', 'true');
    expect(screen.queryByText('外部打开')).toBeNull();
    fireEvent.click(button('4×'));
    expect(button('4×')).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(tab('资源'));
    fireEvent.change(screen.getByLabelText('筛选纹理资源'), {target:{value:depth.id}});
    expect(screen.queryByRole('button', {name:/查看纹理 Color/})).toBeNull();
    fireEvent.click(button('查看纹理 Depth #' + depth.id));
    await screen.findByRole('img', {name:'事件 33 · Depth'});
    expect(api.ReadRenderDocEvent).toHaveBeenLastCalledWith(index.session, 33, depth.id);
    fireEvent.click(button('快速查看'));
    expect(screen.getByRole('img')).toHaveAccessibleName('事件 33 · Depth');
    expect(api.OpenRenderDocReplay).toHaveBeenCalledOnce();
    expect(api.CloseRenderDocReplay).not.toHaveBeenCalled();
    expect(api.OpenRenderDoc).not.toHaveBeenCalled();
  });

  it('plots post-VS coordinates and exposes actual shader text, API calls, action counts and texture formats', async () => {
    const vertex = {x: 0, y: 0, z: 0, w: 2, index: 10};
    api.ReadRenderDocEvent.mockResolvedValueOnce({...event(22),
      meshTopology: 'TriangleList', mesh: [vertex, {...vertex, x: 1, index: 15}, {...vertex, y: 1, index: 7}],
      shaders: [{name:'VS', value:'vs entry()'}, {name:'PS', value:'ps entry()'}],
      apiEvents: [{name:'20', value:'vkCmdBindPipeline'}, {name:'22', value:'vkCmdDrawIndexed'}],
    });
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    await screen.findByText('Test Vertex 22');
    fireEvent.click(tab('网格'));
    const svg = screen.getByRole('img', {name:/顶点输出线框/});
    expect(svg.querySelector('path:last-child')?.getAttribute('d')).toContain('M500.00 500.00L750.00 500.00');
    fireEvent.click(screen.getByLabelText('裁剪至视口'));
    expect(screen.getByLabelText('裁剪至视口')).toBeChecked();
    fireEvent.click(button('坐标表'));
    expect(screen.getByText('15')).toBeVisible();
    fireEvent.click(tab('管线'));
    expect(screen.getByText('vs entry()')).toBeVisible();
    fireEvent.change(screen.getByLabelText('着色器阶段'), {target:{value:'PS'}});
    expect(screen.getByText('ps entry()')).toBeVisible();
    fireEvent.click(tab('API 调用'));
    expect(screen.getByText('vkCmdBindPipeline')).toBeVisible();
    fireEvent.change(screen.getByLabelText('筛选 API 调用'), {target:{value:'draw'}});
    expect(screen.queryByText('vkCmdBindPipeline')).toBeNull();
    expect(screen.getByText('vkCmdDrawIndexed')).toBeVisible();
    fireEvent.click(tab('统计'));
    expect(screen.getByText('事件分布 · 4')).toBeVisible();
    expect(screen.getByText('75.0%')).toBeVisible();
    expect(screen.getByText('纹理格式 · 2')).toBeVisible();
    fireEvent.click(tab('事件'));
    fireEvent.click(button('选择事件 Blit #40'));
    await waitFor(() => expect(api.ReadRenderDocEvent).toHaveBeenLastCalledWith('one', 40, ''));
  });

  it('fits a fullscreen triangle before optional viewport clipping',async()=>{
    const mesh=[[-1,-1],[-1,3],[3,-1]].map(([x,y],index)=>({x,y,index,z:0,w:1}));
    api.ReadRenderDocEvent.mockResolvedValue({...event(22),mesh,meshTopology:'Triangle List'});
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    await screen.findByText('Test Vertex 22');
    fireEvent.click(screen.getByRole('tab',{name:'网格'}));
    const line = screen.getByRole('img',{name:/顶点输出线框/}).querySelector('path:last-child')!;
    expect(line.getAttribute('d')).toContain('L2000.00 1000.00');
    fireEvent.click(screen.getByLabelText('裁剪至视口'));
    expect(line.getAttribute('d')).not.toContain('L2000.00 1000.00');
  });

  it('does not substitute mesh, shader text or API rows when the replay has none', async () => {
    render(<RenderDocViewer {...props} tool="builtin" initialAdvanced/>);
    await screen.findByText('Test Vertex 22');
    fireEvent.click(tab('网格'));
    expect(screen.getByText('此事件没有可用网格')).toBeVisible();
    fireEvent.click(tab('管线'));
    expect(screen.getByText('该阶段没有可用的着色器文本。')).toBeVisible();
    fireEvent.click(tab('API 调用'));
    expect(screen.getByText('此事件没有可用的 API 调用记录。')).toBeVisible();
  });

  it('opens once in StrictMode, selects the suggested event, steps through sparse IDs and closes on unmount', async () => {
    const view = render(<StrictMode><RenderDocViewer {...props}/></StrictMode>);
    expect(await screen.findByText('Test Vertex 22')).toBeVisible();
    expect(api.OpenRenderDocReplay).toHaveBeenCalledExactlyOnceWith(props.tool, props.path);
    expect(api.ReadRenderDocEvent).toHaveBeenCalledExactlyOnceWith('one', 22, '');
    expect(screen.getByText('frame-72.rdc')).toBeVisible();
    expect(screen.getByText('800 × 600 · RGBA8')).toBeVisible();
    fireEvent.click(screen.getByText('Vertex shader'));
    expect(screen.getByText('Test Vertex 22')).not.toBeVisible();
    fireEvent.click(button('下一个事件'));
    await screen.findByText('Test Vertex 33');
    expect(screen.getByRole('img')).toHaveAccessibleName('事件 33 · Color');
    fireEvent.click(button('上一个事件'));
    await screen.findByText('Test Vertex 22');
    view.unmount();
    expect(api.CloseRenderDocReplay).toHaveBeenCalledExactlyOnceWith('one');
  });

  it('folds subtrees and searches folded events by name or ID', async () => {
    render(<RenderDocViewer {...props}/>);
    await screen.findByText('Test Vertex 22');
    fireEvent.click(button('折叠 Camera'));
    expect(screen.queryByRole('button', {name: '#33 Skybox'})).toBeNull();
    expect(button('#40 Blit')).toBeVisible();
    const filter = screen.getByLabelText('筛选事件');
    fireEvent.change(filter, {target: {value: 'skybox'}});
    fireEvent.click(button('#33 Skybox'));
    await screen.findByText('Test Vertex 33');
    fireEvent.change(filter, {target: {value: '#22'}});
    expect(button('#22 DrawIndexed')).toBeVisible();
    fireEvent.change(filter, {target: {value: 'unknown'}});
    expect(screen.getByText('没有匹配的事件')).toBeVisible();
  });

  it('switches between output and other textures using 64-bit IDs without rounding, and restores auto output on step', async () => {
    render(<RenderDocViewer {...props}/>);
    await screen.findByText('Test Vertex 22');
    const selector = screen.getByLabelText('预览纹理');
    fireEvent.change(selector, {target: {value: depth.id}});
    expect(await screen.findByRole('img', {name: '事件 22 · Depth'})).toBeVisible();
    expect(api.ReadRenderDocEvent).toHaveBeenLastCalledWith('one', 22, depth.id);
    fireEvent.click(button('1:1'));
    expect(button('1:1')).toHaveAttribute('aria-pressed', 'true');
    const image = screen.getByRole('img');
    Object.defineProperties(image, {naturalWidth: {value: 400}, naturalHeight: {value: 300}});
    fireEvent.load(image);
    expect(screen.getByText('预览 400 × 300')).toBeVisible();
    expect(screen.getByText('800 × 600 · RGBA8')).toBeVisible();
    fireEvent.click(button('适配'));
    expect(button('适配')).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(button('下一个事件'));
    await screen.findByText('Test Vertex 33');
    expect(selector).toHaveValue('');
    expect(api.ReadRenderDocEvent).toHaveBeenLastCalledWith('one', 33, '');
  });

  it('coalesces rapid changes and never shows an earlier response for the current event', async () => {
    let finish!: (data: RenderDocEvent) => void;
    api.ReadRenderDocEvent.mockReturnValueOnce(new Promise(resolve => {finish = resolve;}));
    render(<RenderDocViewer {...props}/>);
    await waitFor(() => expect(api.ReadRenderDocEvent).toHaveBeenCalledOnce());
    fireEvent.click(button('下一个事件'));
    fireEvent.click(button('下一个事件'));
    expect(api.ReadRenderDocEvent).toHaveBeenCalledOnce();
    await act(async () => finish(event(22)));
    expect(api.ReadRenderDocEvent.mock.calls).toEqual([['one', 22, ''], ['one', 40, '']]);
    expect(screen.queryByText('Test Vertex 22')).toBeNull();
    expect(screen.getByText('Test Vertex 40')).toBeVisible();
  });

  it('keeps copy and external open available when local replay fails and permits retry', async () => {
    api.OpenRenderDocReplay.mockRejectedValueOnce(new Error('没有兼容的 GPU 驱动'));
    render(<RenderDocViewer {...props}/>);
    expect(await screen.findByRole('alert')).toHaveTextContent('没有兼容的 GPU 驱动');
    fireEvent.click(button('复制原文件'));
    await screen.findByText(/Ctrl\+V/);
    expect(api.CopyRenderDocFiles).toHaveBeenCalledWith([props.path]);
    fireEvent.click(button('外部打开'));
    await waitFor(() => expect(api.OpenRenderDoc).toHaveBeenCalledWith(props.tool, props.path));
    fireEvent.click(button('重试'));
    await screen.findByText('Test Vertex 22');
  });

  it('releases the session even if the user goes back before opening completes', async () => {
    let finish!: (data: RenderDocIndex) => void;
    api.OpenRenderDocReplay.mockReturnValueOnce(new Promise(resolve => {finish = resolve;}));
    const view = render(<RenderDocViewer {...props}/>);
    await waitFor(() => expect(api.OpenRenderDocReplay).toHaveBeenCalledOnce());
    fireEvent.click(button('返回'));
    expect(props.onBack).toHaveBeenCalledOnce();
    view.unmount();
    await act(async () => finish(index));
    expect(api.CloseRenderDocReplay).toHaveBeenCalledExactlyOnceWith('one');
    expect(api.ReadRenderDocEvent).not.toHaveBeenCalled();
  });

  it('can inspect properties without an output image, including after a failed read', async () => {
    api.ReadRenderDocEvent.mockRejectedValueOnce(new Error('读取失败'))
      .mockResolvedValueOnce({...event(22), image: '', message: '没有颜色附件'});
    render(<RenderDocViewer {...props}/>);
    expect(await screen.findByRole('alert')).toHaveTextContent('读取失败');
    fireEvent.click(button('重试'));
    await screen.findByText('没有颜色附件');
    expect(screen.getByText('Test Vertex 22')).toBeVisible();
    expect(screen.queryByRole('img')).toBeNull();
  });
});
