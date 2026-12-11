import * as React from 'react';
import { Selection, fetchAlerts, fetchImpact, fetchRightsizing, resourceLink, useLoad, useSummary } from '../api';
import {
  AlertsTable,
  ChartGrid,
  Empty,
  ErrorBox,
  Frame,
  Kpi,
  Loading,
  RANGES,
  ReloadButton,
  STATUS,
  Seg,
  SeverityTag,
  UpdatedAgo,
  Usage,
  Warnings,
} from '../components';
import { formatDateTime, formatTime, formatValue, shortRev } from '../format';
import { AlertsResponse, Application, ImpactMetric, Sizing, SizingVerdict, SummaryResponse, SyncImpact } from '../types';
import { ThanosStatus } from './ThanosStatus';

type Tab = 'overview' | 'impact' | 'alerts' | 'sizing' | 'thanos';

// Application view ("Metrics" in the view switcher) and status panel flyout.
export function AppMetrics({ application, flyout }: { application: Application; flyout?: boolean }) {
  const summary = useSummary(application);
  const [tab, setTab] = React.useState<Tab>('overview');
  const firing = summary.data?.totals.alerts || 0;
  const tabs: Array<{ id: Tab; label: string; icon: string; count?: number }> = [
    { id: 'overview', label: 'Overview', icon: 'fa-chart-line' },
    { id: 'impact', label: 'Sync impact', icon: 'fa-code-branch' },
    { id: 'alerts', label: 'Alerts', icon: 'fa-bell', count: firing },
    { id: 'sizing', label: 'Rightsizing', icon: 'fa-compress-arrows-alt' },
    { id: 'thanos', label: 'Thanos', icon: 'fa-database' },
  ];
  return (
    <Frame panel={flyout}>
      <div className={flyout ? '' : 'thd--embedded'}>
        {flyout && (
          <div className='thd-head'>
            <h3 className='thd-head__title' style={{ fontSize: 18 }}>
              <span className='thd-head__icon'>
                <i className='fa fa-chart-area' />
              </span>
              Metrics
            </h3>
            <span className='thd-tag'>{application.metadata.name}</span>
            {summary.data && <span className='thd-tag' title={`cluster label value: ${summary.data.cluster.value}`}>{summary.data.cluster.name}</span>}
          </div>
        )}
        <div className='thd-tabs'>
          {tabs.map((t) => (
            <button key={t.id} className={'thd-tab' + (tab === t.id ? ' thd-tab--active' : '')} onClick={() => setTab(t.id)}>
              <i className={`fa ${t.icon}`} style={{ marginRight: 6 }} />
              {t.label}
              {t.count ? <span className='thd-tab__count'>{t.count}</span> : null}
            </button>
          ))}
        </div>
        {tab === 'overview' ? (
          <Overview app={application} summary={summary} />
        ) : tab === 'impact' ? (
          <Impact app={application} />
        ) : tab === 'alerts' ? (
          <Alerts app={application} />
        ) : tab === 'sizing' ? (
          <Rightsizing app={application} />
        ) : (
          <ThanosStatus app={application} />
        )}
      </div>
    </Frame>
  );
}

// ---- overview ----------------------------------------------------------------

function Overview({ app, summary }: { app: Application; summary: ReturnType<typeof useSummary> }) {
  const [range, setRange] = React.useState('6h');
  const [group, setGroup] = React.useState<'workload' | 'pod'>('workload');
  const [workload, setWorkload] = React.useState('');
  const d = summary.data;
  if (!d) return summary.error ? <ErrorBox error={summary.error} /> : <Loading what='metrics' />;
  const t = d.totals;
  const sel: Selection = workload ? { workload } : {};
  return (
    <>
      <ErrorBox error={summary.error} />
      <Warnings warnings={d.warnings} errors={d.errors} />
      <div className='thd-kpis' style={{ gridTemplateColumns: 'repeat(5, minmax(150px, 1fr))' }}>
        <Kpi label='Pods ready' icon='fa-cubes' value={<>{t.ready}<span className='thd-kpi__of'> / {t.pods}</span></>} detail={t.pods === 0 ? 'no pods with metrics' : undefined} />
        <Kpi label='CPU' icon='fa-microchip' value={formatValue(t.cpu, 'cores')} detail={<Usage used={t.cpu} request={t.cpuRequest} limit={t.cpuLimit} unit='cores' />} />
        <Kpi label='Memory' icon='fa-memory' value={formatValue(t.memory, 'bytes')} detail={<Usage used={t.memory} request={t.memRequest} limit={t.memLimit} unit='bytes' />} />
        <Kpi
          label='Restarts (1h)'
          icon='fa-redo'
          color={t.restarts > 0 ? STATUS.warn : undefined}
          value={formatValue(Math.round(t.restarts), 'count')}
          detail={t.oomKilled > 0 ? <span style={{ color: STATUS.bad }}><i className='fa fa-skull-crossbones' /> {t.oomKilled} pod{t.oomKilled === 1 ? '' : 's'} last OOMKilled</span> : 'no OOM kills'}
        />
        <Kpi label='Firing alerts' icon='fa-bell' color={t.alerts > 0 ? STATUS.bad : undefined} value={t.alerts} detail={`${d.alerts.length - t.alerts} pending`} />
      </div>

      <WorkloadTable app={app} data={d} selected={workload} onSelect={(w) => setWorkload(w === workload ? '' : w)} />

      <div className='thd-toolbar'>
        <Seg value={range} options={RANGES} onChange={setRange} />
        <Seg value={group} options={[['workload', 'By workload'], ['pod', 'By pod']]} onChange={setGroup} />
        <select className='thd-control thd-select' value={workload} onChange={(e) => setWorkload(e.target.value)}>
          <option value=''>All workloads</option>
          {d.workloads.map((w) => (
            <option key={`${w.kind}/${w.namespace}/${w.name}`} value={`${w.kind}/${w.namespace}/${w.name}`}>
              {w.kind}/{w.name}
            </option>
          ))}
        </select>
        <span style={{ flex: 1 }} />
        <UpdatedAgo date={summary.updatedAt} />
        <ReloadButton state={summary} />
      </div>
      {d.workloads.length === 0 ? (
        <Empty icon='fa-cubes'>This application manages no Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, Rollouts or Pods.</Empty>
      ) : (
        <ChartGrid app={app} sel={sel} range={range} group={group} />
      )}
    </>
  );
}

function WorkloadTable({ app, data, selected, onSelect }: { app: Application; data: SummaryResponse; selected: string; onSelect: (id: string) => void }) {
  if (data.workloads.length === 0) return null;
  return (
    <div className='thd-card thd-card__body--flush' style={{ marginBottom: 16 }}>
      <table className='thd-table'>
        <thead>
          <tr>
            <th>Workload</th>
            <th className='thd-right'>Pods</th>
            <th>CPU (used / request)</th>
            <th>Memory (used / request)</th>
            <th className='thd-right'>Restarts 1h</th>
            <th className='thd-right'>Alerts</th>
          </tr>
        </thead>
        <tbody>
          {data.workloads.map((w) => {
            const id = `${w.kind}/${w.namespace}/${w.name}`;
            return (
              <tr key={id} onClick={() => onSelect(id)} style={{ cursor: 'pointer', background: selected === id ? 'rgba(13,173,234,.08)' : undefined }} title='Click to chart only this workload'>
                <td>
                  <a className='thd-link' href={resourceLink(app, w.kind, w.namespace, w.name)} onClick={(e) => e.stopPropagation()}>
                    {w.name}
                  </a>
                  <div className='thd-muted'>
                    {w.kind} · {w.namespace}
                  </div>
                </td>
                <td className='thd-right thd-num'>
                  <span style={{ color: w.ready < w.pods ? STATUS.warn : undefined }}>{w.ready}</span> / {w.pods}
                </td>
                <td>
                  <Usage used={w.cpu} request={w.cpuRequest} limit={w.cpuLimit} unit='cores' />
                </td>
                <td>
                  <Usage used={w.memory} request={w.memRequest} limit={w.memLimit} unit='bytes' />
                </td>
                <td className='thd-right thd-num' style={{ color: w.restarts >= 1 ? STATUS.warn : undefined }}>
                  {Math.round(w.restarts)}
                  {w.oomKilled > 0 && (
                    <span title='Last container termination was an OOM kill' style={{ color: STATUS.bad, marginLeft: 6 }}>
                      <i className='fa fa-skull-crossbones' /> OOM
                    </span>
                  )}
                </td>
                <td className='thd-right thd-num' style={{ color: w.alerts ? STATUS.bad : undefined }}>
                  {w.alerts || '—'}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// ---- sync impact ---------------------------------------------------------------

const WINDOWS: Array<[string, string]> = [
  ['15m', '15m'],
  ['30m', '30m'],
  ['1h', '1h'],
  ['3h', '3h'],
  ['24h', '24h'],
];

function Impact({ app }: { app: Application }) {
  const [win, setWin] = React.useState('30m');
  const state = useLoad(`impact|${app.metadata.namespace}/${app.metadata.name}|${win}`, () => fetchImpact(app, win), 120_000);
  const d = state.data;
  return (
    <>
      <div className='thd-toolbar'>
        <span className='thd-muted'>Compare</span>
        <Seg value={win} options={WINDOWS} onChange={setWin} />
        <span className='thd-muted'>before each sync started with the same time after it finished (+2 min to let the rollout settle).</span>
        <span style={{ flex: 1 }} />
        <UpdatedAgo date={state.updatedAt} />
        <ReloadButton state={state} />
      </div>
      <ErrorBox error={state.error} />
      {!d ? (
        state.error ? null : <Loading what='sync impact' />
      ) : d.syncs.length === 0 ? (
        <Empty icon='fa-code-branch'>No syncs in the application's history yet.</Empty>
      ) : (
        <div className='thd-stack'>
          {d.syncs.map((s) => (
            <SyncCard key={s.id} s={s} />
          ))}
        </div>
      )}
    </>
  );
}

const VERDICT: Record<ImpactMetric['verdict'], { label: string; color: string; icon: string }> = {
  worse: { label: 'worse', color: STATUS.bad, icon: 'fa-arrow-circle-down' },
  better: { label: 'better', color: STATUS.good, icon: 'fa-arrow-circle-up' },
  same: { label: 'no change', color: STATUS.neutral, icon: 'fa-equals' },
  changed: { label: 'changed', color: '#0DADEA', icon: 'fa-exchange-alt' },
  unknown: { label: 'no data', color: STATUS.neutral, icon: 'fa-question-circle' },
};

function SyncCard({ s }: { s: SyncImpact }) {
  const worse = s.metrics.filter((m) => m.verdict === 'worse').length;
  const better = s.metrics.filter((m) => m.verdict === 'better').length;
  return (
    <div className='thd-card'>
      <div className='thd-card__head'>
        <i className='fa fa-code-branch' style={{ color: '#8a63c7' }} />
        <h4 className='thd-card__title'>
          <code title={s.revision}>{shortRev(s.revision) || `sync #${s.id}`}</code>
        </h4>
        <span className='thd-card__sub'>
          {formatDateTime(s.deployed)}
          {s.initiatedBy ? ` · by ${s.initiatedBy}` : s.automated ? ' · automated' : ''}
        </span>
        <span style={{ flex: 1 }} />
        {s.status === 'complete' ? (
          worse > 0 ? (
            <span className='thd-verdict' style={{ color: STATUS.bad }}>
              <i className='fa fa-exclamation-triangle' /> {worse} regression{worse === 1 ? '' : 's'}
            </span>
          ) : (
            <span className='thd-verdict' style={{ color: STATUS.good }}>
              <i className='fa fa-check-circle' /> no regressions{better ? ` · ${better} improved` : ''}
            </span>
          )
        ) : (
          <span className='thd-verdict' style={{ color: STATUS.warn }} title={`After window: ${formatDateTime(s.afterFrom)} – ${formatDateTime(s.afterTo)}`}>
            <i className='fa fa-hourglass-half' /> {s.status === 'waiting' ? 'waiting for data after the sync' : 'collecting (after window still open)'}
          </span>
        )}
      </div>
      <div className='thd-card__body--flush'>
        <table className='thd-table'>
          <thead>
            <tr>
              <th>Metric</th>
              <th className='thd-right'>Before</th>
              <th className='thd-right'>After</th>
              <th className='thd-right'>Change</th>
              <th>Verdict</th>
            </tr>
          </thead>
          <tbody>
            {s.metrics.map((m) => {
              const v = VERDICT[m.verdict];
              const change = m.before !== undefined && m.after !== undefined ? m.after - m.before : undefined;
              const pct = change !== undefined && m.before ? change / Math.abs(m.before) : undefined;
              return (
                <tr key={m.panel}>
                  <td>{m.title}</td>
                  <td className='thd-right thd-num'>{formatValue(m.before, m.unit)}</td>
                  <td className='thd-right thd-num'>{formatValue(m.after, m.unit)}</td>
                  <td className='thd-right thd-num thd-delta'>
                    {change === undefined ? '—' : `${change > 0 ? '+' : ''}${formatValue(change, m.unit)}${pct !== undefined && isFinite(pct) ? ` (${pct > 0 ? '+' : ''}${Math.round(pct * 100)}%)` : ''}`}
                  </td>
                  <td>
                    {m.error ? (
                      <span className='thd-muted' style={{ color: STATUS.bad }} title={m.error}>
                        query failed
                      </span>
                    ) : (
                      <span className='thd-verdict' style={{ color: v.color }}>
                        <i className={`fa ${v.icon}`} /> {v.label}
                      </span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

// ---- alerts --------------------------------------------------------------------

function Alerts({ app }: { app: Application }) {
  const [range, setRange] = React.useState('24h');
  const state = useLoad(`alerts|${app.metadata.namespace}/${app.metadata.name}|${range}`, () => fetchAlerts(app, range), 60_000);
  const d = state.data;
  return (
    <>
      <div className='thd-toolbar'>
        <Seg value={range} options={[['6h', '6h'], ['24h', '24h'], ['7d', '7d'], ['30d', '30d']]} onChange={setRange} />
        <span style={{ flex: 1 }} />
        <UpdatedAgo date={state.updatedAt} />
        <ReloadButton state={state} />
      </div>
      <ErrorBox error={state.error} />
      {!d ? (
        state.error ? null : <Loading what='alerts' />
      ) : (
        <div className='thd-stack'>
          <Warnings warnings={d.warnings} />
          <AlertsTable alerts={d.current} app={app} />
          <Timeline d={d} />
        </div>
      )}
    </>
  );
}

function Timeline({ d }: { d: AlertsResponse }) {
  const span = Math.max(1, d.end - d.start);
  const pos = (t: number) => `${((t - d.start) / span) * 100}%`;
  return (
    <div className='thd-card'>
      <div className='thd-card__head'>
        <h4 className='thd-card__title'>Firing history</h4>
        <span className='thd-card__sub'>with syncs (dashed)</span>
      </div>
      <div className='thd-card__body'>
        {d.timeline.length === 0 ? (
          <div className='thd-muted'>No alert fired in this range.</div>
        ) : (
          <>
            <div className='thd-tl'>
              {d.timeline.map((a, i) => (
                <React.Fragment key={i}>
                  <div className='thd-tl__name' title={Object.entries(a.labels).map(([k, v]) => `${k}=${v}`).join('\n')}>
                    <SeverityTag severity={a.severity} /> <strong style={{ marginLeft: 4 }}>{a.name}</strong>
                    <span className='thd-muted'> · {a.labels.pod || (a.workload || '').split('/').pop() || a.labels.namespace}</span>
                  </div>
                  <div className='thd-tl__track'>
                    {d.syncs.map((s) => (
                      <div key={s.id} className='thd-tl__sync' style={{ left: pos(new Date(s.deployed).getTime() / 1000) }} title={`Sync ${shortRev(s.revision)} · ${formatDateTime(s.deployed)}`} />
                    ))}
                    {a.intervals.map(([from, to], j) => (
                      <div
                        key={j}
                        className='thd-tl__seg'
                        style={{ left: pos(from), width: `${(Math.max(to - from, 60) / span) * 100}%`, background: severityColor(a.severity) }}
                        title={`${formatDateTime(from)} – ${formatDateTime(to)}`}
                      />
                    ))}
                  </div>
                </React.Fragment>
              ))}
            </div>
            <div className='thd-tl' style={{ marginTop: 2 }}>
              <div />
              <div className='thd-tl__axis'>
                {[0, 0.25, 0.5, 0.75, 1].map((f) => (
                  <span key={f}>{formatTime(d.start + span * f, span)}</span>
                ))}
              </div>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

function severityColor(sev?: string): string {
  switch ((sev || '').toLowerCase()) {
    case 'critical':
      return STATUS.critical;
    case 'warning':
    case 'medium':
      return STATUS.warn;
    case 'info':
    case 'low':
    case 'none':
      return STATUS.neutral;
  }
  return STATUS.bad;
}

// ---- rightsizing -----------------------------------------------------------------

const SIZING: Record<SizingVerdict, { label: string; color: string; icon: string; title: string }> = {
  ok: { label: 'right-sized', color: STATUS.good, icon: 'fa-check-circle', title: 'The request covers the p95 usage without much waste' },
  over: { label: 'over-provisioned', color: '#0DADEA', icon: 'fa-compress-arrows-alt', title: 'The request is more than twice what the container uses (p95 + headroom)' },
  under: { label: 'under-provisioned', color: STATUS.warn, icon: 'fa-arrow-up', title: 'The container regularly uses more than it requests' },
  missing: { label: 'no request', color: STATUS.warn, icon: 'fa-question-circle', title: 'No request set: the scheduler can not plan for this container' },
  'oom-risk': { label: 'OOM risk', color: STATUS.bad, icon: 'fa-skull-crossbones', title: 'The memory peak came within 10% of the limit' },
  'no-data': { label: 'no data', color: STATUS.neutral, icon: 'fa-minus-circle', title: 'No usage data in this range' },
};

function SizingTag({ v }: { v: SizingVerdict }) {
  const s = SIZING[v];
  return (
    <span className='thd-verdict' style={{ color: s.color }} title={s.title}>
      <i className={`fa ${s.icon}`} /> {s.label}
    </span>
  );
}

const cpuQty = (c: number) => (c >= 1 && Number.isInteger(c) ? String(c) : `${Math.round(c * 1000)}m`);
const memQty = (b: number) => (b >= 1 << 30 && b % (1 << 30) === 0 ? `${b / (1 << 30)}Gi` : `${Math.ceil(b / (1 << 20))}Mi`);

function Rightsizing({ app }: { app: Application }) {
  const [range, setRange] = React.useState('7d');
  const state = useLoad(`sizing|${app.metadata.namespace}/${app.metadata.name}|${range}`, () => fetchRightsizing(app, range));
  const d = state.data;
  const rows = d?.rows || [];
  const cpuSave = rows.reduce((n, r) => n + r.cpuSavings, 0);
  const memSave = rows.reduce((n, r) => n + r.memSavings, 0);
  const issues = rows.filter((r) => r.cpuVerdict !== 'ok' || r.memVerdict !== 'ok').length;
  return (
    <>
      <div className='thd-toolbar'>
        <span className='thd-muted'>Usage over</span>
        <Seg value={range} options={[['24h', '24h'], ['7d', '7d'], ['14d', '14d'], ['30d', '30d']]} onChange={setRange} />
        <span className='thd-muted'>CPU request = p95 + 15%, memory request = p95 + 15%, memory limit = peak + 30%.</span>
        <span style={{ flex: 1 }} />
        <ReloadButton state={state} />
      </div>
      <ErrorBox error={state.error} />
      {!d ? (
        state.error ? null : <Loading what={`usage over ${range} (long ranges take a few seconds)`} />
      ) : rows.length === 0 ? (
        <Empty icon='fa-compress-arrows-alt'>No container usage data for this application.</Empty>
      ) : (
        <>
          <Warnings warnings={d.warnings} />
          <div className='thd-kpis' style={{ gridTemplateColumns: 'repeat(3, minmax(150px, 1fr))' }}>
            <Kpi label='Containers to review' icon='fa-clipboard-check' value={<>{issues}<span className='thd-kpi__of'> / {rows.length}</span></>} />
            <Kpi label='CPU requests to release' icon='fa-microchip' value={formatValue(cpuSave, 'cores')} detail='over-provisioned containers, all pods' />
            <Kpi label='Memory requests to release' icon='fa-memory' value={formatValue(memSave, 'bytes')} detail='over-provisioned containers, all pods' />
          </div>
          <div className='thd-card thd-card__body--flush'>
            <table className='thd-table'>
              <thead>
                <tr>
                  <th>Workload / container</th>
                  <th className='thd-right'>CPU p95 / max</th>
                  <th className='thd-right'>Request → suggested</th>
                  <th>CPU</th>
                  <th className='thd-right'>Memory p95 / max</th>
                  <th className='thd-right'>Request → suggested</th>
                  <th className='thd-right'>Limit → suggested</th>
                  <th>Memory</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <SizingRow key={`${r.workload}|${r.container}`} r={r} app={app} />
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </>
  );
}

function SizingRow({ r, app }: { r: Sizing; app: Application }) {
  const [copied, setCopied] = React.useState(false);
  const yaml = `resources:\n  requests:\n    cpu: ${cpuQty(r.recCpuRequest)}\n    memory: ${memQty(r.recMemRequest)}\n  limits:\n    memory: ${memQty(r.recMemLimit)}${r.cpuLimit ? `\n    cpu: ${cpuQty(Math.max(r.cpuLimit, r.recCpuRequest))}` : ''}`;
  const noData = r.cpuVerdict === 'no-data';
  return (
    <tr>
      <td>
        <a className='thd-link' href={resourceLink(app, r.kind, r.namespace, r.name)}>
          {r.name}
        </a>
        <div className='thd-muted'>
          {r.kind} · container <strong>{r.container}</strong> · {r.pods} pod{r.pods === 1 ? '' : 's'}
        </div>
      </td>
      <td className='thd-right thd-num'>
        {formatValue(r.cpuP95, 'cores')} / {formatValue(r.cpuMax, 'cores')}
      </td>
      <td className='thd-right thd-num'>
        {r.cpuRequest ? formatValue(r.cpuRequest, 'cores') : 'none'} → <strong>{noData ? '—' : formatValue(r.recCpuRequest, 'cores')}</strong>
      </td>
      <td>
        <SizingTag v={r.cpuVerdict} />
      </td>
      <td className='thd-right thd-num'>
        {formatValue(r.memP95, 'bytes')} / {formatValue(r.memMax, 'bytes')}
      </td>
      <td className='thd-right thd-num'>
        {r.memRequest ? formatValue(r.memRequest, 'bytes') : 'none'} → <strong>{noData ? '—' : formatValue(r.recMemRequest, 'bytes')}</strong>
      </td>
      <td className='thd-right thd-num'>
        {r.memLimit ? formatValue(r.memLimit, 'bytes') : 'none'} → <strong>{noData ? '—' : formatValue(r.recMemLimit, 'bytes')}</strong>
      </td>
      <td>
        <SizingTag v={r.memVerdict} />
      </td>
      <td>
        {!noData && (
          <button
            className='thd-btn thd-btn--link'
            title={yaml}
            onClick={() =>
              navigator.clipboard?.writeText(yaml).then(() => {
                setCopied(true);
                window.setTimeout(() => setCopied(false), 1500);
              })
            }>
            <i className={`fa ${copied ? 'fa-check' : 'fa-copy'}`} /> {copied ? 'copied' : 'YAML'}
          </button>
        )}
      </td>
    </tr>
  );
}
