const SUPPORTED = /\.(upac|uppc|data)$/i;

/** 从拖入的路径里选出要加载的录制文件，不合适时返回给用户看的原因。 */
export function pickDroppedCapture(paths: string[]): { path: string } | { error: string } {
  const captures = paths.filter((path) => SUPPORTED.test(path));
  if (captures.length === 0) return { error: '只能拖入 .upac 录制文件（也支持 .uppc 和 .data）。' };
  if (captures.length > 1) return { error: '一次只能加载一个录制文件，请只拖入一个。' };
  return { path: captures[0] };
}
