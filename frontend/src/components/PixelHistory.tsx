import { useEffect, useState } from 'react';
import { Bug, Crosshair } from 'lucide-react';
import type { RenderDocAction, RenderDocTexture } from '../../bindings/unityperf/services/models';
import { gpuQuery } from '../lib/gpuQuery';
import { formatErrorMessage } from '../lib/userCancel';
import './PixelHistory.css';

type Pixel = {x: number; y: number};
type Sample = {rgba?: (number | string)[]; depth?: number; stencil?: number} | null;
interface Modification {
  eventId: number; name: string; draw: boolean;
  fragment?: number; primitive?: number; passed?: boolean; reason?: string;
  before?: Sample; after?: Sample; shader?: Sample;
}
interface History {
  mode: 'observed' | 'native';
  rows: Modification[];
  total: number;
  checked: number;
  truncated: boolean;
}
interface Props {
  session: string;
  preferObserved?: boolean;
  action: RenderDocAction;
  texture?: RenderDocTexture;
  pixel?: Pixel;
  onPixel: (pixel: Pixel) => void;
  onEvent: (eventId: number) => void;
  onDebug: (eventId: number) => void;
}

function format(n: number | string) {
  return typeof n === 'number' && !Number.isInteger(n) ? String(Number(n.toPrecision(6))) : String(n);
}

function Value({sample}: {sample?: Sample}) {
  if (!sample) return <span className="px-missing">—</span>;
  const rgba = sample.rgba;
  const rgb = rgba?.slice(0, 3);
  const swatch = rgb?.length === 3 && rgb.every(n => typeof n === 'number' && n >= 0 && n <= 1)
    ? 'rgb(' + rgb.map(n => Math.round(Number(n) * 255)).join(',') + ')' : undefined;
  return <div className="px-value">
    {rgba && <span title={rgba.join(', ')}>{swatch && <i style={{background:swatch}}/>}{rgba.map(format).join(' · ')}</span>}
    {sample.depth != null && <small>深度 {format(sample.depth)}</small>}
    {sample.stencil != null && <small>模板 {sample.stencil}</small>}
  </div>;
}

export function PixelHistory(props: Props) {
  const {texture, session, action, pixel} = props;
  if (!texture) return <div className="rdv-empty">请先在「纹理」中选择要检查的颜色或深度纹理。</div>;
  const x = pixel?.x ?? Math.floor(texture.width / 2);
  const y = pixel?.y ?? Math.floor(texture.height / 2);
  return <PixelQuery key={[session, action.eventId, texture.id].join('/')}
    {...props} texture={texture} pixel={{x,y}}/>;
}

function PixelQuery({session, action, texture, pixel, onPixel, onEvent, onDebug, preferObserved}: Props & {texture: RenderDocTexture; pixel: Pixel}) {
  const [coords, setCoords] = useState({x: String(pixel.x), y: String(pixel.y)});
  const [request, setRequest] = useState<Pixel & {offset: number}>();
  const [queried, setQueried] = useState<Pixel>();
  const [history, setHistory] = useState<History>();
  const [error, setError] = useState('');
  const [failedOnly, setFailedOnly] = useState(false);
  const [observe, setObserve] = useState(!!preferObserved && !/^D\d/.test(texture.format));
  const x = Number(coords.x), y = Number(coords.y);
  const valid = coords.x !== '' && coords.y !== '' && Number.isInteger(x) && Number.isInteger(y)
    && x >= 0 && y >= 0 && x < texture.width && y < texture.height;
  const edited = !!queried && (queried.x !== x || queried.y !== y || !valid);
  useEffect(() => {
    setCoords({x: String(pixel.x), y: String(pixel.y)});
  }, [pixel.x, pixel.y]);
  useEffect(() => {
    if (!request) return;
    let current = true;
    const {offset, x, y} = request;
    async function load() {
      try {
        const result = await gpuQuery<History>(session, action.eventId, 'pixel', {
          textureId: texture.id, x, y, offset, ...(observe ? {observe: true} : {}),
        });
        if (!current) return;
        setHistory(previous => offset && previous ? {
          ...result, checked: offset + result.checked, rows: [...previous.rows, ...result.rows],
        } : result);
      } catch (reason) {
        if (current) setError(formatErrorMessage(reason));
      } finally {
        if (current) setRequest(undefined);
      }
    }
    void load();
    return () => {current = false;};
  }, [request, session, action.eventId, texture.id, observe]);
  const observed = history?.mode === 'observed';
  const rows = history?.rows.filter(row => observed || !failedOnly || row.passed === false) ?? [];
  function load(offset: number) {
    if (request || !valid) return;
    setError('');
    if (!offset) setHistory(undefined);
    setQueried({x,y});
    onPixel({x,y});
    setRequest({offset,x,y});
  }
  return <section className="px-history" aria-label="像素历史">
    <form className="px-controls" onSubmit={e => {e.preventDefault(); load(0);}}>
      <div title={texture.name}><strong>{texture.name}</strong><small>{texture.width} × {texture.height} · 至事件 #{action.eventId}</small></div>
      {(['x','y'] as const).map(axis => <label key={axis}>{axis.toUpperCase()}
        <input className="input" type="number" aria-label={'像素 ' + axis.toUpperCase()} value={coords[axis]}
          disabled={!!request} min={0} max={(axis === 'x' ? texture.width : texture.height) - 1} step={1}
          onChange={e => setCoords({...coords, [axis]: e.target.value})}/>
      </label>)}
      <button type="button" className="tool-icon" title="选择纹理中心" aria-label="选择纹理中心" disabled={!!request}
        onClick={() => {
          const center = {x: Math.floor(texture.width / 2), y: Math.floor(texture.height / 2)};
          setCoords({x: String(center.x), y: String(center.y)});
          onPixel(center);
        }}><Crosshair size={15}/></button>
      <label title="逐次回放并比较实际颜色，适合复核驱动的片元测试结果"><input type="checkbox" checked={observe}
        disabled={!!request} onChange={e=>{setObserve(e.target.checked);setHistory(undefined);setError('');}}/>对比颜色</label>
      <button className="btn primary" disabled={!valid || !!request}>{request ? '正在查询…' : '查询像素历史'}</button>
    </form>
    {preferObserved && !observe && <small className="px-note">OpenGL ES 回放可能误报剔除或深度结果，建议用「对比颜色」复核。</small>}
    {!valid && <p className="px-note" role="alert">坐标应为整数，X 范围 0–{texture.width - 1}，Y 范围 0–{texture.height - 1}。</p>}
    {!edited && error && <p className="px-note" role="alert">{error}</p>}
    {!edited && history && <div className="px-summary">
      <strong>{observed ? '仅观测颜色变化' : '片元测试结果'}</strong>
      <span>已检查 {history.checked} / {history.total} · {history.rows.length} 条记录</span>
      {!observed && <label><input type="checkbox" checked={failedOnly} onChange={e => setFailedOnly(e.target.checked)}/>仅看失败</label>}
      {observed && <small>回放逐次比较绘制前后的 RGBA。相同颜色的写入无法识别，深度、片元测试及着色器结果不可用。</small>}
    </div>}
    {!edited && history ? <div className="px-results" aria-busy={!!request}>
      {!!rows.length && <table>
        <thead><tr><th>事件</th><th>写入前</th>{!observed && <th>着色器输出</th>}<th>写入后</th><th>操作</th></tr></thead>
        <tbody>{rows.map((row, i) => <tr key={i}>
          <td><strong>#{row.eventId}</strong> <span title={row.name}>{row.name}</span>
            {row.fragment != null && <small>片元 {row.fragment}{row.primitive != null && ' · 图元 ' + row.primitive}</small>}
            {!observed && <small data-passed={row.passed}>{row.passed ? '通过' : '失败'}{row.reason && ' · ' + row.reason}</small>}
          </td>
          <td><Value sample={row.before}/></td>
          {!observed && <td><Value sample={row.shader}/></td>}
          <td><Value sample={row.after}/></td>
          <td><button className="detail-link" aria-label={'定位事件 ' + row.eventId} onClick={() => onEvent(row.eventId)}>定位</button>
            {row.draw && <button className="detail-link" aria-label={'调试事件 ' + row.eventId} onClick={() => onDebug(row.eventId)}><Bug size={13}/>调试</button>}</td>
        </tr>)}</tbody>
      </table>}
      {!rows.length && <p className="px-note">{observed ? '在已检查的候选事件中未观测到颜色变化。'
        : failedOnly ? '没有失败的片元。' : '此坐标没有像素历史记录。'}</p>}
      {history.truncated && <button className="btn px-more" disabled={!!request} onClick={() => load(history.checked)}>检查更早的事件</button>}
    </div> : <div className="rdv-empty" role="status">
      {request ? '正在回放候选事件，请稍候…' : '在纹理中点选像素，或输入左上角为原点的坐标。使用 Mip 0、切片 0 和采样 0。'}
    </div>}
  </section>;
}
