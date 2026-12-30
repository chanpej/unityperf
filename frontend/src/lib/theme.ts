import { useSyncExternalStore } from 'react';

/** system 跟随操作系统的浅色或深色设置。 */
export type ThemeMode = 'light' | 'dark' | 'system';
export type Theme = 'light' | 'dark';

const KEY = 'upa.theme';
const systemDark = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
const listeners = new Set<() => void>();

function load(): ThemeMode {
  try {
    const saved = localStorage.getItem(KEY);
    return saved === 'dark' || saved === 'system' ? saved : 'light';
  } catch {
    return 'light';
  }
}

let mode = load();
let theme = resolve();

function resolve(): Theme {
  return mode === 'dark' || (mode === 'system' && systemDark?.matches) ? 'dark' : 'light';
}

function apply() {
  theme = resolve();
  document.documentElement.dataset.theme = theme;
  listeners.forEach((listener) => listener());
}

export function setThemeMode(next: ThemeMode) {
  mode = next;
  try { localStorage.setItem(KEY, next); } catch { /* 存储不可用时只在本次有效 */ }
  apply();
}

apply();
systemDark?.addEventListener?.('change', apply);
// 内存快照是独立窗口，与主窗口共用存储。
window.addEventListener('storage', (event) => {
  if (event.key !== KEY && event.key !== null) return;
  mode = load();
  apply();
});

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** 立即以当前主题调用一次，之后每次变化再调用。 */
export function watchTheme(listener: (theme: Theme) => void) {
  let last: Theme | undefined;
  const report = () => { if (theme !== last) { last = theme; listener(theme); } };
  report();
  return subscribe(report);
}

export const useThemeMode = () => useSyncExternalStore(subscribe, () => mode);
/** 实际显示的主题。画布不受样式表控制，主题变化时要用它触发重画。 */
export const useTheme = () => useSyncExternalStore(subscribe, () => theme);

/** 画布里的底色、网格和文字。数据本身的颜色两种主题相同。 */
export const chartColors = {
  light: {
    surface: '#ffffff', surfaceVeil: 'rgba(255, 255, 255, 0.93)', gutter: '#f7f8fa', band: '#f4f6f9',
    label: '#656b77', text: '#505968', strong: '#344154', line: '#dde1e7', grid: '#e0e3e9',
    select: '#1265cd', cursor: '#0964cf', sampleCursor: '#d8e4fc', tag: '#182534',
  },
  dark: {
    surface: '#1b1e25', surfaceVeil: 'rgba(27, 30, 37, 0.93)', gutter: '#20242c', band: '#20242c',
    label: '#98a0ae', text: '#b4bac6', strong: '#d5dae3', line: '#343a46', grid: '#2c313b',
    select: '#7db8ff', cursor: '#6caeff', sampleCursor: '#5f7fb3', tag: '#3a4353',
  },
} as const satisfies Record<Theme, Record<string, string>>;
