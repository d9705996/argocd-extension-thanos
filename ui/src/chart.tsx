import * as React from 'react';
import { formatDateTime, formatTime, formatValue, niceByteTicks, niceTicks, shortRev } from './format';
import { Line, Sync, Unit } from './types';

// Up to 7 series get a categorical color; the rest fold into "Other".
const COLORED = 7;
const SERIES = ['--s1', '--s2', '--s3', '--s4', '--s5', '--s6', '--s7'];
const PAD = { top: 12, right: 12, bottom: 20, left: 52 };

export function useWidth<T extends HTMLElement>(): [React.RefObject<T>, number] {
  const ref = React.useRef<T>(null);
  const [w, setW] = React.useState(0);
  React.useEffect(() => {
    const el = ref.current;
    if (!el) return;
    setW(el.clientWidth);
    const RO = (window as any).ResizeObserver;
    if (!RO) return;
    const ro = new RO(() => setW(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

interface Series {
  name: string;
  color: string; // CSS var reference
  points: Array<[number, number]>;
  other?: boolean;
}

// Keeps the biggest series (the backend sorts by mean), colors them by name so
// a series keeps its color across refreshes, and folds the rest into "Other".
export function shapeSeries(lines: Line[], agg: string): Series[] {
  const top = lines.slice(0, COLORED);
  const rest = lines.slice(COLORED);
  const byName = [...top].sort((a, b) => a.name.localeCompare(b.name));
  const out: Series[] = byName.map((l, i) => ({ name: l.name, color: `var(${SERIES[i]})`, points: l.points }));
  if (rest.length) {
    const at = new Map<number, number[]>();
    rest.forEach((l) => l.points.forEach(([t, v]) => at.set(t, [...(at.get(t) || []), v])));
    const points = [...at.entries()]
      .sort((a, b) => a[0] - b[0])
      .map(([t, vs]): [number, number] => [t, agg === 'max' ? Math.max(...vs) : agg === 'avg' ? vs.reduce((x, y) => x + y, 0) / vs.length : vs.reduce((x, y) => x + y, 0)]);
    out.push({ name: `Other (${rest.length})`, color: 'var(--other)', points, other: true });
  }
  return out;
}

export interface ChartProps {
  title: string;
  sub?: string;
  unit: Unit;
  agg: string;
  lines: Line[];
  refs?: Line[];
  syncs?: Sync[];
  start: number;
  end: number;
  step: number;
  height?: number;
  loading?: boolean;
  error?: string;
  footer?: React.ReactNode;
  description?: string;
}

export function TimeChart(props: ChartProps) {
  const { unit, start, end, step } = props;
  const height = props.height || 180;
  const [boxRef, width] = useWidth<HTMLDivElement>();
  const [hidden, setHidden] = React.useState<Set<string>>(new Set());
  const [focus, setFocus] = React.useState<string>('');
  const [hover, setHover] = React.useState<number | null>(null); // timestamp
  const [table, setTable] = React.useState(false);

  const series = React.useMemo(() => shapeSeries(props.lines, props.agg), [props.lines, props.agg]);
  const refs = props.refs || [];
  const visible = series.filter((s) => !hidden.has(s.name));

  const yMaxRaw = Math.max(0, ...visible.flatMap((s) => s.points.map((p) => p[1])), ...refs.flatMap((r) => r.points.map((p) => p[1])));
  const ticks = unit === 'bytes' || unit === 'Bps' ? niceByteTicks(yMaxRaw) : niceTicks(yMaxRaw, 4, unit === 'count');
  const yMax = ticks[ticks.length - 1] || 1;
  const plotW = Math.max(10, width - PAD.left - PAD.right);
  const plotH = height - PAD.top - PAD.bottom;
  const x = (t: number) => PAD.left + ((t - start) / Math.max(1, end - start)) * plotW;
  const y = (v: number) => PAD.top + plotH - (v / yMax) * plotH;

  // Break lines across gaps (pods that came and went, scrape gaps).
  const path = (points: Array<[number, number]>) => {
    let d = '';
    let prev = -Infinity;
    for (const [t, v] of points) {
      d += `${t - prev > step * 1.5 ? 'M' : 'L'}${x(t).toFixed(1)},${y(v).toFixed(1)}`;
      prev = t;
    }
    return d;
  };

  const xTicks = React.useMemo(() => {
    const n = Math.max(2, Math.min(6, Math.floor(plotW / 90)));
    return Array.from({ length: n + 1 }, (_, i) => start + ((end - start) * i) / n);
  }, [start, end, plotW]);

  const onMove = (e: React.PointerEvent<SVGRectElement>) => {
    const rect = (e.currentTarget as SVGRectElement).getBoundingClientRect();
    const t = start + ((e.clientX - rect.left) / rect.width) * (end - start);
    // Snap to the nearest step.
    setHover(Math.round((t - start) / step) * step + start);
  };

  const valueAt = (points: Array<[number, number]>, t: number) => {
    let best: [number, number] | undefined;
    for (const p of points) {
      if (Math.abs(p[0] - t) <= step / 2 && (!best || Math.abs(p[0] - t) < Math.abs(best[0] - t))) best = p;
    }
    return best?.[1];
  };

  const tipRows =
    hover === null
      ? []
      : visible
          .map((s) => ({ s, v: valueAt(s.points, hover) }))
          .filter((r) => r.v !== undefined)
          .sort((a, b) => (b.v as number) - (a.v as number));
  const tipRefs = hover === null ? [] : refs.map((r) => ({ r, v: valueAt(r.points, hover) })).filter((r) => r.v !== undefined);
  const hoverX = hover === null ? 0 : x(hover);
  const tipLeft = hoverX > width / 2 ? hoverX - 190 : hoverX + 14;
  const empty = props.lines.length === 0;

  return (
    <div className='thd-card thd-chart'>
      <div className='thd-chart__head'>
        <h4 className='thd-chart__title' title={props.description}>
          {props.title}
        </h4>
        {props.sub && <span className='thd-chart__sub'>{props.sub}</span>}
        <span style={{ flex: 1 }} />
        {!empty && (
          <button className='thd-btn thd-btn--link' style={{ height: 'auto', fontSize: 11 }} onClick={() => setTable(!table)} title='Show the values as a table'>
            <i className={`fa ${table ? 'fa-chart-line' : 'fa-table'}`} /> {table ? 'chart' : 'values'}
          </button>
        )}
      </div>
      <div ref={boxRef} style={{ position: 'relative' }}>
        {props.error ? (
          <div className='thd-chart__empty' style={{ color: '#E96D76' }}>
            {props.error}
          </div>
        ) : props.loading && empty ? (
          <div className='thd-chart__empty'>
            <i className='fa fa-circle-notch fa-spin' style={{ marginRight: 6 }} /> Loading…
          </div>
        ) : empty ? (
          <div className='thd-chart__empty'>No data in this range.</div>
        ) : table ? (
          <ValuesTable series={series} lines={props.lines} refs={refs} unit={unit} />
        ) : width > 0 ? (
          <svg height={height} role='img' aria-label={`${props.title}, ${series.length} series`}>
            {ticks.map((v) => (
              <g key={v}>
                <line className='thd-grid' x1={PAD.left} x2={PAD.left + plotW} y1={y(v)} y2={y(v)} />
                <text x={PAD.left - 6} y={y(v) + 3} textAnchor='end'>
                  {formatValue(v, unit)}
                </text>
              </g>
            ))}
            <line className='thd-axis' x1={PAD.left} x2={PAD.left + plotW} y1={PAD.top + plotH} y2={PAD.top + plotH} />
            {xTicks.map((t, i) => (
              <text key={i} x={x(t)} y={height - 4} textAnchor={i === 0 ? 'start' : i === xTicks.length - 1 ? 'end' : 'middle'}>
                {formatTime(t, end - start)}
              </text>
            ))}
            {(props.syncs || []).map((s) => {
              const t = new Date(s.deployed).getTime() / 1000;
              if (t < start || t > end) return null;
              return (
                <g key={s.id}>
                  <line className='thd-sync' x1={x(t)} x2={x(t)} y1={PAD.top} y2={PAD.top + plotH} />
                  <path className='thd-sync-flag' d={`M${x(t) - 5},${PAD.top - 9}h10l-5,7z`}>
                    <title>{`Sync ${shortRev(s.revision)} · ${formatDateTime(s.deployed)}`}</title>
                  </path>
                </g>
              );
            })}
            {refs.map((r) => (
              <path key={r.name} className='thd-ref' d={path(r.points)} />
            ))}
            {visible.map((s) => (
              <path
                key={s.name}
                className={'thd-line' + (focus && focus !== s.name ? ' thd-line--dim' : '')}
                style={{ stroke: s.color }}
                d={path(s.points)}
              />
            ))}
            {hover !== null && (
              <g>
                <line className='thd-cross' x1={hoverX} x2={hoverX} y1={PAD.top} y2={PAD.top + plotH} />
                {tipRows.map(({ s, v }) => (
                  <circle key={s.name} className='thd-dot' cx={hoverX} cy={y(v as number)} r={4} style={{ fill: s.color }} />
                ))}
              </g>
            )}
            <rect
              x={PAD.left}
              y={PAD.top}
              width={plotW}
              height={plotH}
              fill='transparent'
              onPointerMove={onMove}
              onPointerLeave={() => setHover(null)}
            />
          </svg>
        ) : null}
        {hover !== null && !table && (tipRows.length > 0 || tipRefs.length > 0) && (
          <div className='thd-tip' style={{ left: Math.max(0, tipLeft), top: PAD.top }}>
            <div className='thd-tip__time'>{formatDateTime(hover)}</div>
            {tipRows.slice(0, 8).map(({ s, v }) => (
              <div key={s.name} className='thd-tip__row'>
                <span className='thd-swatch' style={{ background: s.color }} />
                <span className='thd-tip__val'>{formatValue(v, unit)}</span>
                <span className='thd-tip__name'>{s.name}</span>
              </div>
            ))}
            {tipRows.length > 8 && <div className='thd-muted'>+{tipRows.length - 8} more</div>}
            {tipRefs.map(({ r, v }) => (
              <div key={r.name} className='thd-tip__row'>
                <span className='thd-swatch thd-swatch--ref' />
                <span className='thd-tip__val'>{formatValue(v, unit)}</span>
                <span className='thd-tip__name'>{r.name}</span>
              </div>
            ))}
          </div>
        )}
      </div>
      {!empty && !table && (series.length > 1 || refs.length > 0) && (
        <div className='thd-chart__legend'>
          {series.map((s) => (
            <button
              key={s.name}
              className={hidden.has(s.name) ? 'thd-off' : ''}
              onClick={() => {
                const h = new Set(hidden);
                h.has(s.name) ? h.delete(s.name) : h.add(s.name);
                setHidden(h);
              }}
              onMouseEnter={() => setFocus(s.name)}
              onMouseLeave={() => setFocus('')}
              title={`${s.name} (click to hide or show)`}>
              <span className='thd-swatch' style={{ background: s.color }} />
              <span>{s.name}</span>
            </button>
          ))}
          {refs.map((r) => (
            <span key={r.name} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
              <span className='thd-swatch thd-swatch--ref' /> {r.name}
            </span>
          ))}
        </div>
      )}
      {props.footer && <div className='thd-chart__foot'>{props.footer}</div>}
    </div>
  );
}

// The table view of a chart: every series with its mean, max and last value.
function ValuesTable({ series, lines, refs, unit }: { series: Series[]; lines: Line[]; refs: Line[]; unit: Unit }) {
  const colorOf = new Map(series.map((s) => [s.name, s.color]));
  return (
    <div style={{ maxHeight: 240, overflow: 'auto' }}>
      <table className='thd-table'>
        <thead>
          <tr>
            <th>Series</th>
            <th className='thd-right'>Mean</th>
            <th className='thd-right'>Max</th>
            <th className='thd-right'>Last</th>
          </tr>
        </thead>
        <tbody>
          {[...lines, ...refs].map((l) => (
            <tr key={l.name}>
              <td>
                <span className='thd-swatch' style={{ background: colorOf.get(l.name) || 'var(--other)', marginRight: 6 }} />
                {l.name}
              </td>
              <td className='thd-right thd-num'>{formatValue(l.mean, unit)}</td>
              <td className='thd-right thd-num'>{formatValue(l.max, unit)}</td>
              <td className='thd-right thd-num'>{formatValue(l.last, unit)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
