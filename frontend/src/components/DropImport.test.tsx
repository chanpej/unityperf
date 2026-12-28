import { act, createEvent, fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { DropImport } from './DropImport';

function setup({ busy = false, unsaved = false } = {}) {
  let drop!: (paths: string[]) => void;
  const off = vi.fn();
  const subscribe = (handler: typeof drop) => { drop = handler; return off; };
  const spies = { onLoad: vi.fn(), onSave: vi.fn(), onError: vi.fn() };
  const view = render(<DropImport busy={busy} subscribe={subscribe} checkUnsaved={async () => unsaved} {...spies} />);
  return { ...spies, ...view, off, drop: (...paths: string[]) => act(async () => drop(paths)) };
}

it('确认之后才加载，取消则什么都不做', async () => {
  const { drop, onLoad, unmount, off } = setup();
  await drop('D:\\录制\\主城.upac');
  expect(screen.getByRole('dialog', { name: '加载这个录制文件？' })).toHaveTextContent('主城.upac');
  expect(onLoad).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: '取消' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(onLoad).not.toHaveBeenCalled();

  await drop('D:\\录制\\主城.upac');
  fireEvent.click(screen.getByRole('button', { name: '加载' }));
  expect(onLoad).toHaveBeenCalledExactlyOnceWith('D:\\录制\\主城.upac');
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  unmount();
  expect(off).toHaveBeenCalled();
});

it('当前录制未保存时提醒，可以先保存或直接加载', async () => {
  const { drop, onLoad, onSave } = setup({ unsaved: true });
  await drop('a.upac');
  expect(screen.getByRole('dialog')).toHaveTextContent('当前录制还没保存');
  fireEvent.click(screen.getByRole('button', { name: '先保存' }));
  expect(onSave).toHaveBeenCalledOnce();
  expect(onLoad).not.toHaveBeenCalled();
  await drop('a.upac');
  fireEvent.click(screen.getByRole('button', { name: '不保存，直接加载' }));
  expect(onLoad).toHaveBeenCalledWith('a.upac');
});

it('文件不支持或正忙时只提示，不弹确认框', async () => {
  const idle = setup();
  await idle.drop('a.txt');
  expect(idle.onError).toHaveBeenCalledWith(expect.stringContaining('.upac'));
  idle.unmount();
  const busy = setup({ busy: true });
  await busy.drop('a.upac');
  expect(busy.onError).toHaveBeenCalledWith(expect.stringContaining('正在处理'));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('只在拖动文件时显示放置提示，拖出窗口后消失', () => {
  setup();
  const files = { dataTransfer: { types: ['Files'] } };
  fireEvent.dragEnter(document.body, { dataTransfer: { types: ['text/plain'] } });
  expect(screen.queryByTestId('drop-overlay')).not.toBeInTheDocument();
  const leave = (relatedTarget: Element | null) => {
    const event = createEvent.dragLeave(document.body, files);
    Object.defineProperty(event, 'relatedTarget', { value: relatedTarget });
    fireEvent(document.body, event);
  };
  fireEvent.dragEnter(document.body, files);
  leave(document.body);
  expect(screen.getByTestId('drop-overlay')).toBeInTheDocument();
  leave(null);
  expect(screen.queryByTestId('drop-overlay')).not.toBeInTheDocument();
  fireEvent.dragOver(document.body, files);
  fireEvent.drop(document.body, files);
  expect(screen.queryByTestId('drop-overlay')).not.toBeInTheDocument();
});

it('没有收到离开事件时，提示也会自动收起', () => {
  vi.useFakeTimers();
  try {
    setup();
    const files = { dataTransfer: { types: ['Files'] } };
    fireEvent.dragOver(document.body, files);
    act(() => vi.advanceTimersByTime(800));
    fireEvent.dragOver(document.body, files);
    act(() => vi.advanceTimersByTime(800));
    expect(screen.getByTestId('drop-overlay')).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(300));
    expect(screen.queryByTestId('drop-overlay')).not.toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});
