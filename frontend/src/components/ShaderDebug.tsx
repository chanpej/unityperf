import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { RenderDocAction } from '../../bindings/unityperf/services/models';
import { gpuQuery } from '../lib/gpuQuery';
import './ShaderDebug.css';

type Stage = 'pixel' | 'vertex' | 'compute';
type Props = { session: string; action: RenderDocAction; pixel?: {x: number; y: number} };
type Field = {name: string; value: string};
type Source = {index: number; name: string; text: string};
type Step = {
  index: number; instruction: number; flags?: string; stack: string[];
  changes: {name: string; before: string; after: string}[];
  file?: number; line?: number; asmLine?: number; limited?: boolean;
};
type ShaderReply = {
  supported: boolean; reason: string; entry: string; encoding: string;
  files: Source[]; inputs: Field[]; signature: Field[]; constants: Field[]; steps: Step[];
  truncated?: boolean; codeLimited?: boolean; constantsLimited?: boolean;
};
const fields: Record<Stage, [string, string][]> = {
  pixel: [['x', '像素 X'], ['y', '像素 Y']],
  vertex: [['vertex', '顶点序号'], ['instance', '实例序号']],
  compute: [['groupX', '组 X'], ['groupY', '组 Y'], ['groupZ', '组 Z'],
            ['threadX', '线程 X'], ['threadY', '线程 Y'], ['threadZ', '线程 Z']],
};

export function ShaderDebug(props: Props) {
  const {session, action, pixel} = props;
  const [choice, setChoice] = useState<Stage>('pixel');
  if (action.kind !== 'draw' && action.kind !== 'dispatch') return <p className="rdn-message">
    请在事件列表中选择绘制或计算调度，再查看着色器。
  </p>;
  const stage = action.kind === 'dispatch' ? 'compute' : choice;
  const key = [session, action.eventId, stage, pixel?.x, pixel?.y].join('/');
  return <Invocation key={key} {...props} stage={stage} change={setChoice}/>;
}

function Invocation({session, action, pixel, stage, change}: Props & {stage: Stage; change: (s: Stage) => void}) {
  const [args, setArgs] = useState<Record<string, string>>(() =>
    Object.fromEntries(fields[stage].map(([key]) => [key,
      String(key === 'x' ? pixel?.x ?? 0 : key === 'y' ? pixel?.y ?? 0 : 0)])));
  const [result, setResult] = useState<ShaderReply>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState('');
  const [cursor, setCursor] = useState(0);
  const generation = useRef(0);
  const eventId = action.eventId;
  const run = useCallback(async (values?: Record<string, number>) => {
    const token = ++generation.current;
    setBusy(true);
    setError('');
    try {
      const data = await gpuQuery<ShaderReply>(session, eventId, 'shader', {stage, trace: !!values, ...values});
      if (token !== generation.current) return;
      setResult(data);
      setCursor(0);
    } catch (e) {
      if (token === generation.current) setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (token === generation.current) setBusy(false);
    }
  }, [session, eventId, stage]);
  useEffect(() => {
    const token = ++generation.current;
    // Defer until the selected invocation is still mounted after StrictMode's first pass.
    queueMicrotask(() => { if (generation.current === token) void run(); });
    return () => { generation.current++; };
  }, [run]);

  const steps = result?.steps ?? [];
  const active = steps[cursor];
  const max = steps.length - 1;
  const valid = Object.values(args).every(v => /^\d+$/.test(v) && Number(v) <= 0xffffffff);
  return <div className="usd">
    <div className="usd-tools">
      {stage === 'compute' ? <strong>计算着色器</strong> :
        <div className="switcher" aria-label="着色器阶段">
          <button aria-pressed={stage === 'pixel'} onClick={() => change('pixel')}>片元</button>
          <button aria-pressed={stage === 'vertex'} onClick={() => change('vertex')}>顶点</button>
        </div>}
      <span className="usd-id">EID {eventId} {result && '· ' + result.encoding + ' · ' + (result.entry || '—')}</span>
      {result?.supported && <form onSubmit={event => {
        event.preventDefault();
        if (valid && !busy) void run(Object.fromEntries(Object.entries(args).map(([k, v]) => [k, Number(v)])));
      }}>
        {fields[stage].map(([key, name]) => <label key={key}>{name}
          <input type="number" min={0} step={1} aria-label={name} value={args[key]} disabled={busy}
            max={key === 'vertex' ? action.vertices - 1 : key === 'instance' ? Math.max(0, action.instances - 1) : 0xffffffff}
            onChange={e => {
              setArgs({...args, [key]: e.target.value});
              setError('');
              if (steps.length) setResult({...result, steps: [], inputs: [], truncated: false});
            }}/>
        </label>)}
        <button className="btn" disabled={!valid || busy}>{steps.length ? '重新调试' : '开始调试'}</button>
      </form>}
    </div>
    {busy && <p className="usd-note" role="status">{result ? '正在执行着色器并收集步骤…' : '正在读取着色器…'}</p>}
    {error && <p className="usd-note" role="alert">{error}
      {!result && <button className="btn" onClick={() => void run()}>重试</button>}</p>}
    {result?.reason && <p className="usd-note" role="status">{result.reason}</p>}
    {result?.truncated && <p className="usd-note">轨迹达到时间或容量上限，当前显示前 {steps.length} 步。</p>}
    {active && <div className="usd-nav">
      <button className="btn" disabled={cursor === 0} onClick={() => setCursor(cursor - 1)}>上一步</button>
      <button className="btn" disabled={cursor === max} onClick={() => setCursor(cursor + 1)}>下一步</button>
      <input type="range" aria-label="执行进度" min={0} max={max} value={cursor} onChange={e => setCursor(Number(e.target.value))}/>
      <label>步骤<input key={cursor} aria-label="跳转到步骤" type="number" min={0} max={max} defaultValue={cursor}
        onKeyDown={e => {
          if (e.key === 'Enter') { e.preventDefault(); e.currentTarget.blur(); }
        }}
        onBlur={e => {
          const n = e.currentTarget.valueAsNumber;
          if (Number.isInteger(n) && n >= 0 && n <= max) setCursor(n);
          else e.currentTarget.value = String(cursor);
        }}/> / {max}</label>
      <strong>指令 #{active.instruction}</strong>
    </div>}
    {result && <div className="usd-content">
      <Code files={result.files} active={active} limited={result.codeLimited}/>
      <aside>
        {active && <>
          <h4>调用栈</h4>
          {active.stack.length ? <ol>{active.stack.map((fn, i) => <li key={i}>{fn}</li>)}</ol> : <p>无调用栈信息</p>}
          <h4>变量变化 · 步骤 {active.index}</h4>
          {active.flags && <p>{active.flags}</p>}
          <Fields rows={active.changes.map(c => ({name:c.name,value:c.before + ' → ' + c.after}))}
            empty="这一步没有变量变化"/>
          {active.limited && <p>仅显示前 64 层调用和前 64 项变化。</p>}
        </>}
        {result.inputs.length > 0 && <><h4>调用输入</h4><Fields rows={result.inputs}/></>}
        <h4>输入签名</h4><Fields rows={result.signature}/>
        <h4>输入常量</h4><Fields rows={result.constants}/>
        {result.constantsLimited && <p>常量数据较多，仅显示部分内容。</p>}
      </aside>
    </div>}
  </div>;
}

function Fields({rows, empty = '暂无可读取的数据'}: {rows: Field[]; empty?: string}) {
  if (!rows.length) return <p>{empty}</p>;
  return <dl>{rows.map((v, i) => <div key={i}><dt>{v.name}</dt><dd>{v.value}</dd></div>)}</dl>;
}

function Code({files, active, limited}: {files: Source[]; active?: Step; limited?: boolean}) {
  const [pinned, pin] = useState<number>();
  const target = files.find(f => f.index === active?.file && active?.line) ??
    files.find(f => f.index === -1 && active?.asmLine) ?? files[0];
  const file = files.find(f => f.index === pinned) ?? target;
  const line = file?.index === -1 ? active?.asmLine : file?.index === active?.file ? active?.line : undefined;
  const lines = useMemo(() => file?.text.split(/\r?\n/) ?? [], [file]);
  const marker = useRef<HTMLElement>(null);
  useEffect(() => { marker.current?.scrollIntoView?.({block: 'center', inline: 'nearest'}); }, [file, line]);
  const mapped = line && line > 0 && line <= lines.length;
  if (!file) return <p className="usd-note">抓帧中没有可读取的源码或反汇编。</p>;
  return <section>
    <div className="usd-files">
      <select aria-label="代码文件" value={file.index} onChange={e => pin(Number(e.target.value))}>
        {files.map(f => <option key={f.index} value={f.index}>{f.name || '源码 ' + (f.index + 1)}</option>)}
      </select>
      {mapped && <span>第 {line} 行</span>}
      {active && pinned !== undefined && <button className="btn" onClick={() => pin(undefined)}>跟随指令</button>}
    </div>
    {limited && <p className="usd-note">代码过长，已截取部分内容。</p>}
    <pre>{mapped && line ? <>
      {line > 1 && lines.slice(0, line - 1).join('\n') + '\n'}
      <mark ref={marker}>{lines[line - 1]}</mark>
      {line < lines.length && '\n' + lines.slice(line).join('\n')}
    </> : file.text}</pre>
  </section>;
}
