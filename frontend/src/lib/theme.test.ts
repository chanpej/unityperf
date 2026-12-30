// @ts-ignore 项目没有安装 Node 类型。
import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

let systemChange: () => void;
let system: { matches: boolean };
async function load(saved?: string, dark = false) {
  vi.resetModules();
  localStorage.clear();
  if (saved) localStorage.setItem('upa.theme', saved);
  system = { matches: dark };
  vi.stubGlobal('matchMedia', () => Object.assign(system, { addEventListener: (_: string, handler: () => void) => { systemChange = handler; } }));
  return import('./theme');
}
const shown = () => document.documentElement.dataset.theme;
beforeEach(() => { delete document.documentElement.dataset.theme; });
afterEach(() => vi.unstubAllGlobals());

it('默认浅色，切换后记住', async () => {
  const { setThemeMode, watchTheme } = await load(undefined, true);
  expect(shown()).toBe('light');
  const seen = vi.fn();
  watchTheme(seen);
  setThemeMode('dark');
  setThemeMode('dark');
  expect(shown()).toBe('dark');
  expect(localStorage.getItem('upa.theme')).toBe('dark');
  expect(seen.mock.calls).toEqual([['light'], ['dark']]);
});

it('跟随系统时随系统设置变化，手动选择后不再跟随', async () => {
  const { setThemeMode } = await load('system', true);
  expect(shown()).toBe('dark');
  system.matches = false;
  systemChange();
  expect(shown()).toBe('light');
  setThemeMode('dark');
  systemChange();
  expect(shown()).toBe('dark');
});

it('另一个窗口切换后同步', async () => {
  await load();
  localStorage.setItem('upa.theme', 'dark');
  window.dispatchEvent(new StorageEvent('storage', { key: 'upa.theme' }));
  expect(shown()).toBe('dark');
});

it.each([['dark', false, 'dark'], ['system', true, 'dark'], ['system', false, 'light'], ['', true, 'light']])('启动脚本与主题模块结果一致：%s', async (saved, dark, want) => {
  await load(saved || undefined, dark);
  expect(shown()).toBe(want);
  delete document.documentElement.dataset.theme;
  new Function(readFileSync('public/theme.js', 'utf8'))();
  expect(shown()).toBe(want);
});

it('夜间模式给每个颜色变量都定义了值', () => {
  const css = readFileSync('src/desktop.css', 'utf8');
  const names = (selector: string) => [...css.slice(css.indexOf(selector)).split('}')[0].matchAll(/--([\w-]+):\s*(#|rgba)/g)].map(([, name]) => name).sort();
  expect(names(':root[data-theme=dark] {')).toEqual(names(':root {'));
});
