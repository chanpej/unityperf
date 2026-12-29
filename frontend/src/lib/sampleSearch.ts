import type { MutableRefObject } from 'react';

export type SearchDirection = 1 | -1;
/** index 是当前选中的匹配项，没有选中任何匹配项时为 -1。 */
export interface SearchStatus { count: number; index: number }

/** 搜索框与当前视图之间的联系：视图上报匹配数，搜索框让视图跳到上一处或下一处。 */
export interface SampleSearch {
  query: string;
  step: MutableRefObject<((direction: SearchDirection) => void) | null>;
  onStatus: (status: SearchStatus | null) => void;
}

/** 返回匹配文字在 name 中的位置，不区分大小写，没有则为 -1。query 需已转为小写。 */
export function matchAt(name: string, query: string): number {
  return query ? name.toLowerCase().indexOf(query) : -1;
}

/** 从选中项出发找下一处匹配，到头后从另一端继续。order 是全部条目的显示顺序。 */
export function stepMatch(order: string[], matches: Set<string>, selected: string, direction: SearchDirection): string | undefined {
  const at = order.indexOf(selected);
  const from = at >= 0 ? at : direction > 0 ? -1 : order.length;
  for (let i = 1; i <= order.length; i++) {
    const id = order[(from + direction * i + order.length * 2) % order.length];
    if (matches.has(id)) return id;
  }
  return undefined;
}
