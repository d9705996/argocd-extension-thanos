import assert from 'node:assert/strict';
import test from 'node:test';
import { buildRightsizingReport, selectReportApplications } from '../src/rightsizing-report.ts';

const app = (name) => ({ app: { metadata: { name, namespace: 'argocd' }, spec: { project: 'default' } }, cluster: { name: 'uk', value: 'uk-1' } });

test('cluster-filtered reports include failed summaries using destination and cluster aliases', async () => {
  const entry = (name, destination, cluster) => ({
    app: { metadata: { name }, spec: { project: 'default', destination } },
    ...(cluster ? { data: { cluster: { name: cluster, value: cluster } } } : { error: new Error('summary failed') }),
  });
  const entries = [
    entry('good', { server: 'https://prod' }, 'prod'),
    entry('failed', { name: 'production' }),
    entry('other', { server: 'https://other' }, 'other'),
    entry('other-failed', { server: 'https://other' }),
    entry('uncertain', { server: 'https://unknown' }),
  ];
  const selected = selectReportApplications(entries, [{ server: 'https://prod', name: 'production' }], { cluster: 'prod', project: '', q: '' });
  assert.deepEqual(selected.map((item) => item.app.metadata.name), ['good', 'failed', 'uncertain']);
  assert.deepEqual(selected[1].cluster, { name: 'prod', value: 'prod' });
  assert.equal(selected[2].clusterMatch, 'unknown');
  const called = [];
  const report = await buildRightsizingReport(selected, { cluster: 'prod', project: '', q: '' }, '7d', async (application) => {
    called.push(application.metadata.name);
    if (application.metadata.name === 'failed') throw new Error('unavailable');
    return { range: '7d', at: '', rows: [], warnings: [] };
  }, () => {});
  assert.deepEqual(called, ['good', 'failed', 'uncertain']);
  assert.equal(report.applications[1].status, 'error');
  assert.equal(report.applications[2].clusterMatch, 'unknown');
});

test('unknown or conflicting destination mappings are not silently excluded', () => {
  const failed = { app: { metadata: { name: 'failed' }, spec: { project: 'default', destination: { server: 'https://shared' } } }, error: new Error('failed') };
  const peer = (name, cluster) => ({ app: { metadata: { name }, spec: { project: 'default', destination: { server: 'https://shared' } } }, data: { cluster: { name: cluster, value: cluster } } });
  const filters = { cluster: 'prod', project: '', q: '' };
  assert.equal(selectReportApplications([failed], [], filters)[0].clusterMatch, 'unknown');
  assert.equal(selectReportApplications([failed, peer('a', 'prod'), peer('b', 'other')], [], filters)[0].clusterMatch, 'unknown');
  assert.deepEqual(selectReportApplications([failed], [], { ...filters, project: 'other' }), []);
});

test('preserves recommendations, empty results, warnings and per-application errors', async () => {
  const rows = [{ container: 'web', cpuVerdict: 'over', recCpuRequest: 0.1, memVerdict: 'no-data' }];
  const inputs = [app('good'), app('empty'), app('failed')];
  const progress = [];
  const report = await buildRightsizingReport(inputs, { cluster: 'uk', project: '', q: '' }, '7d', async (application, range) => {
    assert.equal(range, '7d');
    if (application.metadata.name === 'failed') throw new Error('forbidden');
    return { range, at: '2026-01-01T00:00:00Z', rows: application.metadata.name === 'good' ? rows : [], warnings: ['partial data'] };
  }, (done, total) => progress.push([done, total]));

  assert.equal(report.schemaVersion, 1);
  assert.equal(report.range, '7d');
  assert.deepEqual(report.filters, { cluster: 'uk', project: '', q: '' });
  assert.deepEqual(report.applications[0], { ...inputs[0], status: 'ok', data: { range: '7d', at: '2026-01-01T00:00:00Z', rows, warnings: ['partial data'] } });
  assert.deepEqual(report.applications[1].data.rows, []);
  assert.deepEqual(report.applications[2], { ...inputs[2], status: 'error', error: 'forbidden' });
  assert.deepEqual(progress, [[1, 3], [2, 3], [3, 3]]);
  assert.deepEqual(JSON.parse(JSON.stringify(report)), report);
});

test('limits concurrent requests and retains application order', async () => {
  let active = 0;
  let maxActive = 0;
  const inputs = Array.from({ length: 10 }, (_, i) => app(String(i)));
  const report = await buildRightsizingReport(inputs, { cluster: '', project: '', q: '' }, '24h', async () => {
    maxActive = Math.max(maxActive, ++active);
    await new Promise((resolve) => setTimeout(resolve, 5));
    active--;
    return { range: '24h', at: '', rows: [], warnings: [] };
  }, () => {});
  assert.equal(maxActive, 3);
  assert.deepEqual(report.applications.map((a) => a.app.metadata.name), inputs.map((a) => a.app.metadata.name));
});

test('cancellation stops scheduling and does not produce a partial report', async () => {
  const controller = new AbortController();
  let calls = 0;
  await assert.rejects(buildRightsizingReport(Array.from({ length: 10 }, (_, i) => app(String(i))), { cluster: '', project: '', q: '' }, '7d', async () => {
    calls++;
    controller.abort();
    return { range: '7d', at: '', rows: [], warnings: [] };
  }, () => {}, controller.signal), { name: 'AbortError' });
  assert.equal(calls, 1);
});
