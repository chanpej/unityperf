import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { MemoryInspector } from './MemoryInspector';
const api = vi.hoisted(() => ({ MemorySnapshotDetails: vi.fn() }));
vi.mock('../../bindings/unityperf/services/perfservice', () => api);
beforeEach(() => { api.MemorySnapshotDetails.mockResolvedValue({ nativeBytes: 3145728, managedHeapBytes: 8388608, managedStacksBytes: 0, nativeCaptured: true, managedCaptured: true, warnings: ['托管对象遍历尚未实现'], sections: [{ kind: 'Managed Heap', address: '0x8000', bytes: 8388608 }], objects: [
  { index: 0, name: 'atlas', type: 'Texture2D', bytes: 1048576, address: '0x1000', instanceId: 1, hideFlags: 0 },
  { index: 1, name: 'atlas', type: 'Texture2D', bytes: 1048576, address: '0x2000', instanceId: 2, hideFlags: 0 },
  { index: 2, name: 'mesh', type: 'Mesh', bytes: 1048576, address: '0x3000', instanceId: 3, hideFlags: 0 },
] }); });
it('inspects types, duplicate candidates and object details', async () => {
  render(<MemoryInspector id="snapshot-1" />);
  await screen.findByText('Allocated Memory Distribution');
  fireEvent.click(screen.getByRole('tab', { name: 'Unity Objects' }));
  fireEvent.click(screen.getByLabelText('Show Potential Duplicates Only'));
  expect(screen.queryByText('Mesh')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '▸ Texture2D' }));
  expect(screen.getAllByRole('button', { name: 'atlas' })[0]).toHaveClass('memory-child-name');
  fireEvent.click(screen.getByLabelText('Flatten Hierarchy'));
  expect(screen.getAllByRole('button', { name: 'atlas' })[0]).not.toHaveClass('memory-child-name');
  fireEvent.click(screen.getAllByRole('button', { name: 'atlas' })[0]);
  expect(screen.getByText('0x1000')).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('搜索对象'), { target: { value: 'nothing' } });
  expect(screen.getByText('没有匹配的对象。')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'All Of Memory' }));
  expect(screen.getByText('0x8000')).toBeInTheDocument();
});
it('ignores a stale response after selection changes', async () => {
  let resolve!: (value: unknown) => void;
  api.MemorySnapshotDetails.mockReturnValueOnce(new Promise(r => { resolve = r; }));
  const view = render(<MemoryInspector id="old" />);
  view.rerender(<MemoryInspector id="new" />);
  await screen.findByText('Allocated Memory Distribution');
  resolve({});
  await waitFor(() => expect(screen.getByText('Allocated Memory Distribution')).toBeInTheDocument());
});
