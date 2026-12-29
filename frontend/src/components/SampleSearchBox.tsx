import { useEffect, useRef } from 'react';
import { ChevronDown, ChevronUp, Search, X } from 'lucide-react';
import type { SearchDirection, SearchStatus } from '../lib/sampleSearch';

interface Props {
  query: string;
  status: SearchStatus | null;
  onQuery: (query: string) => void;
  onStep: (direction: SearchDirection) => void;
}

/** 像 Word 的查找一样，在当前帧的采样里逐个跳转。 */
export function SampleSearchBox({ query, status, onQuery, onStep }: Props) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey || event.key.toLowerCase() !== 'f') return;
      event.preventDefault();
      input.current?.focus();
      input.current?.select();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  const none = !status?.count;
  return (
    <div className="sample-search" role="search">
      <Search size={13} aria-hidden />
      <input ref={input} type="text" aria-label="搜索函数" placeholder="搜索函数（Ctrl+F）" spellCheck={false} value={query}
        onChange={(event) => onQuery(event.target.value)}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing) return; // 输入法正在选字。
          if (event.key === 'Enter') {
            event.preventDefault();
            onStep(event.shiftKey ? -1 : 1);
          } else if (event.key === 'Escape' && query) {
            event.preventDefault();
            event.stopPropagation();
            onQuery('');
          }
        }} />
      {query && <span className={status && none ? 'sample-search-count is-none' : 'sample-search-count'} role="status">
        {!status ? '' : none ? '无匹配' : status.index >= 0 ? `${status.index + 1} / ${status.count}` : `${status.count} 处`}
      </span>}
      {query && <button type="button" aria-label="清空搜索" title="清空（Esc）" onClick={() => { onQuery(''); input.current?.focus(); }}><X size={13} aria-hidden /></button>}
      <button type="button" aria-label="上一处" title="上一处（Shift+Enter）" disabled={none} onClick={() => onStep(-1)}><ChevronUp size={15} aria-hidden /></button>
      <button type="button" aria-label="下一处" title="下一处（Enter）" disabled={none} onClick={() => onStep(1)}><ChevronDown size={15} aria-hidden /></button>
    </div>
  );
}
