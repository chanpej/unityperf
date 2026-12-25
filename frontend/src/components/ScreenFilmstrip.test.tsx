import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { ScreenFilmstrip } from './ScreenFilmstrip';

beforeEach(() => localStorage.clear());

it('uses the viewport to fetch screenshots and selects the associated frame', async () => {
  const shot = { id: '100', frame: 12, image: 'aW1hZ2U=', deltaMs: 42, captureMs: 180 };
  const sameImage = { ...shot, id: '200', frame: 16 };
  const fetchStrip = vi.fn(async () => ({ enabled: true, available: true, error: '', thumbnails: [shot, sameImage], selected: shot }));
  const onSelect = vi.fn();
  render(<ScreenFilmstrip fetchStrip={fetchStrip} setCapture={vi.fn()} connected start={10} count={10} selected={12} onSelect={onSelect} />);
  const thumbnail = await screen.findByRole('button', { name: '跳到采集帧 13' });
  expect(thumbnail).toHaveClass('is-selected');
  expect(screen.getByRole('button', { name: '跳到采集帧 17' })).not.toHaveClass('is-selected');
  await waitFor(() => expect(fetchStrip).toHaveBeenCalledWith(10, 10, 12));
  fireEvent.click(thumbnail);
  expect(onSelect).toHaveBeenCalledWith(12);
  expect(screen.getByAltText('选中帧附近的手机画面')).toHaveAttribute('src', 'data:image/jpeg;base64,aW1hZ2U=');
  expect(screen.getByRole('button', { name: '放大选中帧画面' })).toHaveAttribute('title', expect.stringContaining('估算偏移 +42 ms'));
});

it('prepares the wireless address before connecting and starts capture on that endpoint', async () => {
  const startWireless = vi.fn(async () => {});
  const enableWireless = vi.fn(async () => '192.168.0.7:5555');
  const props = { startWireless, enableWireless, setCapture: vi.fn(), start: 0, count: 0, selected: -1,
    onSelect: vi.fn(), fetchStrip: async () => ({ enabled: false, available: false, error: '', thumbnails: [], selected: null }) };
  const view = render(<ScreenFilmstrip {...props} connected={false} />);
  fireEvent.click(screen.getByLabelText('无线截图'));
  fireEvent.click(screen.getByRole('button', { name: '通过 USB 开启无线 ADB' }));
  await waitFor(() => expect(screen.getByLabelText('无线 ADB 地址')).toHaveValue('192.168.0.7:5555'));
  view.rerender(<ScreenFilmstrip {...props} connected />);
  fireEvent.click(screen.getByRole('button', { name: '采集截图' }));
  await waitFor(() => expect(startWireless).toHaveBeenCalledWith('192.168.0.7:5555'));
  expect(props.setCapture).not.toHaveBeenCalled();
});

it('places memory capture directly after the screenshot button and enables it for a connected Mini Game', () => {
  const props = { miniGame:true, fetchStrip:()=>new Promise<never>(()=>{}), setCapture:vi.fn(), start:0, count:0, selected:-1, onSelect:vi.fn() };
  const view = render(<ScreenFilmstrip {...props} connected={false} />);
  const button = screen.getByRole('button', { name:'Memory Profiler Capture' });
  expect(screen.getByRole('button', { name:'采集截图' }).nextElementSibling).toBe(button);
  expect(button).toBeDisabled();
  view.rerender(<ScreenFilmstrip {...props} connected />);
  expect(button).toBeEnabled();
});

it('compact mode puts screenshot settings in the 画面 menu without the memory capture button', async () => {
  const host = document.createElement('span');
  document.body.appendChild(host);
  const setCapture = vi.fn(async () => {});
  try {
    render(<ScreenFilmstrip controlHost={host} fetchStrip={async () => ({ enabled: false, available: false, error: '', thumbnails: [], selected: null })}
      setCapture={setCapture} startWireless={vi.fn()} connected start={0} count={10} selected={-1} onSelect={vi.fn()} />);
    expect(screen.queryByRole('button', { name: 'Memory Profiler Capture' })).toBeNull();
    const chip = screen.getByRole('button', { name: '画面' });
    expect(host).toContainElement(chip);
    fireEvent.click(chip);
    const panel = screen.getByRole('dialog', { name: '画面' });
    expect(within(panel).getByRole('checkbox', { name: '在时间轴上方显示缩略图' })).not.toBeChecked();
    expect(within(panel).getByRole('checkbox', { name: '无线截图' })).toBeInTheDocument();
    fireEvent.click(within(panel).getByRole('button', { name: '采集截图' }));
    await waitFor(() => expect(setCapture).toHaveBeenCalledWith(true));
    await waitFor(() => expect(within(panel).getByRole('checkbox', { name: '在时间轴上方显示缩略图' })).toBeChecked());
  } finally { host.remove(); }
});

const shot = { id: '1', frame: 3, image: 'aW1hZ2U=', deltaMs: 5, captureMs: 0, streamed: true };
const recorded = { enabled: false, available: true, error: '', thumbnails: [shot], selected: shot };
const stripProps = { fetchStrip: async () => recorded, setCapture: vi.fn(), start: 0, count: 10, selected: 3, onSelect: vi.fn() };

it('有截图时默认显示，关闭后重新进入页面仍保持关闭', async () => {
  const first = render(<ScreenFilmstrip {...stripProps} />);
  await screen.findByRole('button', { name: '跳到采集帧 4' });
  fireEvent.click(screen.getByRole('button', { name: '画面轨道' }));
  expect(screen.queryByRole('button', { name: '跳到采集帧 4' })).toBeNull();
  first.unmount();
  const second = render(<ScreenFilmstrip {...stripProps} />);
  await waitFor(() => expect(screen.getByRole('button', { name: '画面轨道' })).toHaveAttribute('aria-expanded', 'false'));
  fireEvent.click(screen.getByRole('button', { name: '画面轨道' }));
  await screen.findByRole('button', { name: '跳到采集帧 4' });
  second.unmount();
  render(<ScreenFilmstrip {...stripProps} />);
  await screen.findByRole('button', { name: '跳到采集帧 4' });
});

it('录制没有截图时不占用空间，即使上次选择了显示', async () => {
  localStorage.setItem('upa.screens.open', '1');
  const fetchStrip = vi.fn(async () => ({ ...recorded, available: false, thumbnails: [], selected: null }));
  const { container } = render(<ScreenFilmstrip {...stripProps} fetchStrip={fetchStrip} />);
  await waitFor(() => expect(fetchStrip).toHaveBeenCalled());
  expect(container.querySelector('.screen-filmstrip-row')).toBeNull();
});

it('点缩略图显示大图，再点同一张收起，点另一张则切换', async () => {
  const other = { ...shot, id: '2', frame: 7, image: 'b3RoZXI=' };
  const onSelect = vi.fn();
  const props = { ...stripProps, onSelect, fetchStrip: vi.fn(async (_: number, __: number, selected: number) => ({ ...recorded, thumbnails: [shot, other], selected: selected === 7 ? other : shot })) };
  const view = render(<ScreenFilmstrip {...props} />);
  const first = await screen.findByRole('button', { name: '跳到采集帧 4' });
  const large = () => screen.queryByAltText('选中帧附近的手机画面');
  expect(large()).toBeNull();
  expect(screen.queryByRole('checkbox', { name: /大图/ })).toBeNull();
  fireEvent.click(first);
  expect(first).toHaveAttribute('aria-pressed', 'true');
  expect(large()).toHaveAttribute('src', expect.stringContaining('aW1hZ2U='));
  fireEvent.click(screen.getByRole('button', { name: '跳到采集帧 8' }));
  expect(onSelect).toHaveBeenLastCalledWith(7);
  view.rerender(<ScreenFilmstrip {...props} selected={7} />);
  // 新的选中帧还没取回时，先用缩略图，不闪空。
  expect(large()).toHaveAttribute('src', expect.stringContaining('b3RoZXI='));
  fireEvent.click(screen.getByRole('button', { name: '跳到采集帧 8' }));
  expect(large()).toBeNull();
  expect(onSelect).toHaveBeenCalledTimes(2);
  expect(screen.getByRole('button', { name: '跳到采集帧 8' })).toHaveClass('is-selected');
});

it('存档带截图时总是默认显示，实时录制时关过也不影响', async () => {
  localStorage.setItem('upa.screens.open', '0');
  const live = render(<ScreenFilmstrip {...stripProps} />);
  await waitFor(() => expect(screen.getByRole('button', { name: '画面轨道' })).toHaveAttribute('aria-expanded', 'false'));
  live.unmount();
  const replay = render(<ScreenFilmstrip {...stripProps} replay />);
  await screen.findByRole('button', { name: '跳到采集帧 4' });
  // 看存档时关闭只影响这一份，不改实时录制的设置。
  localStorage.setItem('upa.screens.open', '1');
  fireEvent.click(screen.getByRole('button', { name: '画面轨道' }));
  expect(screen.queryByRole('button', { name: '跳到采集帧 4' })).toBeNull();
  expect(localStorage.getItem('upa.screens.open')).toBe('1');
  replay.unmount();
  render(<ScreenFilmstrip {...stripProps} replay />);
  await screen.findByRole('button', { name: '跳到采集帧 4' });
});

it('大图可继续放大并用 Esc 关闭', async () => {
  render(<ScreenFilmstrip {...stripProps} />);
  fireEvent.click(await screen.findByRole('button', { name: '跳到采集帧 4' }));
  fireEvent.click(await screen.findByRole('button', { name: '放大选中帧画面' }));
  expect(screen.getByRole('dialog', { name: '选中帧画面' })).toHaveTextContent('第 4 帧');
  fireEvent.keyDown(window, { key: 'Escape' });
  expect(screen.queryByRole('dialog', { name: '选中帧画面' })).toBeNull();
  expect(screen.getByAltText('选中帧附近的手机画面')).toBeInTheDocument();
});
