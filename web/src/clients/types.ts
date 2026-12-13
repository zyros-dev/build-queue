// Shapes returned by the server. They mirror the Go structs in internal/store.

export type JobStatus = "queued" | "running" | "passed" | "failed" | "cancelled";

export interface User {
  id: number;
  name: string;
  admin: boolean;
  token_hint: string;
  created_at: number;
  last_used_at: number;
}

export interface Sample {
  ts: number;
  cores: number;
  cores_max: number;
  mem: number;
  mem_max: number;
  disk: number;
  disk_total: number;
  gpu: number;
  vram: number;
  vram_total: number;
}

export interface Job {
  id: number;
  workspace: string;
  user: string;
  user_id: number;
  status: JobStatus;
  snapshot: string;
  worker_id: number;
  worker: string;
  cpus: number;
  cpuset: number[];
  mem_bytes: number;
  alone: boolean;
  retry: number;
  exit_code: number;
  oom: boolean;
  peak_mem_bytes: number;
  wait_reason: string;
  error: string;
  created_at: number;
  started_at: number;
  finished_at: number;
}

export interface Worker {
  id: number;
  name: string;
  address: string;
  cores: number;
  mem_bytes: number;
  os: string;
  arch: string;
  gpu: boolean;
  disk_budget_bytes: number;
  online: boolean;
  last_error: string;
  live: Sample;
  running: Job[];
}

export interface State {
  me: User;
  shared: boolean;
  workers: Worker[];
  queue: Job[];
  recent: Job[];
  now: number;
}

export interface WorkspaceConfig {
  image: string;
  run: string;
  cpus: number;
  gpu: boolean;
  cache: string[];
  artifacts: string[];
}

export interface Workspace {
  id: number;
  name: string;
  owner: string;
  worker: string;
  worker_id: number;
  config: WorkspaceConfig;
  snapshot: string;
  peak_mem_bytes: number;
  builds: number;
  last_used_at: number;
  created_at: number;
}

export interface Settings {
  memory_margin_pct: number;
  starve_limit: number;
  cache_expiry_days: number;
  default_cpus: number;
  public_url: string;
}

export interface Metrics {
  from: number;
  to: number;
  bucket: number;
  points: Sample[];
}

export interface NewUser {
  user: User;
  token: string;
  guide: string;
}

export interface WorkerInput {
  name: string;
  address: string;
  gpu: boolean;
  disk_budget_bytes: number;
}
