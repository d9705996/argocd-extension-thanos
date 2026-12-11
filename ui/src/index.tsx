import * as React from 'react';
import { Selection, useSummary } from './api';
import { ChartGrid, ErrorBox, Frame, RANGES, STATUS, Seg, Usage } from './components';
import { AppMetrics } from './dashboard/AppView';
import { FleetMetrics } from './dashboard/Fleet';
import { formatValue } from './format';
import { Application, LiveResource } from './types';

const TITLE = 'Metrics';
const ICON = 'fa-chart-area';

// Resource tab: charts for one workload or pod, with its requests and limits.
const ResourceTab = ({ application, resource }: { application: Application; resource: LiveResource }) => {
  const kind = resource.kind || '';
  const ns = resource.metadata?.namespace || '';
  const name = resource.metadata?.name || '';
  const sel: Selection = kind === 'Pod' ? { pod: `${ns}/${name}` } : { workload: `${kind}/${ns}/${name}` };
  const [range, setRange] = React.useState('6h');
  const [group, setGroup] = React.useState<'workload' | 'pod'>(kind === 'Pod' ? 'workload' : 'pod');
  const summary = useSummary(application);
  const w = summary.data?.workloads.find((x) => x.kind === kind && x.namespace === ns && x.name === name);
  return (
    <Frame panel>
      <ErrorBox error={summary.error} />
      {w && (
        <div className='thd-card thd-panel-head'>
          <span>
            <strong>{w.ready}</strong> / {w.pods} pods ready
          </span>
          <span style={{ minWidth: 160 }}>
            <span className='thd-muted'>CPU</span> <Usage used={w.cpu} request={w.cpuRequest} limit={w.cpuLimit} unit='cores' />
          </span>
          <span style={{ minWidth: 160 }}>
            <span className='thd-muted'>Memory</span> <Usage used={w.memory} request={w.memRequest} limit={w.memLimit} unit='bytes' />
          </span>
          <span style={{ color: w.restarts >= 1 ? STATUS.warn : undefined }}>{Math.round(w.restarts)} restarts (1h)</span>
          {w.alerts > 0 && (
            <span style={{ color: STATUS.bad }}>
              <i className='fa fa-bell' /> {w.alerts} firing
            </span>
          )}
        </div>
      )}
      <div className='thd-toolbar'>
        <Seg value={range} options={RANGES} onChange={setRange} />
        {kind !== 'Pod' && <Seg value={group} options={[['pod', 'By pod'], ['workload', 'Total']]} onChange={setGroup} />}
      </div>
      <ChartGrid app={application} sel={sel} range={range} group={group} />
    </Frame>
  );
};

// Status panel item: current CPU, memory and firing alerts of the application.
const StatusPanel = ({ application, openFlyout }: { application: Application; openFlyout: () => void }) => {
  const { data, error } = useSummary(application);
  const t = data?.totals;
  return (
    <div className='application-status-panel__item' style={{ cursor: 'pointer' }} onClick={openFlyout}>
      <div style={{ lineHeight: '19.5px', marginBottom: '0.3em' }}>
        <label className='application-status-panel__item-name' style={{ marginBottom: 0 }}>
          METRICS
        </label>
      </div>
      <div className='application-status-panel__item-value' style={{ fontSize: 14 }}>
        <i className={`fa ${ICON}`} style={{ marginRight: 6, color: '#8a63c7' }} />
        {error && !data ? (
          <span style={{ color: '#8FA4B1', fontSize: 12 }} title={error.message}>
            unavailable
          </span>
        ) : t ? (
          <span title={`${t.pods} pods · CPU ${formatValue(t.cpu, 'cores')} of ${formatValue(t.cpuRequest, 'cores')} requested · memory ${formatValue(t.memory, 'bytes')} of ${formatValue(t.memRequest, 'bytes')} requested`}>
            <span style={{ marginRight: 10, whiteSpace: 'nowrap' }}>{formatValue(t.cpu, 'cores')} CPU</span>
            <span style={{ marginRight: 10, whiteSpace: 'nowrap' }}>{formatValue(t.memory, 'bytes')}</span>
            {t.alerts > 0 && (
              <span style={{ color: STATUS.bad, whiteSpace: 'nowrap' }}>
                <i className='fa fa-bell' /> {t.alerts}
              </span>
            )}
          </span>
        ) : (
          <span style={{ color: '#8FA4B1', fontSize: 12 }}>…</span>
        )}
      </div>
      <div className='application-status-panel__item-name' style={{ color: '#8FA4B1', fontSize: 12 }}>
        Thanos{t && t.restarts >= 1 ? ` · ${Math.round(t.restarts)} restarts (1h)` : ''}
      </div>
    </div>
  );
};

const Flyout = ({ application }: { application: Application }) => (
  <div style={{ padding: '0 1em' }}>
    <AppMetrics application={application} flyout />
  </div>
);

const AppView = ({ application }: { application: Application }) => <AppMetrics application={application} />;

// Kinds that own pods. Groups are matched literally; the core group is "".
const KINDS: Array<[string, string]> = [
  ['apps', 'Deployment'],
  ['apps', 'StatefulSet'],
  ['apps', 'DaemonSet'],
  ['batch', 'Job'],
  ['batch', 'CronJob'],
  ['argoproj.io', 'Rollout'],
  ['', 'Pod'],
];

((window: Window) => {
  const api = (window as any).extensionsAPI;
  if (!api) return;
  for (const [group, kind] of KINDS) {
    api.registerResourceExtension(ResourceTab, group, kind, TITLE, { icon: `fa ${ICON}` });
  }
  api.registerStatusPanelExtension(StatusPanel, TITLE, 'thanos', Flyout);
  // Left navigation page across all applications. Argo CD appends extension
  // pages to the end of the navigation; the position can't be chosen.
  if (api.registerSystemLevelExtension) {
    api.registerSystemLevelExtension(FleetMetrics, TITLE, '/metrics', ICON);
  }
  // Extra view in each application (next to tree / network / list).
  if (api.registerAppViewExtension) {
    api.registerAppViewExtension(AppView, TITLE, ICON);
  }
})(window);
