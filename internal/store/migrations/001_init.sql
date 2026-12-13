CREATE TABLE users (
  id           INTEGER PRIMARY KEY,
  name         TEXT NOT NULL UNIQUE,
  admin        INTEGER NOT NULL DEFAULT 0,
  token_hash   TEXT NOT NULL UNIQUE,
  token_hint   TEXT NOT NULL,
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE workers (
  id                INTEGER PRIMARY KEY,
  name              TEXT NOT NULL UNIQUE,
  address           TEXT NOT NULL DEFAULT '',
  cores             INTEGER NOT NULL DEFAULT 0,
  mem_bytes         INTEGER NOT NULL DEFAULT 0,
  os                TEXT NOT NULL DEFAULT '',
  arch              TEXT NOT NULL DEFAULT '',
  gpu               INTEGER NOT NULL DEFAULT 0,
  disk_budget_bytes INTEGER NOT NULL DEFAULT 0,
  online            INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT NOT NULL DEFAULT '',
  created_at        INTEGER NOT NULL
);

CREATE TABLE workspaces (
  id             INTEGER PRIMARY KEY,
  name           TEXT NOT NULL UNIQUE,
  owner_id       INTEGER NOT NULL REFERENCES users(id),
  worker_id      INTEGER REFERENCES workers(id) ON DELETE SET NULL,
  image          TEXT NOT NULL,
  run            TEXT NOT NULL,
  cpus           INTEGER NOT NULL DEFAULT 0,
  gpu            INTEGER NOT NULL DEFAULT 0,
  cache_paths    TEXT NOT NULL DEFAULT '[]',
  artifact_paths TEXT NOT NULL DEFAULT '[]',
  manifest       TEXT NOT NULL DEFAULT '{}',
  snapshot       TEXT NOT NULL DEFAULT '',
  peak_mem_bytes INTEGER NOT NULL DEFAULT 0,
  builds         INTEGER NOT NULL DEFAULT 0,
  last_used_at   INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL
);

CREATE TABLE jobs (
  id             INTEGER PRIMARY KEY,
  workspace_id   INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  user_id        INTEGER NOT NULL REFERENCES users(id),
  status         TEXT NOT NULL,
  snapshot       TEXT NOT NULL DEFAULT '',
  worker_id      INTEGER REFERENCES workers(id) ON DELETE SET NULL,
  cpus           INTEGER NOT NULL DEFAULT 0,
  cpuset         TEXT NOT NULL DEFAULT '[]',
  mem_bytes      INTEGER NOT NULL DEFAULT 0,
  alone          INTEGER NOT NULL DEFAULT 0,
  retry          INTEGER NOT NULL DEFAULT 0,
  skipped        INTEGER NOT NULL DEFAULT 0,
  exit_code      INTEGER NOT NULL DEFAULT 0,
  oom            INTEGER NOT NULL DEFAULT 0,
  peak_mem_bytes INTEGER NOT NULL DEFAULT 0,
  wait_reason    TEXT NOT NULL DEFAULT '',
  error          TEXT NOT NULL DEFAULT '',
  created_at     INTEGER NOT NULL,
  started_at     INTEGER NOT NULL DEFAULT 0,
  finished_at    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX jobs_status ON jobs(status, id);
CREATE INDEX jobs_workspace ON jobs(workspace_id, id);

-- res is the sample width in seconds: 2 for raw samples, 60 for rollups.
CREATE TABLE samples (
  worker_id  INTEGER NOT NULL,
  res        INTEGER NOT NULL,
  ts         INTEGER NOT NULL,
  cores_used REAL NOT NULL DEFAULT 0,
  cores_max  REAL NOT NULL DEFAULT 0,
  mem_used   INTEGER NOT NULL DEFAULT 0,
  mem_max    INTEGER NOT NULL DEFAULT 0,
  disk_used  INTEGER NOT NULL DEFAULT 0,
  disk_total INTEGER NOT NULL DEFAULT 0,
  gpu_util   REAL NOT NULL DEFAULT 0,
  vram_used  INTEGER NOT NULL DEFAULT 0,
  vram_total INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (worker_id, res, ts)
) WITHOUT ROWID;

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
