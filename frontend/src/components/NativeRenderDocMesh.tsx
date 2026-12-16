import { useMemo, useState } from 'react';
import type { RenderDocAction, RenderDocEvent } from '../../bindings/unityperf/services/models';

interface Vertex {index: number; x: number; y: number; z: number; w: number}
interface MeshEvent extends RenderDocEvent {meshTopology?: string; mesh?: Vertex[] | null}

// Clip each edge in homogeneous space before dividing by w. Positions behind
// the camera would otherwise generate a mirrored wireframe across the screen.
function edge(a: Vertex, b: Vertex, clip: boolean) {
  if (!a || !b) return '';
  let start = 0, end = 1;
  const planes = (v: Vertex) => [v.w + v.x, v.w - v.x, v.w + v.y, v.w - v.y, v.w - 1e-8];
  const first = planes(a), second = planes(b);
  if (!clip && (a.w <= 1e-8 || b.w <= 1e-8)) return '';
  for (let i = 0; clip && i < first.length; i++) {
    const p = first[i], q = second[i];
    if (!Number.isFinite(p) || !Number.isFinite(q) || (p < 0 && q < 0)) return '';
    if (p < 0) start = Math.max(start, p / (p - q));
    if (q < 0) end = Math.min(end, p / (p - q));
    if (start > end) return '';
  }
  function project(t: number) {
    const w = a.w + (b.w - a.w) * t;
    const x = (a.x + (b.x - a.x) * t) / w;
    const y = (a.y + (b.y - a.y) * t) / w;
    return ((1 + x) * 500).toFixed(2) + ' ' + ((1 - y) * 500).toFixed(2);
  }
  return 'M' + project(start) + 'L' + project(end);
}

function wireframe(data: Vertex[], topology: string, clip: boolean) {
  const segments: string[] = [];
  const connect = (a: number, b: number) => segments.push(edge(data[a], data[b], clip));
  const triangle = (a: number, b: number, c: number) => { connect(a, b); connect(b, c); connect(c, a); };
  switch (topology.toLowerCase().replace(/[_\s]/g, '')) {
    case 'trianglelist':
      for (let i = 2; i < data.length; i += 3) triangle(i - 2, i - 1, i);
      break;
    case 'trianglestrip':
      for (let i = 2; i < data.length; i++) triangle(i - 2, i - 1, i);
      break;
    case 'trianglefan':
      for (let i = 2; i < data.length; i++) triangle(0, i - 1, i);
      break;
    case 'linelist':
      for (let i = 1; i < data.length; i += 2) connect(i - 1, i);
      break;
    case 'linestrip':
      for (let i = 1; i < data.length; i++) connect(i - 1, i);
      break;
    default: return null;
  }
  return segments.join('');
}

function coordinate(n: number) {
  return Number.isFinite(n) ? Number(n.toPrecision(7)).toString() : '—';
}

export function NativeRenderDocMesh({event, action}: {event: MeshEvent; action: RenderDocAction}) {
  const [table, setTable] = useState(false);
  const topology = event.meshTopology || '';
  const vertices = event.mesh ?? [];
  const [clip, setClip] = useState(false);
  const path = useMemo(() => wireframe(vertices, topology, clip), [event.mesh, topology, clip]);
  // A fullscreen triangle normally covers the entire viewport and extends
  // beyond two edges. Fitting the projected mesh keeps all three edges visible.
  const box = useMemo(() => {
    let left = 0, top = 0, right = 1000, bottom = 1000;
    if (!clip) for (const p of vertices) {
      if (p.w <= 1e-8) continue;
      const x = (1+p.x/p.w)*500, y = (1-p.y/p.w)*500;
      left = Math.min(left,x); top = Math.min(top,y);
      right = Math.max(right,x); bottom = Math.max(bottom,y);
    }
    const pad = Math.max(right-left,bottom-top)*0.05;
    return [left-pad,top-pad,right-left+2*pad,bottom-top+2*pad].join(' ');
  }, [event.mesh, clip]);
  if (!vertices.length) return <div className="rdv-empty">
    <strong>此事件没有可用网格</strong>
    <p>{action.kind === 'draw' ? '未获取到顶点着色器的输出坐标。' : '请在左侧选择一个绘制事件。'}</p>
  </div>;
  return <>
    <div className="rdn-controls">
      <strong>{topology || '顶点着色器输出'}</strong>
      {!table && <label><input type="checkbox" checked={clip} onChange={e=>setClip(e.target.checked)}/> 裁剪至视口</label>}
      <div className="switcher">
        <button aria-pressed={!table} onClick={() => setTable(false)}>线框</button>
        <button aria-pressed={table} onClick={() => setTable(true)}>坐标表</button>
      </div>
    </div>
    {table ? <div className="rdn-scroll">
      <table className="rdn-table rdn-coordinates"><thead><tr>
        <th>顺序</th><th>索引</th><th>X</th><th>Y</th><th>Z</th><th>W</th>
      </tr></thead><tbody>
        {vertices.map((vertex, i) => <tr key={i}>
          <td>{i}</td><td>{vertex.index}</td>
          {[vertex.x, vertex.y, vertex.z, vertex.w].map((c, j) => <td key={j} title={String(c)}>{coordinate(c)}</td>)}
        </tr>)}
      </tbody></table>
    </div> : path ? <div className="rdn-wire">
      <svg viewBox={box} role="img" aria-label={'事件 ' + event.eventId + ' 的顶点输出线框'}>
        <rect x="0" y="0" width="1000" height="1000" fill="#f0f6ff" stroke="#adc3dc" vectorEffect="non-scaling-stroke"/>
        <path d="M0 500H1000M500 0V1000" stroke="#ccd5e4" fill="none" strokeDasharray="8 8" strokeWidth={2}/>
        <path d={path} stroke="currentColor" strokeWidth={1.6} vectorEffect="non-scaling-stroke" fill="none"/>
      </svg>
    </div> : <div className="rdv-empty">{path === null ? '当前拓扑暂不支持线框，请切换至坐标表。' : '此范围没有可见的线段。'}</div>}
    <div className="rdv-meta"><strong>VS 输出 · {vertices.length} 条{action.vertices > vertices.length && '（部分）'}</strong>
      <span>{table ? '裁剪坐标' : '投影坐标 X/W、Y/W'}</span>
    </div>
  </>;
}
