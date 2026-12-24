import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ProgressPopup } from './ProgressPopup';

it('保存不完整时说明缺少什么，而不是显示保存完成', () => {
  const save = { path: 'D:\\a.upac', percent: 100, paths: ['D:\\a.upac'] };
  const view = render(<ProgressPopup progress={null} save={{ ...save, warnings: ['截图没有保存：超过上限'] }} />);
  expect(screen.getByRole('dialog', { name: '已保存，但不完整' })).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('截图没有保存：超过上限');
  expect(screen.getByRole('alert')).toHaveTextContent('录制仍保留在程序中');
  view.rerender(<ProgressPopup progress={null} save={{ ...save, warnings: [] }} />);
  expect(screen.getByRole('dialog', { name: '保存完成' })).toBeInTheDocument();
  expect(screen.queryByRole('alert')).toBeNull();
});
