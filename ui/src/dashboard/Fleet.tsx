import * as React from 'react';
import { AppEntry, appLink, fetchRightsizing, fetchThanos, useFleet, useLoad } from '../api';
import { AlertsTable, Empty, ErrorBox, Frame, Kpi, Loading, Seg, STATUS, UpdatedAgo, Usage } from '../components';
import { formatValue } from '../format';
import { buildRightsizingReport, ReportApplication, selectReportApplications } from '../rightsizing-report';
import { Alert, Application, Stats } from '../types';
import { ThanosView } from './ThanosStatus';

type Tab = 'overview' | 'alerts' | 'efficiency' | 'thanos';
const TABS: Tab[] = ['overview', 'alerts', 'efficiency', 'thanos'];
const AUTO_REFRESH_MS = 60_000;

// Filters live in the URL (th-* params) so a filtered view can be shared.
interface Filters {
  cluster: string;
  project: string;
  q: string;
}
const KEYS: Array<keyof Filters> = ['cluster', 'project', 'q'];

function readURL(): { f: Filters; tab: Tab } {
  const p = new URLSearchParams(window.location.search);
  const tab = p.get('th-tab') as Tab;
  return { f: { cluster: p.get('th-cluster') || '', project: p.get('th-project') || '', q: p.get('th-q') || '' }, tab: TABS.includes(tab) ? tab : 'overview' };
}

const appKey = (a: Application) => `${a.metadata.namespace}/${a.metadata.name}`;
const clusterOf = (e: AppEntry) => e.data?.cluster.name || e.app.spec.destination?.name || e.app.spec.destination?.server || 'unknown';

export function FleetMetrics() {
  const state = useFleet();
  const initial = React.useMemo(readURL, []);
  const [filters, setFilters] = React.useState<Filters>(initial.f);
  const [tab, setTab] = React.useState<Tab>(initial.tab);

  React.useEffect(() => {
    const url = new URL(window.location.href);
    KEYS.forEach((k) => (filters[k] ? url.searchParams.set('th-' + k, filters[k]) : url.searchParams.delete('th-' + k)));
    tab === 'overview' ? url.searchParams.delete('th-tab') : url.searchParams.set('th-tab', tab);
    window.history.replaceState(window.history.state, '', url.toString());
  }, [filters, tab]);

  // Rescan periodically while the page is visible.
  const latest = React.useRef(state);
  latest.current = state;
  React.useEffect(() => {
    const t = window.setInterval(() => !document.hidden && !latest.current.loading && latest.current.reload(), AUTO_REFRESH_MS);
    return () => window.clearInterval(t);
  }, []);

  const q = filters.q.trim().toLowerCase();
  const entries = state.entries.filter(
    (e) =>
      (!filters.cluster || clusterOf(e) === filters.cluster) &&
      (!filters.project || e.app.spec.project === filters.project) &&
      (!q || e.app.metadata.name.toLowerCase().includes(q) || (e.app.spec.destination?.namespace || '').includes(q)),
  );
  const scanned = entries.filter((e) => e.data);
  const failed = entries.filter((e) => e.error);
  const reportApplications = selectReportApplications(state.entries, state.clusters, filters);
  const totals = sumStats(scanned.map((e) => e.data!.totals));
  const clusters = [...new Set(state.entries.map(clusterOf))].sort();
  const projects = [...new Set(state.entries.map((e) => e.app.spec.project || 'default'))].sort();
  const firing = scanned.reduce((n, e) => n + e.data!.totals.alerts, 0);

  const tabs: Array<{ id: Tab; label: string; icon: string; count?: number }> = [
    { id: 'overview', label: 'Overview', icon: 'fa-chart-bar' },
    { id: 'alerts', label: 'Alerts', icon: 'fa-bell', count: firing },
    { id: 'efficiency', label: 'Efficiency', icon: 'fa-balance-scale' },
    { id: 'thanos', label: 'Thanos', icon: 'fa-database' },
  ];

  return (
    <Frame>
      <div className='thd-head'>
        <h3 className='thd-head__title'>
          <span className='thd-head__icon'>
            <i className='fa fa-chart-area' />
          </span>
          Metrics
        </h3>
        <span className='thd-head__meta'>
          {state.loading ? (
            `Scanning applications… ${state.done}/${state.total}`
          ) : (
            <>
              {state.total} application{state.total === 1 ? '' : 's'} · <UpdatedAgo date={state.updatedAt} />
            </>
          )}
        </span>
        <span style={{ flex: 1 }} />
        <button className='thd-btn' onClick={state.reload} disabled={state.loading}>
          <i className={`fa fa-redo ${state.loading ? 'fa-spin' : ''}`} /> Refresh
        </button>
      </div>
      {state.loading && state.total > 0 && (
        <div className='thd-progress'>
          <div className='thd-progress__fill' style={{ width: `${(state.done / state.total) * 100}%` }} />
        </div>
      )}

      <div className='thd-card thd-filterbar'>
        <label className='thd-field'>
          <span className='thd-field__label'>Cluster</span>
          <select className={'thd-control' + (filters.cluster ? ' thd-control--active' : '')} value={filters.cluster} onChange={(e) => setFilters({ ...filters, cluster: e.target.value })}>
            <option value=''>All clusters</option>
            {clusters.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </label>
        <label className='thd-field'>
          <span className='thd-field__label'>Project</span>
          <select className={'thd-control' + (filters.project ? ' thd-control--active' : '')} value={filters.project} onChange={(e) => setFilters({ ...filters, project: e.target.value })}>
            <option value=''>All projects</option>
            {projects.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </select>
        </label>
        <label className='thd-field thd-field--grow'>
          <span className='thd-field__label'>Search</span>
          <span className='thd-search'>
            <i className='fa fa-search' />
            <input className={'thd-control' + (filters.q ? ' thd-control--active' : '')} placeholder='Application or namespace…' value={filters.q} onChange={(e) => setFilters({ ...filters, q: e.target.value })} />
          </span>
        </label>
        <button className='thd-btn thd-btn--link' onClick={() => setFilters({ cluster: '', project: '', q: '' })} disabled={!filters.cluster && !filters.project && !filters.q}>
          <i className='fa fa-times' /> Clear
        </button>
      </div>

      <div className='thd-tabs'>
        {tabs.map((t) => (
          <button key={t.id} className={'thd-tab' + (tab === t.id ? ' thd-tab--active' : '')} onClick={() => setTab(t.id)}>
            <i className={`fa ${t.icon}`} style={{ marginRight: 6 }} />
            {t.label}
            {t.count ? <span className='thd-tab__count'>{t.count}</span> : null}
          </button>
        ))}
      </div>

      {state.error && <div className='thd-error'>Could not list applications: {state.error.message}</div>}
      {failed.length > 0 && (
        <div className='thd-notice'>
          <i className='fa fa-exclamation-triangle' style={{ color: STATUS.warn }} />
          {failed.length} application{failed.length === 1 ? '' : 's'} could not be read:{' '}
          {failed
            .slice(0, 3)
            .map((e) => `${e.app.metadata.name} (${e.error!.message})`)
            .join('; ')}
          {failed.length > 3 ? ' …' : ''}
        </div>
      )}

      {state.loading && scanned.length === 0 && !state.error ? (
        <Loading what='metrics' />
      ) : !state.loading && state.total === 0 && !state.error ? (
        <Empty icon='fa-th-large'>No applications visible to you.</Empty>
      ) : tab === 'overview' ? (
        <Overview entries={scanned} totals={totals} firing={firing} cluster={filters.cluster} onCluster={(c) => setFilters({ ...filters, cluster: c })} />
      ) : tab === 'alerts' ? (
        <FleetAlerts entries={scanned} />
      ) : tab === 'efficiency' ? (
        <Efficiency entries={scanned} reportApplications={reportApplications} filters={filters} canReport={!state.loading && !state.error} totals={totals} />
      ) : (
        <FleetThanos entries={scanned} />
      )}
    </Frame>
  );
}

function sumStats(list: Stats[]): Stats {
  const t: Stats = { pods: 0, ready: 0, cpu: 0, cpuRequest: 0, cpuLimit: 0, memory: 0, memRequest: 0, memLimit: 0, restarts: 0, oomKilled: 0, alerts: 0 };
  list.forEach((s) => (Object.keys(t) as Array<keyof Stats>).forEach((k) => (t[k] += s[k])));
  return t;
}

function HBars({ rows, unit, color }: { rows: Array<{ key: string; name: string; sub?: string; value: number; href?: string }>; unit: string; color: string }) {
  const max = Math.max(0, ...rows.map((r) => r.value));
  if (rows.length === 0) return <div className='thd-muted'>No data.</div>;
  return (
    <div className='thd-hlist'>
      {rows.map((r) => (
        <div key={r.key} className='thd-hrow'>
          <div className='thd-hrow__name'>
            {r.href ? (
              <a className='thd-link' href={r.href}>
                {r.name}
              </a>
            ) : (
              r.name
            )}
            {r.sub && <div className='thd-hrow__sub'>{r.sub}</div>}
          </div>
          <div className='thd-hrow__track'>
            <div className='thd-hrow__fill' style={{ width: `${max > 0 ? (r.value / max) * 100 : 0}%`, background: color }} />
          </div>
          <div className='thd-hrow__value'>{formatValue(r.value, unit)}</div>
        </div>
      ))}
    </div>
  );
}

type SortKey = 'name' | 'cpu' | 'memory' | 'restarts' | 'alerts';

type Level = 'bad' | 'warn' | 'info';
interface Issue {
  level: Level;
  text: string;
}
const LEVEL_RANK: Record<Level, number> = { bad: 0, warn: 1, info: 2 };
const LEVEL_COLOR: Record<Level, string> = { bad: STATUS.bad, warn: STATUS.warn, info: STATUS.neutral };
const LEVEL_ICON: Record<Level, string> = { bad: 'fa-times-circle', warn: 'fa-exclamation-triangle', info: 'fa-info-circle' };

const pct = (a: number, b: number) => `${Math.round((a / b) * 100)}%`;

// What is wrong with an application right now, worst first.
function issuesOf(e: AppEntry): Issue[] {
  const t = e.data!.totals;
  const out: Issue[] = [];
  const firing = e.data!.alerts.filter((a) => a.state === 'firing');
  if (firing.length) out.push({ level: 'bad', text: firing.length === 1 ? firing[0].name : `${firing.length} firing alerts` });
  if (t.oomKilled) out.push({ level: 'bad', text: `${t.oomKilled} pod${t.oomKilled === 1 ? '' : 's'} OOMKilled` });
  if (t.memLimit > 0 && t.memory > 0.9 * t.memLimit) out.push({ level: 'bad', text: `memory at ${pct(t.memory, t.memLimit)} of limit` });
  if (t.pods > 0 && t.ready < t.pods) out.push({ level: 'warn', text: `${t.ready}/${t.pods} pods ready` });
  if (t.restarts >= 1) out.push({ level: 'warn', text: `${Math.round(t.restarts)} restart${Math.round(t.restarts) === 1 ? '' : 's'} in 1h` });
  const pending = e.data!.alerts.length - firing.length;
  if (pending > 0) out.push({ level: 'warn', text: `${pending} pending alert${pending === 1 ? '' : 's'}` });
  if (t.cpuRequest > 0 && t.cpu > t.cpuRequest) out.push({ level: 'warn', text: `CPU at ${pct(t.cpu, t.cpuRequest)} of request` });
  if (t.pods > 0 && (t.cpuRequest === 0 || t.memRequest === 0)) out.push({ level: 'info', text: 'no resource requests' });
  return out.sort((a, b) => LEVEL_RANK[a.level] - LEVEL_RANK[b.level]);
}

function Attention({ entries }: { entries: AppEntry[] }) {
  const [all, setAll] = React.useState(false);
  const rows = entries
    .map((e) => ({ e, issues: issuesOf(e) }))
    .filter((r) => r.issues.length > 0)
    .sort((a, b) => LEVEL_RANK[a.issues[0].level] - LEVEL_RANK[b.issues[0].level] || b.issues.length - a.issues.length || a.e.app.metadata.name.localeCompare(b.e.app.metadata.name));
  const healthy = entries.length - rows.length;
  const shown = all ? rows : rows.slice(0, 6);
  return (
    <div className='thd-card'>
      <div className='thd-card__head'>
        <h4 className='thd-card__title'>Needs attention</h4>
        <span className='thd-card__sub'>
          {rows.length} of {entries.length} applications · worst first
        </span>
      </div>
      <div className='thd-card__body'>
        {rows.length === 0 ? (
          <div className='thd-attn__ok'>
            <i className='fa fa-check-circle' style={{ color: STATUS.good }} /> All {entries.length} applications look healthy: no alerts, OOM kills, restarts or unready pods.
          </div>
        ) : (
          <div className='thd-attn'>
            {shown.map(({ e, issues }) => (
              <div key={appKey(e.app)} className='thd-attn__row'>
                <i className={`fa ${LEVEL_ICON[issues[0].level]}`} style={{ color: LEVEL_COLOR[issues[0].level] }} title={issues[0].level === 'bad' ? 'critical' : issues[0].level === 'warn' ? 'warning' : 'info'} />
                <div className='thd-attn__name'>
                  <a className='thd-link' href={appLink(e.app)}>
                    {e.app.metadata.name}
                  </a>
                  <div className='thd-hrow__sub'>{clusterOf(e)}</div>
                </div>
                <div className='thd-attn__issues'>
                  {issues.map((i) => (
                    <span key={i.text} className='thd-issue'>
                      <span className='thd-dot' style={{ background: LEVEL_COLOR[i.level] }} />
                      {i.text}
                    </span>
                  ))}
                </div>
              </div>
            ))}
            {rows.length > 6 && (
              <button className='thd-btn thd-btn--link' onClick={() => setAll(!all)}>
                {all ? 'Show fewer' : `Show all ${rows.length}`}
              </button>
            )}
            {healthy > 0 && (
              <div className='thd-attn__ok thd-muted'>
                <i className='fa fa-check-circle' style={{ color: STATUS.good }} /> {healthy} other application{healthy === 1 ? '' : 's'} healthy
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function Clusters({ entries, onPick, picked }: { entries: AppEntry[]; onPick: (c: string) => void; picked: string }) {
  const by = new Map<string, AppEntry[]>();
  entries.forEach((e) => by.set(clusterOf(e), [...(by.get(clusterOf(e)) || []), e]));
  const rows = [...by.entries()].map(([name, list]) => ({
    name,
    list,
    t: sumStats(list.map((e) => e.data!.totals)),
    firing: list.reduce((n, e) => n + e.data!.alerts.filter((a) => a.state === 'firing').length, 0),
    attention: list.filter((e) => issuesOf(e).some((i) => i.level !== 'info')).length,
  }));
  rows.sort((a, b) => b.list.length - a.list.length || a.name.localeCompare(b.name));
  return (
    <div className='thd-card'>
      <div className='thd-card__head'>
        <h4 className='thd-card__title'>Clusters</h4>
        <span className='thd-card__sub'>{picked ? 'click again to show all' : 'click to filter'}</span>
      </div>
      <div className='thd-card__body thd-card__body--flush'>
        <table className='thd-table thd-table--compact'>
          <thead>
            <tr>
              <th>Cluster</th>
              <th className='thd-right'>Pods</th>
              <th>CPU</th>
              <th>Memory</th>
              <th className='thd-right'>Alerts</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.name} className={'thd-row--click' + (picked === r.name ? ' thd-row--on' : '')} onClick={() => onPick(picked === r.name ? '' : r.name)}>
                <td>
                  <span className='thd-tag'>{r.name}</span>
                  <div className='thd-muted' style={{ marginTop: 3 }}>
                    {r.list.length} app{r.list.length === 1 ? '' : 's'}
                    {r.attention > 0 && (
                      <>
                        {' · '}
                        <span style={{ color: 'inherit' }}>
                          <span className='thd-dot' style={{ background: STATUS.warn, marginRight: 4 }} />
                          {r.attention} need{r.attention === 1 ? 's' : ''} attention
                        </span>
                      </>
                    )}
                  </div>
                </td>
                <td className='thd-right thd-num'>
                  <span style={{ color: r.t.ready < r.t.pods ? STATUS.warn : undefined }}>{r.t.ready}</span> / {r.t.pods}
                </td>
                <td style={{ minWidth: 130 }}>
                  <Usage used={r.t.cpu} request={r.t.cpuRequest} limit={0} unit='cores' />
                </td>
                <td style={{ minWidth: 130 }}>
                  <Usage used={r.t.memory} request={r.t.memRequest} limit={0} unit='bytes' />
                </td>
                <td className='thd-right thd-num' style={{ color: r.firing ? STATUS.bad : undefined }}>
                  {r.firing || '—'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function Overview({ entries, totals, firing, cluster, onCluster }: { entries: AppEntry[]; totals: Stats; firing: number; cluster: string; onCluster: (c: string) => void }) {
  const [sort, setSort] = React.useState<SortKey>('cpu');
  const top = (f: (s: Stats) => number) =>
    [...entries]
      .sort((a, b) => f(b.data!.totals) - f(a.data!.totals))
      .slice(0, 5)
      .filter((e) => f(e.data!.totals) > 0)
      .map((e) => ({ key: appKey(e.app), name: e.app.metadata.name, sub: clusterOf(e), value: f(e.data!.totals), href: appLink(e.app) }));
  const sorted = [...entries].sort((a, b) =>
    sort === 'name' ? a.app.metadata.name.localeCompare(b.app.metadata.name) : (b.data!.totals[sort] as number) - (a.data!.totals[sort] as number),
  );
  const th = (k: SortKey, label: string, right = false) => (
    <th className={'thd-sortable' + (right ? ' thd-right' : '')} onClick={() => setSort(k)}>
      {label} {sort === k && <i className='fa fa-sort-down' />}
    </th>
  );
  const attention = entries.filter((e) => issuesOf(e).some((i) => i.level !== 'info')).length;
  const healthy = entries.length - attention;
  const pending = entries.reduce((n, e) => n + e.data!.alerts.filter((a) => a.state !== 'firing').length, 0);
  const clusters = new Set(entries.map(clusterOf)).size;
  return (
    <>
      <div className='thd-kpis' style={{ gridTemplateColumns: 'repeat(5, minmax(150px, 1fr))' }}>
        <Kpi
          label='Healthy applications'
          icon='fa-heartbeat'
          color={attention ? STATUS.warn : STATUS.good}
          value={<>{healthy}<span className='thd-kpi__of'> / {entries.length}</span></>}
          detail={`${clusters} cluster${clusters === 1 ? '' : 's'} · ${attention ? `${attention} need${attention === 1 ? 's' : ''} attention` : 'nothing to look at'}`}
        />
        <Kpi label='Pods ready' icon='fa-cubes' color={totals.ready < totals.pods ? STATUS.warn : undefined} value={<>{totals.ready}<span className='thd-kpi__of'> / {totals.pods}</span></>} detail={`${Math.round(totals.restarts)} restarts · ${totals.oomKilled} OOMKilled (1h)`} />
        <Kpi label='CPU' icon='fa-microchip' value={formatValue(totals.cpu, 'cores')} detail={<Usage used={totals.cpu} request={totals.cpuRequest} limit={0} unit='cores' />} />
        <Kpi label='Memory' icon='fa-memory' value={formatValue(totals.memory, 'bytes')} detail={<Usage used={totals.memory} request={totals.memRequest} limit={0} unit='bytes' />} />
        <Kpi label='Firing alerts' icon='fa-bell' color={firing ? STATUS.bad : undefined} value={firing} detail={`${pending} pending`} />
      </div>
      <div className='thd-grid2'>
        <Attention entries={entries} />
        <Clusters entries={entries} picked={cluster} onPick={onCluster} />
      </div>
      <div className='thd-grid2'>
        <div className='thd-card'>
          <div className='thd-card__head'>
            <h4 className='thd-card__title'>Top CPU</h4>
            <span className='thd-card__sub'>current usage, cores</span>
          </div>
          <div className='thd-card__body'>
            <HBars rows={top((s) => s.cpu)} unit='cores' color='var(--s1)' />
          </div>
        </div>
        <div className='thd-card'>
          <div className='thd-card__head'>
            <h4 className='thd-card__title'>Top memory</h4>
            <span className='thd-card__sub'>current working set</span>
          </div>
          <div className='thd-card__body'>
            <HBars rows={top((s) => s.memory)} unit='bytes' color='var(--s1)' />
          </div>
        </div>
      </div>
      <div className='thd-card thd-card__body--flush'>
        <table className='thd-table'>
          <thead>
            <tr>
              {th('name', 'Application')}
              <th>Cluster</th>
              <th className='thd-right'>Pods</th>
              {th('cpu', 'CPU (used / request)')}
              {th('memory', 'Memory (used / request)')}
              {th('restarts', 'Restarts 1h', true)}
              {th('alerts', 'Alerts', true)}
            </tr>
          </thead>
          <tbody>
            {sorted.map((e) => {
              const t = e.data!.totals;
              const worst = issuesOf(e).filter((i) => i.level !== 'info')[0];
              return (
                <tr key={appKey(e.app)}>
                  <td>
                    <span className='thd-dot' style={{ background: worst ? LEVEL_COLOR[worst.level] : STATUS.good, marginRight: 8 }} title={worst ? worst.text : 'healthy'} />
                    <a className='thd-link' href={appLink(e.app)}>
                      {e.app.metadata.name}
                    </a>
                    <div className='thd-muted' style={{ marginLeft: 16 }}>
                      {e.app.spec.project} · {e.app.spec.destination?.namespace}
                    </div>
                  </td>
                  <td>
                    <span className='thd-tag'>{clusterOf(e)}</span>
                  </td>
                  <td className='thd-right thd-num'>
                    <span style={{ color: t.ready < t.pods ? STATUS.warn : undefined }}>{t.ready}</span> / {t.pods}
                  </td>
                  <td>{t.pods ? <Usage used={t.cpu} request={t.cpuRequest} limit={t.cpuLimit} unit='cores' /> : <span className='thd-muted'>—</span>}</td>
                  <td>{t.pods ? <Usage used={t.memory} request={t.memRequest} limit={t.memLimit} unit='bytes' /> : <span className='thd-muted'>—</span>}</td>
                  <td className='thd-right thd-num' style={{ color: t.restarts >= 1 ? STATUS.warn : undefined }}>
                    {Math.round(t.restarts)}
                  </td>
                  <td className='thd-right thd-num' style={{ color: t.alerts ? STATUS.bad : undefined }}>
                    {t.alerts || '—'}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </>
  );
}

// Every alert of every visible application. Namespace-level alerts shared by
// several applications are listed once.
function FleetAlerts({ entries }: { entries: AppEntry[] }) {
  const seen = new Map<string, { alert: Alert; apps: Application[] }>();
  entries.forEach((e) =>
    e.data!.alerts.forEach((a) => {
      const key = a.name + '|' + Object.entries(a.labels).sort().join(',');
      const x = seen.get(key);
      x ? x.apps.push(e.app) : seen.set(key, { alert: a, apps: [e.app] });
    }),
  );
  const groups = new Map<string, Array<{ alert: Alert; apps: Application[] }>>();
  [...seen.values()].forEach((x) => {
    const k = x.apps.map((a) => a.metadata.name).join(', ');
    groups.set(k, [...(groups.get(k) || []), x]);
  });
  if (seen.size === 0) return <Empty icon='fa-check-circle'>No firing or pending alerts in the visible applications.</Empty>;
  return (
    <div className='thd-stack'>
      {[...groups.entries()].map(([names, list]) => (
        <div key={names}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6 }}>
            {list[0].apps.map((a) => (
              <a key={appKey(a)} className='thd-link' href={appLink(a)}>
                {a.metadata.name}
              </a>
            ))}
            <span className='thd-muted'>
              {list.length} alert{list.length === 1 ? '' : 's'}
            </span>
          </div>
          <AlertsTable alerts={list.map((x) => x.alert)} app={list[0].apps[0]} />
        </div>
      ))}
    </div>
  );
}

// Requested but unused capacity: what requests reserve on the nodes beyond
// current use. A current snapshot; each app's Rightsizing tab looks at p95
// over days.
function Efficiency({ entries, reportApplications, filters, canReport, totals }: { entries: AppEntry[]; reportApplications: ReportApplication[]; filters: Filters; canReport: boolean; totals: Stats }) {
  const [range, setRange] = React.useState('7d');
  const [progress, setProgress] = React.useState<{ done: number; total: number }>();
  const [reportMessage, setReportMessage] = React.useState('');
  const [reportError, setReportError] = React.useState<Error>();
  const generating = React.useRef(false);
  const controller = React.useRef<AbortController>();
  React.useEffect(() => () => controller.current?.abort(), []);
  const generate = async () => {
    if (generating.current) return;
    generating.current = true;
    const request = new AbortController();
    controller.current = request;
    setReportError(undefined);
    setReportMessage('');
    setProgress({ done: 0, total: reportApplications.length });
    try {
      const report = await buildRightsizingReport(reportApplications, { ...filters }, range, fetchRightsizing, (done, total) => setProgress({ done, total }), request.signal);
      request.signal.throwIfAborted();
      const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      try {
        const link = document.createElement('a');
        link.href = url;
        link.download = `rightsizing-${range}-${report.generatedAt.slice(0, 10)}.json`;
        link.click();
      } finally {
        window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      }
      const failures = report.applications.filter((a) => a.status === 'error').length;
      const warnings = report.applications.filter((a) => a.status === 'ok' && a.data.warnings.length > 0).length;
      const unknown = report.applications.filter((a) => a.clusterMatch === 'unknown').length;
      setReportMessage(failures || warnings || unknown ? `Report downloaded with ${failures} failed, ${warnings} warning-bearing and ${unknown} cluster-uncertain application(s). Review the report before using it.` : 'Report downloaded.');
    } catch (error: unknown) {
      if (!request.signal.aborted) setReportError(error instanceof Error ? error : new Error(String(error)));
    } finally {
      generating.current = false;
      if (!request.signal.aborted) setProgress(undefined);
    }
  };
  const idle = (f: (s: Stats) => [number, number]) => (e: AppEntry) => Math.max(0, f(e.data!.totals)[1] - f(e.data!.totals)[0]);
  const idleCPU = idle((s) => [s.cpu, s.cpuRequest]);
  const idleMem = idle((s) => [s.memory, s.memRequest]);
  const rows = (fn: (e: AppEntry) => number) =>
    [...entries]
      .sort((a, b) => fn(b) - fn(a))
      .filter((e) => fn(e) > 0)
      .slice(0, 12)
      .map((e) => ({ key: appKey(e.app), name: e.app.metadata.name, sub: clusterOf(e), value: fn(e), href: appLink(e.app) }));
  const noRequests = entries.filter((e) => e.data!.totals.pods > 0 && (e.data!.totals.cpuRequest === 0 || e.data!.totals.memRequest === 0));
  return (
    <>
      <div className='thd-card' style={{ marginBottom: 16 }}>
        <div className='thd-card__head'>
          <h4 className='thd-card__title'>Rightsizing report</h4>
        </div>
        <div className='thd-card__body'>
          <p className='thd-muted'>Download recommendations for applications matching the filters when generation starts. Long ranges can take time; leaving this tab cancels generation.</p>
          {reportApplications.some((a) => a.clusterMatch === 'unknown') && <div className='thd-notice'>Some applications could not be matched to a cluster. They will be included and marked as uncertain in the report.</div>}
          <div className='thd-toolbar'>
            <span className='thd-muted'>Usage over</span>
            <Seg value={range} options={[['24h', '24h'], ['7d', '7d'], ['14d', '14d'], ['30d', '30d']]} onChange={setRange} disabled={!!progress} />
            <button className='thd-btn' onClick={generate} disabled={!canReport || !!progress || reportApplications.length === 0}>
              <i className={`fa ${progress ? 'fa-circle-notch fa-spin' : 'fa-download'}`} /> {progress ? `Generating ${progress.done}/${progress.total}` : 'Download JSON report'}
            </button>
          </div>
          <ErrorBox error={reportError} />
          {reportMessage && <div className='thd-notice' role='status'>{reportMessage}</div>}
        </div>
      </div>
      <div className='thd-kpis' style={{ gridTemplateColumns: 'repeat(3, minmax(150px, 1fr))' }}>
        <Kpi
          label='CPU requested, unused'
          icon='fa-microchip'
          value={formatValue(Math.max(0, totals.cpuRequest - totals.cpu), 'cores')}
          detail={totals.cpuRequest ? `${Math.round((totals.cpu / totals.cpuRequest) * 100)}% of requested CPU in use` : 'no CPU requests'}
        />
        <Kpi
          label='Memory requested, unused'
          icon='fa-memory'
          value={formatValue(Math.max(0, totals.memRequest - totals.memory), 'bytes')}
          detail={totals.memRequest ? `${Math.round((totals.memory / totals.memRequest) * 100)}% of requested memory in use` : 'no memory requests'}
        />
        <Kpi
          label='Apps without requests'
          icon='fa-question-circle'
          color={noRequests.length ? STATUS.warn : undefined}
          value={noRequests.length}
          detail={noRequests.slice(0, 3).map((e) => e.app.metadata.name).join(', ') || 'every app sets CPU and memory requests'}
        />
      </div>
      <div className='thd-grid2'>
        <div className='thd-card'>
          <div className='thd-card__head'>
            <h4 className='thd-card__title'>Unused CPU requests</h4>
            <span className='thd-card__sub'>request − current use</span>
          </div>
          <div className='thd-card__body'>
            <HBars rows={rows(idleCPU)} unit='cores' color='var(--s1)' />
          </div>
        </div>
        <div className='thd-card'>
          <div className='thd-card__head'>
            <h4 className='thd-card__title'>Unused memory requests</h4>
            <span className='thd-card__sub'>request − current working set</span>
          </div>
          <div className='thd-card__body'>
            <HBars rows={rows(idleMem)} unit='bytes' color='var(--s1)' />
          </div>
        </div>
      </div>
      <div className='thd-muted'>A snapshot of the current use. Open an application's Metrics view, Rightsizing tab, for recommendations from p95 use over up to 30 days.</div>
    </>
  );
}

// The Thanos setup, read through the first visible application (the stores
// and label values are the same whichever application asks).
function FleetThanos({ entries }: { entries: AppEntry[] }) {
  const probe = entries[0]?.app;
  const state = useLoad(`fleet-thanos|${probe ? appKey(probe) : ''}`, () => (probe ? fetchThanos(probe) : Promise.reject(new Error('No application to ask through.'))), 60_000);
  if (!state.data) return state.error ? <ErrorBox error={state.error} /> : <Loading what='Thanos status' />;
  const values = [...new Set(entries.map((e) => e.data!.cluster.value))];
  return <ThanosView d={state.data} reload={state} clusters={values} />;
}
