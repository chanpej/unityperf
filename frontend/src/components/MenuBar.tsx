import { Check } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { setThemeMode, useThemeMode, type ThemeMode } from '../lib/theme';

export type MenuId = 'file' | 'view';

interface Props {
  onImport: () => void;
  /** 省略时不显示保存命令。 */
  onExport?: () => void;
  onExportUnityData?: () => void;
  unityDataAvailable?: boolean;
  saving?: boolean;
  onClear: () => void;
  onFrames: () => void;
  onCheckUpdate?: () => void;
}

const THEMES: [ThemeMode, string][] = [['light', '浅色模式'], ['dark', '夜间模式'], ['system', '跟随系统']];

/** 主菜单栏：侧边栏功能迁入，主界面始终保持采集视图。 */
export function MenuBar({
  onImport, onExport, onExportUnityData, unityDataAvailable = true, saving, onClear, onFrames, onCheckUpdate,
}: Props) {
  const themeMode = useThemeMode();
  const [open, setOpen] = useState<MenuId | null>(null);
  const rootRef = useRef<HTMLElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(null);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(null);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const run = (fn: () => void) => {
    setOpen(null);
    fn();
  };

  const toggle = (id: MenuId) => {
    setOpen((cur) => (cur === id ? null : id));
  };

  return (
    <nav className="menubar" ref={rootRef} role="menubar" aria-label="主菜单" data-testid="menubar">
      <div className="menubar-item">
        <button
          type="button"
          className={`menubar-btn ${open === 'file' ? 'is-open' : ''}`}
          role="menuitem"
          aria-haspopup="true"
          aria-expanded={open === 'file'}
          onClick={() => toggle('file')}
          onMouseEnter={() => { if (open) setOpen('file'); }}
        >
          文件
        </button>
        {open === 'file' && (
          <div className="menubar-dropdown" role="menu">
            <button type="button" className="menubar-cmd" role="menuitem" onClick={() => run(onImport)}>
              加载数据
            </button>
            {onExport && <button type="button" className="menubar-cmd" role="menuitem" disabled={saving} onClick={() => run(onExport)}>
              保存数据 (.upac)
            </button>}
            {onExportUnityData && (
              <button type="button" className="menubar-cmd" role="menuitem" disabled={saving || !unityDataAvailable}
                title={unityDataAvailable ? undefined : '需要连续的原始录制。清空或暂停后续录的数据请保存为 UPAC。'}
                onClick={() => run(onExportUnityData)}>
                导出 Unity .data
              </button>
            )}

            <button type="button" className="menubar-cmd" role="menuitem" onClick={() => run(onClear)}>
              清空数据
            </button>
          </div>
        )}
      </div>
      <div className="menubar-item">
        <button
          type="button"
          className={`menubar-btn ${open === 'view' ? 'is-open' : ''}`}
          role="menuitem"
          aria-haspopup="true"
          aria-expanded={open === 'view'}
          onClick={() => toggle('view')}
          onMouseEnter={() => { if (open) setOpen('view'); }}
        >
          视图
        </button>
        {open === 'view' && (
          <div className="menubar-dropdown" role="menu">
            <button type="button" className="menubar-cmd" role="menuitem" onClick={() => run(onFrames)}>
              帧数据
            </button>
            <div className="menubar-sep" role="separator" />
            {THEMES.map(([mode, label]) => (
              <button key={mode} type="button" className="menubar-cmd menubar-choice" role="menuitemradio" aria-checked={themeMode === mode}
                onClick={() => run(() => setThemeMode(mode))}>
                {label}{themeMode === mode && <Check size={14} aria-hidden />}
              </button>
            ))}
          </div>
        )}
      </div>
      {onCheckUpdate && <button type="button" role="menuitem" className="menubar-btn" onMouseEnter={() => setOpen(null)} onClick={() => run(onCheckUpdate)}>检查更新</button>}
    </nav>
  );
}
