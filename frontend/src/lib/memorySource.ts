/** 内存记录的来源名称。iPhone 的进程内存沿用存档里的 pss 类型，靠目标名称区分。 */
export function memorySourceLabel({ source, target }: { source: string; target: string }): string {
  if (source === 'snap') return 'Unity 快照';
  return target.startsWith('iPhone · ') ? 'iPhone 进程内存' : 'Android PSS';
}

/** iOS 只给出一个总数，即系统判断是否结束应用时使用的占用量。 */
export const memoryRowLabel = (name: string) => (name === 'Footprint' ? '内存占用（Footprint）' : name);
