import type { Application, RightsizingResponse } from './types';

export interface ReportApplication {
  app: Application;
  cluster: { name: string; value?: string };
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
