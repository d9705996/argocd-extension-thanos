import * as React from 'react';
import { fetchThanos, useLoad } from '../api';
import { Empty, ErrorBox, Loading, ReloadButton, STATUS } from '../components';
import { ago, formatDateTime } from '../format';
import { Application, StoreInfo, ThanosResponse } from '../types';

// Thanos setup as seen through one application: whether Thanos has data for
// the application's cluster, and the health and time range of every store.
export function ThanosStatus({ app }: { app: Application }) {
  const state = useLoad(`thanos|${app.metadata.namespace}/${app.metadata.name}`, () => fetchThanos(app), 60_000);
  if (!state.data) return state.error ? <ErrorBox error={state.error} /> : <Loading what='Thanos status' />;
  return <ThanosView d={state.data} reload={state} />;
}

export function ThanosView({ d, reload, clusters }: { d: ThanosResponse; reload?: { loading: boolean; reload: () => void }; clusters?: string[] }) {
  const healthy = d.stores.filter((s) => !s.lastError).length;
  return (
    <div className='thd-stack'>
      <div className='thd-card'>
        <div className='thd-card__head'>
          <h4 className='thd-card__title'>Cluster mapping</h4>
          <span style={{ flex: 1 }} />
          {d.thanosUI && (
            <a className='thd-link' href={d.thanosUI} target='_blank' rel='noopener noreferrer'>
              Thanos UI <i className='fa fa-external-link-alt' />
            </a>
          )}
          {reload && <ReloadButton state={reload} />}
        </div>
        <div className='thd-card__body'>
          {d.clusterLabel ? (
            <dl className='thd-kv'>
              <dt>Cluster label</dt>
              <dd>
                <code>{d.clusterLabel}</code>
              </dd>
              {!clusters && (
                <>
                  <dt>This application</dt>
                  <dd>
                    Argo CD cluster <strong>{d.cluster.name}</strong> → <code>{`${d.clusterLabel}="${d.cluster.value}"`}</code>{' '}
                    {d.found ? (
                      <span className='thd-verdict' style={{ color: STATUS.good }}>
                        <i className='fa fa-check-circle' /> Thanos has data
                      </span>
                    ) : (
                      <span className='thd-verdict' style={{ color: STATUS.bad }}>
                        <i className='fa fa-times-circle' /> no series with this value: set CLUSTERS on the backend
                      </span>
                    )}
                  </dd>
                </>
              )}
              <dt>Values in Thanos</dt>
              <dd style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {d.labelValues.length === 0 ? <span className='thd-muted'>none: no series carries this label</span> : null}
                {d.labelValues.map((v) => (
                  <span key={v} className='thd-tag' style={clusters && !clusters.includes(v) ? { opacity: 0.6 } : undefined} title={clusters && !clusters.includes(v) ? 'No visible application maps to this value' : undefined}>
                    {v}
                  </span>
                ))}
              </dd>
            </dl>
          ) : (
            <div className='thd-muted'>CLUSTER_LABEL is empty: the backend treats all data as coming from Argo CD's own cluster.</div>
          )}
        </div>
      </div>

      <div className='thd-card'>
        <div className='thd-card__head'>
          <h4 className='thd-card__title'>Store endpoints</h4>
          {d.storesApi && (
            <span className='thd-card__sub'>
              {healthy} of {d.stores.length} healthy
            </span>
          )}
        </div>
        {!d.storesApi ? (
          <div className='thd-card__body thd-muted'>{d.storesError}</div>
        ) : d.stores.length === 0 ? (
          <Empty icon='fa-database'>Thanos Query reports no store endpoints.</Empty>
        ) : (
          <StoresTable stores={d.stores} />
        )}
      </div>
    </div>
  );
}

const TYPE_ICON: Record<string, string> = { sidecar: 'fa-satellite-dish', store: 'fa-archive', rule: 'fa-gavel', receive: 'fa-inbox', query: 'fa-search' };

function StoresTable({ stores }: { stores: StoreInfo[] }) {
  return (
    <div className='thd-card__body--flush'>
      <table className='thd-table'>
        <thead>
          <tr>
            <th>Type</th>
            <th>Endpoint</th>
            <th>Health</th>
            <th>External labels</th>
            <th>Data from</th>
            <th>to</th>
          </tr>
        </thead>
        <tbody>
          {stores.map((s, i) => (
            <tr key={i}>
              <td style={{ whiteSpace: 'nowrap' }}>
                <i className={`fa ${TYPE_ICON[s.type] || 'fa-database'}`} style={{ marginRight: 6, opacity: 0.7 }} />
                {s.type}
              </td>
              <td style={{ wordBreak: 'break-all' }}>{s.name}</td>
              <td>
                {s.lastError ? (
                  <span className='thd-verdict' style={{ color: STATUS.bad }} title={s.lastError}>
                    <i className='fa fa-times-circle' /> {s.lastError.length > 60 ? s.lastError.slice(0, 60) + '…' : s.lastError}
                  </span>
                ) : (
                  <span className='thd-verdict' style={{ color: STATUS.good }} title={s.lastCheck ? `checked ${ago(s.lastCheck)}` : undefined}>
                    <i className='fa fa-check-circle' /> up
                  </span>
                )}
              </td>
              <td>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
                  {s.labelSets.flatMap((ls, j) =>
                    Object.entries(ls)
                      .filter(([k]) => !k.startsWith('__'))
                      .map(([k, v]) => (
                        <span key={`${j}/${k}`} className='thd-tag'>
                          {k}={v}
                        </span>
                      )),
                  )}
                </div>
              </td>
              <td className='thd-num'>{timeOf(s.minTime)}</td>
              <td className='thd-num'>{timeOf(s.maxTime)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// Stores report +/- "infinity" (max int64 ms) for open ends.
function timeOf(ms: number): string {
  if (!ms || Math.abs(ms) > 8.64e15) return ms > 0 ? 'now' : '—';
  return formatDateTime(new Date(ms));
}
