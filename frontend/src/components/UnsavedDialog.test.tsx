import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { UnsavedDialog } from './UnsavedDialog';

it('默认焦点在保存上，三个选择互不混淆，Esc 等于取消', async () => {
  const props = { onClose: vi.fn(), onSave: vi.fn(), onDiscard: vi.fn() };
  const { rerender } = render(<UnsavedDialog open={false} {...props} />);
  expect(screen.queryByRole('dialog')).toBeNull();
  rerender(<UnsavedDialog open {...props} />);
  expect(screen.getByRole('dialog', { name: '当前录制还没保存' })).toHaveTextContent('没连上也一样');
  expect(screen.getByRole('button', { name: '先保存' })).toHaveFocus();
  await userEvent.click(screen.getByRole('button', { name: '先保存' }));
  expect(props.onSave).toHaveBeenCalledOnce();
  await userEvent.click(screen.getByRole('button', { name: '不保存，继续连接' }));
  expect(props.onDiscard).toHaveBeenCalledOnce();
  expect(props.onClose).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole('button', { name: '取消' }));
  await userEvent.keyboard('{Escape}');
  expect(props.onClose).toHaveBeenCalledTimes(2);
});
