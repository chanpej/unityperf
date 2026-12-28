import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { MemoryCaptureButton } from './MemoryCaptureButton';

const service = vi.hoisted(() => ({
  CaptureMiniGameMemory: vi.fn(), CaptureUnityMemory: vi.fn(), GetMemoryCaptureProgress: vi.fn(),
}));
vi.mock('../../bindings/unityperf/services/perfservice', () => service);
beforeEach(() => vi.clearAllMocks());

it('shows transfer bytes without a fabricated percentage and clears progress on success', async () => {
  let finish!: (sample: object) => void;
  service.CaptureMiniGameMemory.mockReturnValue(new Promise(resolve => { finish = resolve; }));
  service.GetMemoryCaptureProgress.mockResolvedValue({ phase: 'receiving', receivedBytes: 1572864 });
  render(<MemoryCaptureButton miniGame connected />);
  fireEvent.click(screen.getByRole('button'));
  await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('已接收 1.5 MiB'), { timeout: 4000 });
  expect(screen.getByRole('progressbar')).not.toHaveAttribute('value');
  expect(screen.getByRole('button')).toBeDisabled();
  await act(async () => finish({ source: 'snap', target: 'test', rows: [] }));
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('已加入当前会话');
  expect(screen.getByRole('button')).toBeEnabled();
});

it('clears progress and allows retry after a capture error', async () => {
  service.CaptureMiniGameMemory.mockRejectedValue(new Error('capture timed out'));
  service.GetMemoryCaptureProgress.mockResolvedValue({ phase: 'waiting', receivedBytes: 0 });
  render(<MemoryCaptureButton miniGame connected />);
  fireEvent.click(screen.getByRole('button'));
  await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('capture timed out'), { timeout: 4000 });
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.getByRole('button')).toBeEnabled();
});
