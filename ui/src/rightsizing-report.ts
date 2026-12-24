import type { AppEntry, ArgoCluster } from './api';
import type { Application, RightsizingResponse } from './types';

export interface ReportApplication {
  app: Application;
  cluster: { name: string; value?: string };
  clusterMatch?: 'unknown';
}

export interface ReportFilters {
  cluster: string;
  project: string;
  q: string;
}

type ReportResult = ReportApplication & (
  | { status: 'ok'; data: RightsizingResponse }
  | { status: 'error'; error: string }
);

// Each request runs eight backend queries, so keep fleet-wide scans bounded.
const CONCURRENCY = 3;

function sameDestination(a: Application, b: Application, clusters: ArgoCluster[]): boolean {
  const left = a.spec.destination;
  const right = b.spec.destination;
  if (!left || !right) return false;
  if ((left.server && left.server === right.server) || (left.name && left.name === right.name)) return true;
  return clusters.some((c) =>
    !!((left.server && left.server === c.server) || (left.name && left.name === c.name)) &&
    !!((right.server && right.server === c.server) || (right.name && right.name === c.name)),
  );
}

export function selectReportApplications(entries: AppEntry[], clusters: ArgoCluster[], filters: ReportFilters): ReportApplication[] {
  const q = filters.q.trim().toLowerCase();
  return entries.flatMap((entry) => {
    const app = entry.app;
    if (filters.project && app.spec.project !== filters.project) return [];
    if (q && !app.metadata.name.toLowerCase().includes(q) && !(app.spec.destination?.namespace || '').includes(q)) return [];

    const cluster = entry.data?.cluster || { name: app.spec.destination?.name || app.spec.destination?.server || 'unknown' };
    if (!filters.cluster) return [{ app, cluster }];
    if (entry.data) return cluster.name === filters.cluster ? [{ app, cluster }] : [];

    const peers = entries.filter((other) => other.data && sameDestination(app, other.app, clusters));
    const names = new Set(peers.map((other) => other.data!.cluster.name));
    if (names.size === 1) return names.has(filters.cluster) ? [{ app, cluster: peers[0].data!.cluster }] : [];
    return [{ app, cluster, clusterMatch: 'unknown' as const }];
  });
}

export async function buildRightsizingReport(
  applications: ReportApplication[],
  filters: ReportFilters,
  range: string,
  fetchSizing: (app: Application, range: string, signal?: AbortSignal) => Promise<RightsizingResponse>,
  onProgress: (done: number, total: number) => void,
  signal?: AbortSignal,
) {
  const results: ReportResult[] = new Array(applications.length);
  let next = 0;
  let done = 0;
  const worker = async () => {
    while (next < applications.length) {
      signal?.throwIfAborted();
      const i = next++;
      const application = applications[i];
      try {
        const data = await fetchSizing(application.app, range, signal);
        results[i] = { ...application, status: 'ok', data };
      } catch (error: unknown) {
        signal?.throwIfAborted();
        results[i] = { ...application, status: 'error', error: error instanceof Error ? error.message : String(error) };
      }
      signal?.throwIfAborted();
      onProgress(++done, applications.length);
    }
  };
  await Promise.all(Array.from({ length: Math.min(CONCURRENCY, applications.length) }, worker));
  return {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    range,
    filters,
    units: { cpu: 'cores', memory: 'bytes', savings: 'estimated across current pods, with a minimum of one' },
    note: 'Recommendations use p95 plus 15% for requests and peak memory plus 30% for memory limits, with minimums and rounding. They cannot account for short startup peaks or application requirements. Zero current requests or limits mean unset; no-data verdicts have no recommendation. Review warnings and failures before applying.',
    applications: results,
  };
}
