import { describe, expect, it } from 'vitest';
import legacy from '../public/style.css?raw';
import desktop from './desktop.css?raw';

// 浅色主题叠加在旧深色样式表之上：只改背景不改文字颜色时，文字会和背景同色而看不见。
const sheets = [legacy, desktop];

function declarations(selector: string) {
  const found: Record<string, string> = {};
  for (const sheet of sheets) {
    const css = sheet.replace(/\/\*[\s\S]*?\*\//g, '');
    for (const [, selectors, body] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (!selectors.split(',').some((s) => s.trim() === selector)) continue;
      for (const decl of body.split(';')) {
        const at = decl.indexOf(':');
        if (at > 0) found[decl.slice(0, at).trim()] = decl.slice(at + 1).trim();
      }
    }
  }
  return found;
}

const root = declarations(':root');
function resolve(value: string): string {
  const v = value.match(/var\((--[\w-]+)\)/);
  return v ? resolve(root[v[1]]) : value;
}

function rgb(value: string) {
  const hex = resolve(value).match(/#([0-9a-f]{3,8})\b/i)?.[1];
  if (!hex) throw new Error(`不是十六进制颜色：${value}`);
  const full = hex.length <= 4 ? [...hex].map((c) => c + c).join('') : hex;
  return [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16) / 255);
}

function contrast(a: string, b: string) {
  const lum = (c: string) => {
    const [r, g, bl] = rgb(c).map((x) => (x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
  };
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const px = (value?: string) => Number(value?.match(/(-?\d+(?:\.\d+)?)px/)?.[1] ?? 0);
function verticalPadding(padding = '0') {
  const [top, , bottom = top] = padding.trim().split(/\s+/).map(px);
  return top + bottom;
}

describe('浅色主题控件尺寸', () => {
  it('Timeline 底栏的文字样式下拉框能完整显示文字', () => {
    // 全局 select 的内边距叠加旧样式表写死的高度，扣除上下 1px 边框后才是文字可用高度。
    const style = { ...declarations('select'), ...declarations('.cpu-timeline-label-style') };
    const fontSize = px(style['font-size']) || 12;
    const content = px(style.height) - verticalPadding(style.padding) - 2;
    expect(content).toBeGreaterThanOrEqual(Math.ceil(fontSize * 1.25));
  });
});

describe('浅色主题文字对比度', () => {
  const bodyColor = declarations('body').color;

  it.each(['.energy-panel .energy-toolbar', '.track-panel-head'])('%s 的外部供电提示使用清晰的红色', (parent) => {
    const style = declarations(`${parent} [role=status].is-external-power`);
    expect(style.color).toBe('var(--bad)');
    expect(contrast(style.color, root['--bg-panel'])).toBeGreaterThanOrEqual(4.5);
  });

  it.each(['.cpu-timeline-tip', '.cpu-sample-stack'])('%s 的文字在背景上清晰可读', (selector) => {
    const own = declarations(selector);
    const background = own.background ?? own['background-color'];
    expect(background, `${selector} 没有背景色`).toBeDefined();
    expect(contrast(own.color ?? bodyColor, background)).toBeGreaterThanOrEqual(4.5);
  });
});
