import * as React from 'react';
import {
  AlertsResponse,
  Application,
  ImpactResponse,
  MetricsResponse,
  PanelInfo,
  RightsizingResponse,
  SummaryResponse,
  ThanosResponse,
} from './types';

const EXTENSION = 'thanos';
// Parallel proxy calls when scanning every application. The backend answers
// them from one snapshot per cluster, so the limit protects argocd-server.
const FLEET_CONCURRENCY = 12;
const PUBLISH_MS = 300;

export class ApiError extends Error {
  constructor(message: string, public status: number) {
    super(message);
  }
}

// Resolve against <base href> so Argo CD served under a sub path still works.
export function argoURL(path: string): URL {
  return new URL(path.replace(/^\//, ''), document.baseURI);
}

async function call<T>(url: URL, init: RequestInit = {}): Promise<T> {
  const res = await fetch(url.toString(), { credentials: 'same-origin', ...init });
  if (!res.ok) {
    let msg = '';
    const text = await res.text().catch(() => '');
    try {
      msg = JSON.parse(text).error || '';
    } catch {
      msg = text.trim(); // Argo CD's own errors are plain text
    }
    if ((res.status === 401 || res.status === 403) && !msg) {
      msg = 'Permission denied. Your Argo CD role needs "extensions, invoke, thanos".';
    }
    throw new ApiError(msg || `HTTP ${res.status}`, res.status);
  }
  return res.json();
}

// Argo CD authorizes every proxy call through an application the user can read.
function appHeaders(app: Application): Record<string, string> {
  return {
    'Argocd-Application-Name': `${app.metadata.namespace || 'argocd'}:${app.metadata.name}`,
    'Argocd-Project-Name': app.spec.project || 'default',
  };
}

function ext<T>(app: Application, path: string, params: Record<string, string | undefined> = {}, signal?: AbortSignal): Promise<T> {
  const url = argoURL(`extensions/${EXTENSION}/api/v1/${path}`);
  Object.entries(params).forEach(([k, v]) => v && url.searchParams.set(k, v));
  return call(url, { headers: appHeaders(app), signal });
}

export const fetchSummary = (app: Application) => ext<SummaryResponse>(app, 'summary');
export const fetchPanels = (app: Application) => ext<{ panels: PanelInfo[]; thanosUI?: string }>(app, 'panels');
export const fetchThanos = (app: Application) => ext<ThanosResponse>(app, 'thanos');

export interface Selection {
  workload?: string; // "Kind/namespace/name"
  pod?: string; // "namespace/name"
}

export const fetchMetrics = (app: Application, panel: string, range: string, group: string, sel: Selection, end?: number) =>
  ext<MetricsResponse>(app, 'metrics', { panel, range, group, workload: sel.workload, pod: sel.pod, end: end ? String(end) : undefined });
export const fetchAlerts = (app: Application, range: string) => ext<AlertsResponse>(app, 'alerts', { range });
export const fetchImpact = (app: Application, window: string) => ext<ImpactResponse>(app, 'impact', { window });
export const fetchRightsizing = (app: Application, range: string, signal?: AbortSignal) => ext<RightsizingResponse>(app, 'rightsizing', { range }, signal);

export interface Loadable<T> {
  data?: T;
  error?: Error;
  loading: boolean;
  updatedAt?: Date;
  reload: () => void;
}

// Loads `load` whenever `key` changes, and every `refreshMs` while mounted.
// The previous data stays visible while a refresh runs, but not when the key
// changes (another app, panel or range).
export function useLoad<T>(key: string, load: () => Promise<T>, refreshMs = 0): Loadable<T> {
  const [state, setState] = React.useState<Omit<Loadable<T>, 'reload'>>({ loading: true });
  const [tick, setTick] = React.useState(0);
  const shownKey = React.useRef(key);
  if (shownKey.current !== key) {
    shownKey.current = key;
    setState({ loading: true });
  }
  React.useEffect(() => {
    let cancelled = false;
    const run = () => {
      setState((s) => (s.loading ? s : { ...s, loading: true }));
      load().then(
        (data) => !cancelled && setState({ data, loading: false, updatedAt: new Date() }),
        (error) => !cancelled && setState((s) => ({ data: s.data, updatedAt: s.updatedAt, error, loading: false })),
      );
    };
    run();
    const timer = refreshMs > 0 ? window.setInterval(() => !document.hidden && run(), refreshMs) : undefined;
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, tick]);
  return { ...state, reload: () => setTick((t) => t + 1) };
}

const appKey = (app: Application) => `${app.metadata.namespace}/${app.metadata.name}`;

export const useSummary = (app: Application) => useLoad(`summary|${appKey(app)}`, () => fetchSummary(app), 30_000);
export const usePanels = (app: Application) => useLoad(`panels|${appKey(app)}`, () => fetchPanels(app));

// Link that opens a resource inside its application, with the Metrics tab
// selected (resource tabs are keyed extension-<index>; we register one per kind).
export function resourceLink(app: Application, kind: string, namespace: string, name: string): string {
  const group = kind === 'Pod' ? '' : kind === 'Job' || kind === 'CronJob' ? 'batch' : kind === 'Rollout' ? 'argoproj.io' : 'apps';
  const url = argoURL(`applications/${app.metadata.namespace || 'argocd'}/${app.metadata.name}`);
  url.searchParams.set('node', `${group}/${kind}/${namespace}/${name}/0`);
  url.searchParams.set('tab', 'extension-0');
  return url.toString();
}

export function appLink(app: Application, view?: string): string {
  const url = argoURL(`applications/${app.metadata.namespace || 'argocd'}/${app.metadata.name}`);
  if (view) url.searchParams.set('view', view);
  return url.toString();
}

// "Open in Thanos": the query in the Thanos UI, if the backend knows its URL.
export function thanosLink(base: string | undefined, query: string, range: string): string | undefined {
  if (!base) return undefined;
  const url = new URL(base.replace(/\/$/, '') + '/graph');
  url.searchParams.set('g0.expr', query);
  url.searchParams.set('g0.tab', '0');
  url.searchParams.set('g0.range_input', range);
  url.searchParams.set('g0.deduplicate', '1');
  url.searchParams.set('g0.partial_response', '1');
  return url.toString();
}

export interface ArgoCluster {
  server: string;
  name: string;
}

// Clusters registered in Argo CD (RBAC filtered). Used only to label and filter
// applications; empty if the user may not list clusters.
export async function fetchClusters(): Promise<ArgoCluster[]> {
  try {
    const body = await call<{ items: ArgoCluster[] | null }>(argoURL('api/v1/clusters'));
    return (body.items || []).map((c) => ({ server: c.server, name: c.name }));
  } catch {
    return [];
  }
}

// Applications the current user can see (Argo CD applies RBAC), minimal fields.
export async function fetchApplications(): Promise<Application[]> {
  const url = argoURL('api/v1/applications');
  url.searchParams.set('fields', 'items.metadata.name,items.metadata.namespace,items.spec.project,items.spec.destination');
  const body = await call<{ items: Application[] | null }>(url);
  return (body.items || []).sort((a, b) => a.metadata.name.localeCompare(b.metadata.name));
}

export interface AppEntry {
  app: Application;
  data?: SummaryResponse;
  error?: Error;
}

export interface FleetState {
  entries: AppEntry[];
  clusters: ArgoCluster[];
  total: number;
  done: number;
  loading: boolean;
  error?: Error;
  updatedAt?: Date;
  reload: () => void;
}

// Summaries of every application the user can see. One proxy call per
// application keeps Argo CD's per-application RBAC in force.
export function useFleet(): FleetState {
  const [state, setState] = React.useState<Omit<FleetState, 'reload'>>({ entries: [], clusters: [], total: 0, done: 0, loading: true });
  const [tick, setTick] = React.useState(0);
  const prev = React.useRef<AppEntry[]>([]);
  prev.current = state.entries;

  React.useEffect(() => {
    let cancelled = false;
    setState((s) => ({ ...s, loading: true, error: undefined }));
    (async () => {
      let apps: Application[];
      let clusters: ArgoCluster[];
      try {
        [apps, clusters] = await Promise.all([fetchApplications(), fetchClusters()]);
      } catch (error: any) {
        if (!cancelled) setState({ entries: [], clusters: [], total: 0, done: 0, loading: false, error });
        return;
      }
      // On refresh, keep each application's previous numbers until new ones arrive.
      const previous = new Map(prev.current.map((e) => [appKey(e.app), e]));
      const entries: AppEntry[] = apps.map((app) => {
        const p = previous.get(appKey(app));
        return p?.data ? { app, data: p.data } : { app };
      });
      let next = 0;
      let done = 0;
      let last = 0;
      let pending: number | undefined;
      const publishNow = () => {
        last = Date.now();
        pending = undefined;
        if (!cancelled) setState({ entries: [...entries], clusters, total: apps.length, done, loading: done < apps.length, updatedAt: new Date() });
      };
      const publish = () => {
        if (done >= apps.length) {
          window.clearTimeout(pending);
          publishNow();
        } else if (pending === undefined) {
          pending = window.setTimeout(publishNow, Math.max(0, PUBLISH_MS - (Date.now() - last)));
        }
      };
      publishNow();
      const worker = async () => {
        while (next < apps.length && !cancelled) {
          const i = next++;
          try {
            entries[i] = { app: apps[i], data: await fetchSummary(apps[i]) };
          } catch (error: any) {
            entries[i] = { app: apps[i], error };
          }
          done++;
          publish();
        }
      };
      await Promise.all(Array.from({ length: Math.min(FLEET_CONCURRENCY, apps.length) }, worker));
    })();
    return () => {
      cancelled = true;
    };
  }, [tick]);

  return { ...state, reload: () => setTick((t) => t + 1) };
}
