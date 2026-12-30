import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MenuBar } from './MenuBar';

function renderBar(over: Partial<Parameters<typeof MenuBar>[0]> = {}) {
  return render(
    <MenuBar
      onImport={vi.fn()}
      onExport={vi.fn()}
      onClear={vi.fn()}
      onFrames={vi.fn()}
      {...over}
    />,
  );
}

describe('MenuBar', () => {
  it('offers native Unity data export', async () => {
    const onExportUnityData = vi.fn();
    renderBar({ onExportUnityData });
    await userEvent.click(screen.getByRole('menuitem', { name: '文件' }));
    await userEvent.click(screen.getByRole('menuitem', { name: '导出 Unity .data' }));
    expect(onExportUnityData).toHaveBeenCalledOnce();
  });
  it('主菜单只展示文件、视图和检查更新', () => {
    renderBar({ onCheckUpdate: vi.fn() });
    expect(screen.getByTestId('menubar')).toBeInTheDocument();
    expect(screen.getAllByRole('menuitem').map(item => item.textContent)).toEqual(['文件', '视图', '检查更新']);
  });

  it('视图菜单切换夜间模式', async () => {
    renderBar();
    await userEvent.click(screen.getByRole('menuitem', { name: '视图' }));
    expect(screen.getByRole('menuitemradio', { name: '浅色模式' })).toBeChecked();
    await userEvent.click(screen.getByRole('menuitemradio', { name: '夜间模式' }));
    expect(document.documentElement.dataset.theme).toBe('dark');
    await userEvent.click(screen.getByRole('menuitem', { name: '视图' }));
    expect(screen.getByRole('menuitemradio', { name: '夜间模式' })).toBeChecked();
    await userEvent.click(screen.getByRole('menuitemradio', { name: '浅色模式' }));
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('文件菜单触发加载 / 保存 / 清空', async () => {
    const onImport = vi.fn();
    const onExport = vi.fn();
    const onClear = vi.fn();
    renderBar({ onImport, onExport, onClear });
    await userEvent.click(screen.getByRole('menuitem', { name: '文件' }));
    await userEvent.click(screen.getByRole('menuitem', { name: '加载数据' }));
    expect(onImport).toHaveBeenCalled();

    await userEvent.click(screen.getByRole('menuitem', { name: '文件' }));
    await userEvent.click(screen.getByRole('menuitem', { name: '保存数据 (.upac)' }));
    expect(onExport).toHaveBeenCalled();

    await userEvent.click(screen.getByRole('menuitem', { name: '文件' }));
    await userEvent.click(screen.getByRole('menuitem', { name: '清空数据' }));
    expect(onClear).toHaveBeenCalled();
  });


  it('视图菜单打开帧数据', async () => {
    const onFrames = vi.fn();
    renderBar({ onFrames });
    await userEvent.click(screen.getByRole('menuitem', { name: '视图' }));
    await userEvent.click(screen.getByRole('menuitem', { name: '帧数据' }));
    expect(onFrames).toHaveBeenCalled();
  });

  it('视图菜单只提供帧数据入口', async () => {
    renderBar();
    await userEvent.click(screen.getByRole('menuitem', { name: '视图' }));
    expect(screen.getAllByRole('menuitem', { name: '帧数据' })).toHaveLength(1);
    expect(screen.queryByRole('menuitem', { name: /Agent 面板/ })).not.toBeInTheDocument();
  });

  it('移到检查更新时收起视图菜单', async () => {
    renderBar({ onCheckUpdate: vi.fn() });
    await userEvent.click(screen.getByRole('menuitem', { name: '视图' }));
    expect(screen.getByRole('menu')).toBeInTheDocument();
    await userEvent.hover(screen.getByRole('menuitem', { name: '检查更新' }));
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();
  });
});

it('点击检查更新时通知主界面', async () => {
  const onCheckUpdate = vi.fn();
  renderBar({ onCheckUpdate });
  await userEvent.click(screen.getByRole('menuitem', { name: '检查更新' }));
  expect(onCheckUpdate).toHaveBeenCalledOnce();
});
