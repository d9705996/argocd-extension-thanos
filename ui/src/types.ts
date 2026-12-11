// Minimal shapes of what Argo CD passes to extensions.
export interface Application {
  metadata: { name: string; namespace?: string };
  spec: { project?: string; destination?: { server?: string; name?: string; namespace?: string } };
}

export interface LiveResource {
  apiVersion?: string;
  kind?: string;
  metadata?: { name?: string; namespace?: string };
}

// Backend API (backend/internal/server).
export interface Cluster {
  name: string; // Argo CD cluster name
  value: string; // cluster label value in Thanos
}

export interface Stats {
  pods: number;
  ready: number;
  cpu: number;
  cpuRequest: number;
  cpuLimit: number;
  memory: number;
  memRequest: number;
  memLimit: number;
  restarts: number;
  oomKilled: number;
  alerts: number;
}

export interface WorkloadStats extends Stats {
  kind: string;
  namespace: string;
  name: string;
}

export interface Alert {
  name: string;
  severity?: string;
  state: 'firing' | 'pending';
  labels: Record<string, string>;
  activeAt?: string;
  summary?: string;
  description?: string;
  runbookUrl?: string;
  level: 'pod' | 'workload' | 'namespace';
  workload?: string;
}

export interface SummaryResponse {
  application: string;
  cluster: Cluster;
  at: string;
  totals: Stats;
  workloads: WorkloadStats[];
  alerts: Alert[];
  warnings: string[];
  errors: string[];
  thanosUI?: string;
}

export type Unit = 'cores' | 'bytes' | 'Bps' | 'reqps' | 'seconds' | 'percent' | 'count' | string;

export interface PanelInfo {
  id: string;
  title: string;
  description?: string;
  unit: Unit;
  agg: string;
  refs?: string[];
  impact?: boolean;
}

export interface Line {
  name: string;
  workload?: string;
  mean: number;
  max: number;
  last: number;
  points: Array<[number, number]>;
}

export interface Sync {
  id: number;
  revision: string;
  started: string;
  deployed: string;
}

export interface MetricsResponse {
  panel: PanelInfo;
  query: string;
  start: number;
  end: number;
  step: number;
  lines: Line[];
  refs: Line[];
  syncs: Sync[];
  warnings: string[];
}

export interface AlertTimeline {
  name: string;
  severity?: string;
  labels: Record<string, string>;
  level: string;
  workload?: string;
  intervals: Array<[number, number]>;
}

export interface AlertsResponse {
  current: Alert[];
  timeline: AlertTimeline[];
  start: number;
  end: number;
  syncs: Sync[];
  warnings: string[];
}

export interface ImpactMetric {
  panel: string;
  title: string;
  unit: Unit;
  better?: 'lower' | 'higher';
  before?: number;
  after?: number;
  verdict: 'better' | 'worse' | 'same' | 'changed' | 'unknown';
  error?: string;
}

export interface SyncImpact {
  id: number;
  revision: string;
  started: string;
  deployed: string;
  initiatedBy?: string;
  automated?: boolean;
  status: 'complete' | 'collecting' | 'waiting';
  beforeFrom: string;
  afterFrom: string;
  afterTo: string;
  metrics: ImpactMetric[];
}

export interface ImpactResponse {
  window: string;
  syncs: SyncImpact[];
}

export type SizingVerdict = 'ok' | 'over' | 'under' | 'missing' | 'oom-risk' | 'no-data';

export interface Sizing {
  workload: string;
  kind: string;
  namespace: string;
  name: string;
  container: string;
  pods: number;
  cpuP95: number;
  cpuMax: number;
  memP95: number;
  memMax: number;
  cpuRequest: number;
  cpuLimit: number;
  memRequest: number;
  memLimit: number;
  recCpuRequest: number;
  recMemRequest: number;
  recMemLimit: number;
  cpuVerdict: SizingVerdict;
  memVerdict: SizingVerdict;
  cpuSavings: number;
  memSavings: number;
}

export interface RightsizingResponse {
  range: string;
  at: string;
  rows: Sizing[];
  warnings: string[];
}

export interface StoreInfo {
  type: string;
  name: string;
  lastCheck?: string;
  lastError?: string;
  labelSets: Array<Record<string, string>>;
  minTime: number;
  maxTime: number;
}

export interface ThanosResponse {
  cluster: Cluster;
  clusterLabel: string;
  labelValues: string[];
  found: boolean;
  stores: StoreInfo[];
  storesApi: boolean;
  storesError?: string;
  thanosUI?: string;
}
