import { describe, expect, it } from 'vitest';
import { pickDroppedCapture } from './dropImport';

describe('pickDroppedCapture', () => {
  it('接受单个录制文件，忽略大小写和混入的其他文件', () => {
    expect(pickDroppedCapture(['D:\\录制\\主城.UPAC'])).toEqual({ path: 'D:\\录制\\主城.UPAC' });
    expect(pickDroppedCapture(['D:\\说明.txt', 'D:\\a.upac'])).toEqual({ path: 'D:\\a.upac' });
  });
  it('拒绝不支持的文件和多个录制文件', () => {
    expect(pickDroppedCapture(['D:\\a.upac.zip'])).toHaveProperty('error');
    expect(pickDroppedCapture([])).toHaveProperty('error');
    expect(pickDroppedCapture(['a.upac', 'b.upac'])).toHaveProperty('error');
  });
});
