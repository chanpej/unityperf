import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ADBLogView } from './ADBLogView';
const save = vi.hoisted(() => vi.fn());
vi.mock('@wailsio/runtime', () => ({ Dialogs: { SaveFile: async () => 'logs.txt' } }));
vi.mock('../../bindings/unityperf/services/perfservice', () => ({ SaveADBLogText: save }));
it('exports only checked rows in original order including stack traces', async () => {
  const w = '12-02 10:00:00.000 1 2 W Unity: low';
  const info = '12-02 10:00:01.000 1 2 I Unity: other';
  const e = '12-02 10:00:02.000 1 2 E Unity: failed\n  stack';
  render(<ADBLogView phones={[{serial:'phone', model:'test'}]} read={async () => [w,info,e].join('\n')} />);
  const third = await screen.findByLabelText('选择第 3 条日志');
  fireEvent.click(third);
  fireEvent.click(screen.getByLabelText('选择第 1 条日志'));
  expect(screen.getByText(w)).toHaveAttribute('data-priority','W');
  expect(screen.getByText(/E Unity: failed/)).toHaveAttribute('data-priority','E');
  fireEvent.click(screen.getByRole('button',{name:'导出选中 (2)'}));
  await waitFor(() => expect(save).toHaveBeenCalledWith('logs.txt',w+'\n'+e));
  fireEvent.click(screen.getByRole('button',{name:'继续刷新'}));
  expect(screen.getByRole('button',{name:'导出选中 (0)'})).toBeDisabled();
});

it('clears the displayed buffer and shows only newer entries on re-opening', async () => {
  const old = '12-03 12:00:00.001 1 2 W Unity: old';
  const fresh = '12-03 12:00:00.002 1 2 W Unity: fresh';
  const props = {phones:[{serial:'clear-test',model:'phone'}], read:vi.fn().mockResolvedValueOnce(old).mockResolvedValue([old,fresh].join('\n'))};
  const view = render(<ADBLogView {...props} />);
  await screen.findByText(old);
  fireEvent.click(screen.getByRole('button',{name:'清空日志'}));
  expect(screen.queryByText(old)).toBeNull();
  view.unmount(); render(<ADBLogView {...props} />);
  await screen.findByText(fresh); expect(screen.queryByText(old)).toBeNull();
});
