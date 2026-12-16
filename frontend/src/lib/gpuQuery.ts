import { AnalyzeRenderDocEvent } from '../../bindings/unityperf/services/perfservice';

export async function gpuQuery<T>(
  session: string, eventId: number, tool: 'pixel' | 'shader' | 'counters', params: object = {},
): Promise<T> {
  const result = await AnalyzeRenderDocEvent(session, eventId, tool, JSON.stringify(params));
  return JSON.parse(result) as T;
}
