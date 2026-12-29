import { describe, expect, it } from 'vitest';
import { matchAt, stepMatch } from './sampleSearch';

describe('sampleSearch', () => {
  it('不区分大小写，空内容不匹配', () => {
    expect(matchAt('PlayerLoop.Update', 'update')).toBe(11);
    expect(matchAt('PlayerLoop', 'render')).toBe(-1);
    expect(matchAt('PlayerLoop', '')).toBe(-1);
  });

  it('从选中项继续查找，到头后循环', () => {
    const order = ['a', 'b', 'c', 'd'];
    const matches = new Set(['b', 'd']);
    expect(stepMatch(order, matches, '', 1)).toBe('b');
    expect(stepMatch(order, matches, '', -1)).toBe('d');
    expect(stepMatch(order, matches, 'b', 1)).toBe('d');
    expect(stepMatch(order, matches, 'd', 1)).toBe('b');
    expect(stepMatch(order, matches, 'b', -1)).toBe('d');
    expect(stepMatch(order, matches, 'c', 1)).toBe('d');
    expect(stepMatch(order, matches, 'c', -1)).toBe('b');
    expect(stepMatch(order, new Set(['b']), 'b', 1)).toBe('b');
    expect(stepMatch(order, new Set(), 'b', 1)).toBeUndefined();
    expect(stepMatch([], new Set(), '', 1)).toBeUndefined();
  });
});
