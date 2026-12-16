import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PopoverButton, TrackMenu } from './TrackMenu';
import { energyTrackState } from './EnergyPanel';
import { screenTrackState } from './ScreenFilmstrip';

describe('TrackMenu', () => {
  it('点击打开设置面板并聚焦第一个控件，Esc 关闭后焦点回到按钮', () => {
    const onOpen = vi.fn();
    render(<TrackMenu name="功耗" icon={null} tone="live" state="4.53 W" detail="无线 ADB · 电池放电中" onOpen={onOpen}>
      <button type="button">开始采集</button>
    </TrackMenu>);
    const chip = screen.getByRole('button', { name: '功耗：4.53 W' });
    expect(chip).toHaveAttribute('title', '无线 ADB · 电池放电中');
    expect(chip).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(chip);
    expect(onOpen).toHaveBeenCalledOnce();
    expect(chip).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByRole('dialog', { name: '功耗：4.53 W' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '开始采集' })).toHaveFocus();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(chip).toHaveFocus();
  });

  it('点击面板内部保持打开，点击外部关闭，再次点击按钮收起', () => {
    render(<div><span>外部</span>
      <PopoverButton label="CPU Usage 操作指南" trigger="?"><p>面板内容</p></PopoverButton></div>);
    const button = screen.getByRole('button', { name: 'CPU Usage 操作指南' });
    fireEvent.click(button);
    fireEvent.pointerDown(screen.getByText('面板内容'));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    fireEvent.pointerDown(screen.getByText('外部'));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(button);
    fireEvent.click(button);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('采集轨道状态', () => {
  const base = { enabled: true, target: 'android:1', samples: 3, bins: [] };
  it('功耗按状态文字归类，采集中显示最新读数', () => {
    expect(energyTrackState(undefined, '', false)).toEqual({ tone: 'off' });
    expect(energyTrackState({ ...base, status: '正在检查无线 ADB 和电池供电状态' }, '', false)).toEqual({ tone: 'wait', state: '连接中' });
    expect(energyTrackState({ ...base, status: '已暂停' }, '', false)).toEqual({ tone: 'paused', state: '已暂停' });
    expect(energyTrackState({ ...base, status: '检测到外部供电，请拔线并移开无线充电器，放电后自动采集' }, '', false).tone).toBe('paused');
    expect(energyTrackState({ ...base, source: 'android-battery', status: '无线 ADB · 电池放电中',
      latest: { values: [4.53219, 1100, 3.8], name: '整机电池', pid: 0, seconds: 1 } }, '', false)).toEqual({ tone: 'live', state: '4.532 W' });
    expect(energyTrackState({ ...base, status: 'WeChat · PID 812' }, '', false)).toEqual({ tone: 'live', state: '采集中' });
    expect(energyTrackState({ ...base, status: 'adb: device offline' }, '', false)).toEqual({ tone: 'error', state: '异常' });
    expect(energyTrackState({ ...base, enabled: false, status: '' }, '', true)).toEqual({ tone: 'data', state: '回放' });
    expect(energyTrackState({ ...base, enabled: false, status: '' }, '', false)).toEqual({ tone: 'data', state: '已采集' });
    expect(energyTrackState({ ...base, status: '' }, '请先连接无线 ADB', false)).toEqual({ tone: 'error', state: '异常' });
  });

  it('画面按采集、已有截图和错误区分', () => {
    const strip = { enabled: false, available: false, error: '', thumbnails: [], selected: null };
    expect(screenTrackState(strip, '')).toEqual({ tone: 'off' });
    expect(screenTrackState({ ...strip, enabled: true }, '')).toEqual({ tone: 'live', state: '采集中' });
    expect(screenTrackState({ ...strip, available: true }, '')).toEqual({ tone: 'data', state: '已采集' });
    expect(screenTrackState({ ...strip, enabled: true, error: 'screencap failed' }, '')).toEqual({ tone: 'error', state: '异常' });
  });
});
