import * as React from 'react';
import { Loadable, Selection, fetchMetrics, resourceLink, thanosLink, useLoad, usePanels } from './api';
import { TimeChart } from './chart';
import { ago, formatDateTime, formatValue } from './format';
import { DashboardStyles } from './styles';
import { Alert, Application, Unit } from './types';

// Argo CD's status colors.
export const STATUS = { good: '#18BE94', warn: '#F4C030', bad: '#E96D76', critical: '#C9404A', neutral: '#8FA4B1' };
const SEVERITY_COLORS: Record<string, string> = { critical: STATUS.critical, error: STATUS.bad, high: STATUS.bad, warning: STATUS.warn, medium: STATUS.warn, info: STATUS.neutral, low: STATUS.neutral };

export function Frame({ children, panel }: { children: React.ReactNode; panel?: boolean }) {
  return (
    <div className={panel ? 'thd thd--panel' : 'thd'}>
      <DashboardStyles />
      {children}
    </div>
  );
}

export function Loading({ what }: { what: string }) {
  return (
    <div className='thd-card thd-empty'>
      <i className='fa fa-circle-notch fa-spin' />
      Loading {what}…
    </div>
  );
}

export function Empty({ icon, children }: { icon: string; children: React.ReactNode }) {
  return (
    <div className='thd-card thd-empty'>
      <i className={`fa ${icon}`} />
      {children}
    </div>
  );
}

export function ErrorBox({ error }: { error?: Error }) {
  if (!error) return null;
  return <div className='thd-error'>{error.message}</div>;
}

export function Warnings({ warnings, errors }: { warnings?: string[]; errors?: string[] }) {
  const all = [...(errors || []), ...(warnings || [])];
  if (all.length === 0) return null;
  return (
    <div className='thd-notice' title={all.join('\n')}>
      <i className='fa fa-exclamation-triangle' style={{ color: STATUS.warn }} />
      {errors && errors.length > 0 ? 'Some queries failed: ' : 'Partial data: '}
      {all.slice(0, 2).join('; ')}
      {all.length > 2 ? ` (+${all.length - 2} more)` : ''}
    </div>
  );
}

export function SeverityTag({ severity }: { severity?: string }) {
  if (!severity) return <span className='thd-muted'>—</span>;
  return (
    <span className='thd-sev'>
      <span className='thd-dot' style={{ background: SEVERITY_COLORS[severity.toLowerCase()] || STATUS.neutral }} />
      {severity}
    </span>
  );
}

export function Kpi(props: { label: string; value: React.ReactNode; detail?: React.ReactNode; icon?: string; color?: string; title?: string }) {
  return (
    <div className='thd-card thd-kpi' title={props.title}>
      <div className='thd-kpi__label'>
        {props.icon && <i className={`fa ${props.icon}`} style={{ color: props.color }} />}
        {props.label}
      </div>
      <div className='thd-kpi__value'>{props.value}</div>
      {props.detail && <div className='thd-kpi__detail'>{props.detail}</div>}
    </div>
  );
}

// Usage against the request, with a marker at the limit. The fill carries the
// status: above the request is a warning, near the limit is critical.
export function Usage({ used, request, limit, unit }: { used: number; request: number; limit: number; unit: Unit }) {
  const scale = Math.max(used, request, limit) || 1;
  const color = limit > 0 && used > 0.9 * limit ? STATUS.bad : request > 0 && used > request ? STATUS.warn : STATUS.good;
  const title = `used ${formatValue(used, unit)} · request ${request ? formatValue(request, unit) : 'none'} · limit ${limit ? formatValue(limit, unit) : 'none'}`;
  return (
    <div className='thd-usage' title={title}>
      <div className='thd-usage__nums'>
        <strong>{formatValue(used, unit)}</strong>
        <span className='thd-muted'>{request ? `/ ${formatValue(request, unit)}` : 'no request'}</span>
      </div>
      <div className='thd-usage__bar'>
        {request > 0 && <div className='thd-usage__fill' style={{ width: `${(request / scale) * 100}%`, background: 'var(--line-strong)' }} />}
        {/* Nothing to compare with: an empty track, not a full bar. */}
        {(request > 0 || limit > 0) && <div className='thd-usage__fill' style={{ width: `${Math.max(2, (used / scale) * 100)}%`, background: color }} />}
        {limit > 0 && <div className='thd-usage__limit' style={{ left: `calc(${(limit / scale) * 100}% - 1px)` }} title={`limit ${formatValue(limit, unit)}`} />}
      </div>
    </div>
  );
}

export function Seg<T extends string>({ value, options, onChange, disabled }: { value: T; options: Array<[T, string]>; onChange: (v: T) => void; disabled?: boolean }) {
  return (
    <div className='thd-seg'>
      {options.map(([v, label]) => (
        <button key={v} className={value === v ? 'thd-seg--on' : ''} onClick={() => onChange(v)} disabled={disabled}>
          {label}
        </button>
      ))}
    </div>
  );
}

export function UpdatedAgo({ date }: { date?: Date }) {
  const [, force] = React.useState(0);
  React.useEffect(() => {
    const t = window.setInterval(() => force((n) => n + 1), 10_000);
    return () => window.clearInterval(t);
  }, []);
  if (!date) return null;
  return (
    <span className='thd-muted' title={date.toLocaleString()}>
      updated {ago(date)}
    </span>
  );
}

export function ReloadButton({ state }: { state: Pick<Loadable<unknown>, 'loading' | 'reload'> }) {
  return (
    <button className='thd-btn' onClick={state.reload} disabled={state.loading} title='Reload now'>
      <i className={`fa fa-redo ${state.loading ? 'fa-spin' : ''}`} />
    </button>
  );
}

export function AlertsTable({ alerts, app, showWorkload = true }: { alerts: Alert[]; app?: Application; showWorkload?: boolean }) {
  if (alerts.length === 0) {
    return (
      <Empty icon='fa-check-circle'>
        No firing or pending alerts.
      </Empty>
    );
  }
  return (
    <div className='thd-card thd-card__body--flush'>
      <table className='thd-table'>
        <thead>
          <tr>
            <th style={{ width: 90 }}>State</th>
            <th>Alert</th>
            {showWorkload && <th>Concerns</th>}
            <th>Since</th>
          </tr>
        </thead>
        <tbody>
          {alerts.map((a, i) => (
            <tr key={i}>
              <td>
                <span className='thd-verdict' style={{ color: a.state === 'firing' ? STATUS.bad : STATUS.warn }}>
                  <i className={`fa ${a.state === 'firing' ? 'fa-fire' : 'fa-hourglass-half'}`} /> {a.state}
                </span>
              </td>
              <td>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                  <strong>{a.name}</strong>
                  <SeverityTag severity={a.severity} />
                  {a.runbookUrl && (
                    <a className='thd-link' style={{ fontSize: 12 }} href={a.runbookUrl} target='_blank' rel='noopener noreferrer'>
                      runbook <i className='fa fa-external-link-alt' />
                    </a>
                  )}
                </div>
                {(a.summary || a.description) && <div className='thd-msg thd-muted' style={{ marginTop: 2 }}>{a.summary || a.description}</div>}
              </td>
              {showWorkload && (
                <td>
                  <AlertTarget alert={a} app={app} />
                </td>
              )}
              <td className='thd-num' title={a.activeAt ? new Date(a.activeAt).toLocaleString() : undefined}>
                {a.activeAt ? ago(a.activeAt) : '—'}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function AlertTarget({ alert, app }: { alert: Alert; app?: Application }) {
  const ns = alert.labels.namespace;
  if (alert.level === 'namespace') {
    return (
      <span className='thd-muted' title='The alert names this namespace but no workload or pod of the application; it may concern other applications too'>
        namespace {ns}
      </span>
    );
  }
  const pod = alert.labels.pod;
  const [kind, , name] = (alert.workload || '').split('/');
  const target = alert.level === 'pod' && pod ? { kind: 'Pod', name: pod } : { kind, name };
  return (
    <div>
      {app && target.name ? (
        <a className='thd-link' href={resourceLink(app, target.kind, ns, target.name)}>
          {target.name}
        </a>
      ) : (
        <span>{target.name}</span>
      )}
      <div className='thd-muted'>
        {target.kind} · {ns}
      </div>
    </div>
  );
}

export const RANGES: Array<[string, string]> = [
  ['1h', '1h'],
  ['6h', '6h'],
  ['24h', '24h'],
  ['7d', '7d'],
  ['30d', '30d'],
];

// The charts of every panel for an application or one of its workloads / pods.
export function ChartGrid(props: { app: Application; sel: Selection; range: string; group: string; thanosUI?: string; compact?: boolean }) {
  const panels = usePanels(props.app);
  if (panels.error) return <ErrorBox error={panels.error} />;
  if (!panels.data) return <Loading what='charts' />;
  const list = props.compact ? panels.data.panels.slice(0, 4) : panels.data.panels;
  return (
    <div className='thd-charts'>
      {list.map((p) => (
        <PanelChart key={p.id} {...props} panel={p.id} thanosUI={panels.data!.thanosUI} />
      ))}
    </div>
  );
}

function PanelChart(props: { app: Application; sel: Selection; range: string; group: string; panel: string; thanosUI?: string }) {
  const { app, sel, range, group, panel } = props;
  const short = range === '1h' || range === '6h';
  const state = useLoad(
    `metrics|${app.metadata.namespace}/${app.metadata.name}|${panel}|${range}|${group}|${sel.workload || ''}|${sel.pod || ''}`,
    () => fetchMetrics(app, panel, range, group, sel),
    short ? 60_000 : 0,
  );
  const d = state.data;
  const link = d && thanosLink(props.thanosUI, d.query, range);
  return (
    <TimeChart
      title={d?.panel.title || panel}
      description={d?.panel.description}
      sub={d && d.warnings.length ? 'partial data' : undefined}
      unit={d?.panel.unit || 'count'}
      agg={d?.panel.agg || 'sum'}
      lines={d?.lines || []}
      refs={d?.refs}
      syncs={d?.syncs}
      start={d?.start || 0}
      end={d?.end || 1}
      step={d?.step || 60}
      loading={state.loading}
      error={!d && state.error ? state.error.message : undefined}
      footer={
        d && (d.syncs.length > 0 || link) ? (
          <>
            {d.syncs.length > 0 && (
              <span className='thd-muted'>
                <span style={{ color: '#8a63c7' }}>▼</span> {d.syncs.length} sync{d.syncs.length === 1 ? '' : 's'}, last {formatDateTime(d.syncs[0].deployed)}
              </span>
            )}
            <span style={{ flex: 1 }} />
            {link && (
              <a className='thd-link' href={link} target='_blank' rel='noopener noreferrer' title={d.query}>
                Open in Thanos <i className='fa fa-external-link-alt' />
              </a>
            )}
          </>
        ) : undefined
      }
    />
  );
}
