import { useRef, useState } from 'react';

const clamp = (height: number) => Math.min(900, Math.max(64, Math.round(height)));

export function useChartHeight(id: string, label: string) {
  const key = `upa.chartHeight.${id}`;
  const [height, setHeight] = useState<number | undefined>(() => {
    try {
      const saved = Number(localStorage.getItem(key));
      return Number.isFinite(saved) && saved > 0 ? clamp(saved) : undefined;
    } catch {
      return undefined;
    }
  });
  const drag = useRef<{ pointer: number; y: number; initial: number; saved?: number } | null>(null);

  function commit(value?: number) {
    setHeight(value);
    try {
      if (value === undefined) localStorage.removeItem(key);
      else localStorage.setItem(key, String(value));
    } catch {
      // The current window can still resize when storage is unavailable.
    }
  }

  const handle = <div
    role="separator" aria-orientation="horizontal" aria-label={`调整 ${label} 高度`}
    aria-valuemin={64} aria-valuemax={900} aria-valuenow={height}
    className="chart-height-handle" tabIndex={0} title="上下拖动调整高度，双击恢复自动高度"
    onClick={event => event.stopPropagation()}
    onDoubleClick={() => commit()}
    onPointerDown={event => {
      if (event.button !== 0 || drag.current) return;
      event.preventDefault();
      const initial = event.currentTarget.parentElement!.getBoundingClientRect().height;
      drag.current = { pointer: event.pointerId, y: event.clientY, initial, saved: height };
      event.currentTarget.setPointerCapture?.(event.pointerId);
    }}
    onPointerMove={event => {
      const start = drag.current;
      if (start && start.pointer === event.pointerId) setHeight(clamp(start.initial + event.clientY - start.y));
    }}
    onPointerUp={event => {
      const start = drag.current;
      if (!start || start.pointer !== event.pointerId) return;
      drag.current = null;
      commit(event.clientY === start.y ? start.saved : clamp(start.initial + event.clientY - start.y));
    }}
    onLostPointerCapture={() => {
      if (drag.current) setHeight(drag.current.saved);
      drag.current = null;
    }}
    onKeyDown={event => {
      if (event.key === 'Home') commit();
      else if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
        const current = height ?? event.currentTarget.parentElement!.getBoundingClientRect().height;
        commit(clamp(current + (event.key === 'ArrowUp' ? -10 : 10)));
      } else return;
      event.preventDefault();
    }}
  />;
  return { handle, height, style: height ? { flex: 'none', minHeight: 0, height } : undefined };
}
