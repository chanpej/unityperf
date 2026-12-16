import { render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { MemoryWindow } from './MemoryWindow';
vi.mock('./MemoryInspector', () => ({ MemoryInspector: () => <div>Inspector</div> }));
vi.mock('../../bindings/unityperf/services/perfservice', () => ({ MemorySnapshotLibrary: async () => ({ records: [
  { id: '1', time: 1000, thumbnail: '/9j/test', sample: { source: 'snap', target: 'Capture A', rows: [] } },
  { id: '2', time: 2000, sample: { source: 'snap', target: 'Capture B', rows: [] } },
] }) }));
it('shows the recorded thumbnail and an explicit placeholder for older captures', async () => {
  render(<MemoryWindow />);
  const image = await screen.findByRole('img', { name: '采集时画面' });
  expect(image).toHaveAttribute('src', 'data:image/jpeg;base64,/9j/test');
  expect(screen.getByText('暂无画面')).toBeInTheDocument();
  expect(screen.getByText('Capture A')).toHaveAttribute('title', 'Capture A');
});
