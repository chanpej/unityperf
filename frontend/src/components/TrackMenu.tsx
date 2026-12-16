import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { ChevronDown } from 'lucide-react';

export type TrackTone = 'off' | 'live' | 'wait' | 'paused' | 'error' | 'data';

interface PopoverButtonProps {
  /** 按钮的可访问名称。 */
  label: string;
  trigger: ReactNode;
  children: ReactNode;
  className?: string;
  title?: string;
  width?: number;
  align?: 'start' | 'end';
  onOpen?: () => void;
}

const FOCUSABLE = 'button:not(:disabled),input:not(:disabled),select:not(:disabled),[tabindex]:not([tabindex="-1"])';

/**
 * 模块行里的下拉面板。面板挂到 body 并用 fixed 定位，避免被可横向滚动的工具行裁切；
 * Esc 或点击面板外关闭，Esc 关闭后焦点回到按钮。
 */
export function PopoverButton({ label, trigger, children, className, title, width = 340, align = 'start', onOpen }: PopoverButtonProps) {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState({ top: 0, left: 0, width });
  const button = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const id = useId();
  const onOpenRef = useRef(onOpen);
  onOpenRef.current = onOpen;

  const place = useCallback(() => {
    const rect = button.current?.getBoundingClientRect();
    if (!rect) return;
    const w = Math.min(width, window.innerWidth - 16);
    const preferred = align === 'end' ? rect.right - w : rect.left;
    setPos({ top: rect.bottom + 6, left: Math.max(8, Math.min(preferred, window.innerWidth - w - 8)), width: w });
  }, [align, width]);

  useLayoutEffect(() => {
    if (!open) return;
    place();
    panel.current?.querySelector<HTMLElement>(FOCUSABLE)?.focus();
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    const down = (event: PointerEvent) => {
      const target = event.target as Node;
      if (button.current?.contains(target) || panel.current?.contains(target)) return;
      setOpen(false);
    };
    const key = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      setOpen(false);
      button.current?.focus();
    };
    window.addEventListener('pointerdown', down, true);
    window.addEventListener('keydown', key);
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('pointerdown', down, true);
      window.removeEventListener('keydown', key);
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [open, place]);

  return <>
    <button ref={button} type="button" className={className} title={title} aria-label={label}
      aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? id : undefined}
      onClick={() => setOpen((value) => {
        if (!value) onOpenRef.current?.();
        return !value;
      })}>
      {trigger}
    </button>
    {open && createPortal(
      <div ref={panel} id={id} role="dialog" aria-label={label} className="track-panel"
        style={{ top: pos.top, left: pos.left, width: pos.width }}>
        {children}
      </div>,
      document.body,
    )}
  </>;
}

interface TrackMenuProps {
  name: string;
  icon: ReactNode;
  tone: TrackTone;
  /** 按钮上的简短状态，例如“4.53 W”“已暂停”。 */
  state?: string;
  /** 完整状态，用于悬停提示。 */
  detail?: string;
  onOpen?: () => void;
  children: ReactNode;
}

/** 采集轨道按钮：外观与模块开关一致，状态点表示采集情况，点开是这条轨道的设置。 */
export function TrackMenu({ name, icon, tone, state, detail, onOpen, children }: TrackMenuProps) {
  return <PopoverButton label={state ? `${name}：${state}` : name} title={detail || undefined}
    className={`profiler-mod track-chip tone-${tone}`} onOpen={onOpen}
    trigger={<>
      {icon}
      <span>{name}</span>
      {state && <span className="track-state"><i aria-hidden />{state}</span>}
      <ChevronDown className="track-caret" size={13} aria-hidden />
    </>}>
    {children}
  </PopoverButton>;
}
