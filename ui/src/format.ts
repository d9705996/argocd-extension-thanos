import { Unit } from './types';

const trim = (s: string) => s.replace(/\.0+$|(\.\d*[1-9])0+$/, '$1');

function scaled(v: number, base: number, units: string[], digits = 1): string {
  let i = 0;
  let x = Math.abs(v);
  while (x >= base && i < units.length - 1) {
    x /= base;
    i++;
  }
  const d = x >= 100 ? 0 : digits;
  return `${v < 0 ? '-' : ''}${trim(x.toFixed(d))} ${units[i]}`;
}

export function formatValue(v: number | undefined | null, unit: Unit): string {
  if (v === undefined || v === null || !isFinite(v)) return '—';
  switch (unit) {
    case 'cores':
      if (v === 0) return '0';
      return Math.abs(v) < 1 ? `${trim((v * 1000).toFixed(Math.abs(v) < 0.01 ? 1 : 0))}m` : `${trim(v.toFixed(2))}`;
    case 'bytes':
      return scaled(v, 1024, ['B', 'KiB', 'MiB', 'GiB', 'TiB']);
    case 'Bps':
      return scaled(v, 1024, ['B/s', 'KiB/s', 'MiB/s', 'GiB/s']);
    case 'reqps':
      return `${trim(v.toFixed(Math.abs(v) < 10 ? 2 : 0))} req/s`;
    case 'seconds':
      if (Math.abs(v) < 1) return `${trim((v * 1000).toFixed(Math.abs(v) < 0.01 ? 1 : 0))} ms`;
      return `${trim(v.toFixed(2))} s`;
    case 'percent':
      return `${trim((v * 100).toFixed(Math.abs(v) < 0.1 ? 1 : 0))}%`;
    case 'count':
      return Number.isInteger(v) ? String(v) : trim(v.toFixed(1));
  }
  return trim(v.toPrecision(3));
}

// Axis ticks: about `count` round values covering [0, max].
export function niceTicks(max: number, count = 4, integer = false): number[] {
  if (!(max > 0)) return [0];
  const raw = integer ? Math.max(1, max / count) : max / count;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = (integer ? [1, 2, 5, 10] : [1, 2, 2.5, 5, 10]).map((m) => m * mag).find((s) => s >= raw) || raw;
  const out: number[] = [];
  for (let v = 0; v <= max + step * 0.001; v += step) out.push(+v.toPrecision(12));
  if (out[out.length - 1] < max) out.push(+(out[out.length - 1] + step).toPrecision(12));
  return out;
}

// Byte axes read better on powers of two.
export function niceByteTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0];
  const raw = max / count;
  let step = 1;
  while (step < raw) step *= 2;
  const out: number[] = [];
  for (let v = 0; v < max + step; v += step) out.push(v);
  return out;
}

export function formatTime(sec: number, spanSec: number): string {
  const d = new Date(sec * 1000);
  if (spanSec > 2 * 86400) return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

export function formatDateTime(v: string | number | Date): string {
  const d = typeof v === 'number' ? new Date(v * 1000) : new Date(v);
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

export function ago(v: string | Date, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - new Date(v).getTime()) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export const shortRev = (r: string) => (/^[0-9a-f]{40}$/.test(r) ? r.slice(0, 7) : r);

// Usage against a reference (request); null when there is no reference.
export const ratio = (used: number, of: number) => (of > 0 ? used / of : null);
