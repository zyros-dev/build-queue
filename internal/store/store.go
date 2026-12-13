// Package store is the only place that talks to SQLite.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Job statuses.
const (
	Queued    = "queued"
	Running   = "running"
	Passed    = "passed"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// Store wraps the database handle.
type Store struct{ db *sql.DB }

// Now is the clock; tests may replace it.
var Now = func() int64 { return time.Now().Unix() }

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	for i, name := range names {
		if i < version {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec("PRAGMA user_version = " + strconv.Itoa(i+1)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ---------- users ----------

// User is a person or agent that may submit builds.
type User struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Admin      bool   `json:"admin"`
	TokenHint  string `json:"token_hint"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

// HashToken returns the stored form of a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "bq_" + hex.EncodeToString(buf), nil
}

func hint(token string) string { return token[:7] + "…" + token[len(token)-4:] }

const userCols = "id, name, admin, token_hint, created_at, last_used_at"

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Name, &u.Admin, &u.TokenHint, &u.CreatedAt, &u.LastUsedAt)
	return u, notFound(err)
}

// CreateUser adds a user and returns the one-time plain token.
func (s *Store) CreateUser(name string, admin bool) (User, string, error) {
	token, err := newToken()
	if err != nil {
		return User{}, "", err
	}
	res, err := s.db.Exec("INSERT INTO users(name, admin, token_hash, token_hint, created_at) VALUES(?,?,?,?,?)",
		name, b2i(admin), HashToken(token), hint(token), Now())
	if err != nil {
		return User{}, "", err
	}
	id, _ := res.LastInsertId()
	u, err := s.GetUser(id)
	return u, token, err
}

// ResetToken replaces a user's token and returns the new one.
func (s *Store) ResetToken(id int64) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec("UPDATE users SET token_hash=?, token_hint=? WHERE id=?", HashToken(token), hint(token), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

// GetUser returns one user.
func (s *Store) GetUser(id int64) (User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE id=?", id))
}

// UserByToken finds the user owning a plain token and marks it used.
func (s *Store) UserByToken(token string) (User, error) {
	u, err := scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE token_hash=?", HashToken(token)))
	if err != nil {
		return u, err
	}
	_, _ = s.db.Exec("UPDATE users SET last_used_at=? WHERE id=?", Now(), u.ID)
	return u, nil
}

// FirstAdmin returns the oldest admin user.
func (s *Store) FirstAdmin() (User, error) {
	return scanUser(s.db.QueryRow("SELECT " + userCols + " FROM users WHERE admin=1 ORDER BY id LIMIT 1"))
}

// ListUsers returns all users.
func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query("SELECT " + userCols + " FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUser removes a user that owns no workspaces or jobs.
func (s *Store) DeleteUser(id int64) error {
	_, err := s.db.Exec("DELETE FROM users WHERE id=?", id)
	return err
}

// ---------- workers ----------

// Worker is a machine whose Docker runs builds.
type Worker struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Address         string `json:"address"`
	Cores           int    `json:"cores"`
	MemBytes        int64  `json:"mem_bytes"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	GPU             bool   `json:"gpu"`
	DiskBudgetBytes int64  `json:"disk_budget_bytes"`
	Online          bool   `json:"online"`
	LastError       string `json:"last_error"`
	CreatedAt       int64  `json:"created_at"`
}

const workerCols = "id, name, address, cores, mem_bytes, os, arch, gpu, disk_budget_bytes, online, last_error, created_at"

func scanWorker(row interface{ Scan(...any) error }) (Worker, error) {
	var w Worker
	err := row.Scan(&w.ID, &w.Name, &w.Address, &w.Cores, &w.MemBytes, &w.OS, &w.Arch, &w.GPU, &w.DiskBudgetBytes, &w.Online, &w.LastError, &w.CreatedAt)
	return w, notFound(err)
}

// AddWorker registers a worker.
func (s *Store) AddWorker(name, address string, gpu bool, diskBudget int64) (Worker, error) {
	res, err := s.db.Exec("INSERT INTO workers(name, address, gpu, disk_budget_bytes, created_at) VALUES(?,?,?,?,?)",
		name, address, b2i(gpu), diskBudget, Now())
	if err != nil {
		return Worker{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetWorker(id)
}

// GetWorker returns one worker.
func (s *Store) GetWorker(id int64) (Worker, error) {
	return scanWorker(s.db.QueryRow("SELECT "+workerCols+" FROM workers WHERE id=?", id))
}

// ListWorkers returns all workers.
func (s *Store) ListWorkers() ([]Worker, error) {
	rows, err := s.db.Query("SELECT " + workerCols + " FROM workers ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Worker{}
	for rows.Next() {
		w, err := scanWorker(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// SetWorkerInfo records what the worker's Docker reported.
func (s *Store) SetWorkerInfo(id int64, cores int, mem int64, os, arch string) error {
	_, err := s.db.Exec("UPDATE workers SET cores=?, mem_bytes=?, os=?, arch=?, online=1, last_error='' WHERE id=?", cores, mem, os, arch, id)
	return err
}

// SetWorkerOffline marks a worker unreachable.
func (s *Store) SetWorkerOffline(id int64, reason string) error {
	_, err := s.db.Exec("UPDATE workers SET online=0, last_error=? WHERE id=?", reason, id)
	return err
}

// UpdateWorker changes the editable fields.
func (s *Store) UpdateWorker(id int64, gpu bool, diskBudget int64) error {
	_, err := s.db.Exec("UPDATE workers SET gpu=?, disk_budget_bytes=? WHERE id=?", b2i(gpu), diskBudget, id)
	return err
}

// DeleteWorker removes a worker; its workspaces lose their cache.
func (s *Store) DeleteWorker(id int64) error {
	if _, err := s.db.Exec("UPDATE workspaces SET manifest='{}', snapshot='' WHERE worker_id=?", id); err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM samples WHERE worker_id=?", id); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM workers WHERE id=?", id)
	return err
}

// ---------- workspaces ----------

// Config is the part of a workspace that comes from the project's .bq.json.
type Config struct {
	Image     string   `json:"image"`
	Run       string   `json:"run"`
	CPUs      int      `json:"cpus"`
	GPU       bool     `json:"gpu"`
	Cache     []string `json:"cache"`
	Artifacts []string `json:"artifacts"`
}

// Workspace is one project's warm folder on a worker.
type Workspace struct {
	ID           int64             `json:"id"`
	Name         string            `json:"name"`
	OwnerID      int64             `json:"owner_id"`
	Owner        string            `json:"owner"`
	WorkerID     int64             `json:"worker_id"`
	Worker       string            `json:"worker"`
	Config       Config            `json:"config"`
	Manifest     map[string]string `json:"-"`
	Snapshot     string            `json:"snapshot"`
	PeakMemBytes int64             `json:"peak_mem_bytes"`
	Builds       int               `json:"builds"`
	LastUsedAt   int64             `json:"last_used_at"`
	CreatedAt    int64             `json:"created_at"`
}

const wsSelect = `SELECT w.id, w.name, w.owner_id, COALESCE(u.name,''), COALESCE(w.worker_id,0), COALESCE(k.name,''),
 w.image, w.run, w.cpus, w.gpu, w.cache_paths, w.artifact_paths, w.manifest, w.snapshot, w.peak_mem_bytes, w.builds, w.last_used_at, w.created_at
 FROM workspaces w LEFT JOIN users u ON u.id=w.owner_id LEFT JOIN workers k ON k.id=w.worker_id `

func scanWorkspace(row interface{ Scan(...any) error }) (Workspace, error) {
	var w Workspace
	var cache, arts, manifest string
	err := row.Scan(&w.ID, &w.Name, &w.OwnerID, &w.Owner, &w.WorkerID, &w.Worker, &w.Config.Image, &w.Config.Run, &w.Config.CPUs, &w.Config.GPU,
		&cache, &arts, &manifest, &w.Snapshot, &w.PeakMemBytes, &w.Builds, &w.LastUsedAt, &w.CreatedAt)
	if err != nil {
		return w, notFound(err)
	}
	_ = json.Unmarshal([]byte(cache), &w.Config.Cache)
	_ = json.Unmarshal([]byte(arts), &w.Config.Artifacts)
	_ = json.Unmarshal([]byte(manifest), &w.Manifest)
	if w.Manifest == nil {
		w.Manifest = map[string]string{}
	}
	if w.Config.Cache == nil {
		w.Config.Cache = []string{}
	}
	if w.Config.Artifacts == nil {
		w.Config.Artifacts = []string{}
	}
	return w, nil
}

// UpsertWorkspace creates the workspace or updates its config.
func (s *Store) UpsertWorkspace(name string, ownerID int64, c Config) (Workspace, error) {
	_, err := s.db.Exec(`INSERT INTO workspaces(name, owner_id, image, run, cpus, gpu, cache_paths, artifact_paths, created_at)
 VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(name) DO UPDATE SET image=excluded.image, run=excluded.run, cpus=excluded.cpus, gpu=excluded.gpu,
 cache_paths=excluded.cache_paths, artifact_paths=excluded.artifact_paths`,
		name, ownerID, c.Image, c.Run, c.CPUs, b2i(c.GPU), toJSON(c.Cache), toJSON(c.Artifacts), Now())
	if err != nil {
		return Workspace{}, err
	}
	return s.WorkspaceByName(name)
}

// WorkspaceByName finds a workspace by its unique name.
func (s *Store) WorkspaceByName(name string) (Workspace, error) {
	return scanWorkspace(s.db.QueryRow(wsSelect+"WHERE w.name=?", name))
}

// GetWorkspace returns one workspace.
func (s *Store) GetWorkspace(id int64) (Workspace, error) {
	return scanWorkspace(s.db.QueryRow(wsSelect+"WHERE w.id=?", id))
}

// ListWorkspaces returns all workspaces, most recently used first.
func (s *Store) ListWorkspaces() ([]Workspace, error) {
	rows, err := s.db.Query(wsSelect + "ORDER BY w.last_used_at DESC, w.id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Workspace{}
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// PinWorkspace ties a workspace to a worker and forgets what was synced before.
func (s *Store) PinWorkspace(id, workerID int64) error {
	_, err := s.db.Exec("UPDATE workspaces SET worker_id=?, manifest='{}', snapshot='' WHERE id=?", workerID, id)
	return err
}

// SetApplied records the file list now present on the worker.
func (s *Store) SetApplied(id int64, manifest map[string]string, snapshot string) error {
	_, err := s.db.Exec("UPDATE workspaces SET manifest=?, snapshot=?, last_used_at=? WHERE id=?", toJSON(manifest), snapshot, Now(), id)
	return err
}

// WorkspaceBuilt records a finished build and the memory peak to reserve next time.
func (s *Store) WorkspaceBuilt(id, peak int64) error {
	_, err := s.db.Exec("UPDATE workspaces SET builds=builds+1, peak_mem_bytes=CASE WHEN ?>0 THEN ? ELSE peak_mem_bytes END, last_used_at=? WHERE id=?",
		peak, peak, Now(), id)
	return err
}

// ResetWorkspace forgets the cache state (used after its volumes are deleted).
func (s *Store) ResetWorkspace(id int64) error {
	_, err := s.db.Exec("UPDATE workspaces SET manifest='{}', snapshot='', worker_id=NULL WHERE id=?", id)
	return err
}

// DeleteWorkspace removes a workspace and its job history.
func (s *Store) DeleteWorkspace(id int64) error {
	_, err := s.db.Exec("DELETE FROM workspaces WHERE id=?", id)
	return err
}

// ---------- jobs ----------

// Job is one build.
type Job struct {
	ID           int64  `json:"id"`
	WorkspaceID  int64  `json:"workspace_id"`
	Workspace    string `json:"workspace"`
	UserID       int64  `json:"user_id"`
	User         string `json:"user"`
	Status       string `json:"status"`
	Snapshot     string `json:"snapshot"`
	WorkerID     int64  `json:"worker_id"`
	Worker       string `json:"worker"`
	CPUs         int    `json:"cpus"`
	CPUSet       []int  `json:"cpuset"`
	MemBytes     int64  `json:"mem_bytes"`
	Alone        bool   `json:"alone"`
	Retry        int    `json:"retry"`
	Skipped      int    `json:"skipped"`
	ExitCode     int    `json:"exit_code"`
	OOM          bool   `json:"oom"`
	PeakMemBytes int64  `json:"peak_mem_bytes"`
	WaitReason   string `json:"wait_reason"`
	Error        string `json:"error"`
	CreatedAt    int64  `json:"created_at"`
	StartedAt    int64  `json:"started_at"`
	FinishedAt   int64  `json:"finished_at"`
}

// Done reports whether the job has reached a final status.
func (j Job) Done() bool { return j.Status == Passed || j.Status == Failed || j.Status == Cancelled }

const jobSelect = `SELECT j.id, j.workspace_id, COALESCE(w.name,''), j.user_id, COALESCE(u.name,''), j.status, j.snapshot,
 COALESCE(j.worker_id,0), COALESCE(k.name,''), j.cpus, j.cpuset, j.mem_bytes, j.alone, j.retry, j.skipped, j.exit_code, j.oom,
 j.peak_mem_bytes, j.wait_reason, j.error, j.created_at, j.started_at, j.finished_at
 FROM jobs j LEFT JOIN workspaces w ON w.id=j.workspace_id LEFT JOIN users u ON u.id=j.user_id LEFT JOIN workers k ON k.id=j.worker_id `

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var j Job
	var cpuset string
	err := row.Scan(&j.ID, &j.WorkspaceID, &j.Workspace, &j.UserID, &j.User, &j.Status, &j.Snapshot, &j.WorkerID, &j.Worker, &j.CPUs, &cpuset,
		&j.MemBytes, &j.Alone, &j.Retry, &j.Skipped, &j.ExitCode, &j.OOM, &j.PeakMemBytes, &j.WaitReason, &j.Error, &j.CreatedAt, &j.StartedAt, &j.FinishedAt)
	if err != nil {
		return j, notFound(err)
	}
	_ = json.Unmarshal([]byte(cpuset), &j.CPUSet)
	if j.CPUSet == nil {
		j.CPUSet = []int{}
	}
	return j, nil
}

func (s *Store) queryJobs(where string, args ...any) ([]Job, error) {
	rows, err := s.db.Query(jobSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// CreateJob queues a build.
func (s *Store) CreateJob(workspaceID, userID int64, snapshot string, cpus int) (Job, error) {
	res, err := s.db.Exec("INSERT INTO jobs(workspace_id, user_id, status, snapshot, cpus, created_at) VALUES(?,?,?,?,?,?)",
		workspaceID, userID, Queued, snapshot, cpus, Now())
	if err != nil {
		return Job{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetJob(id)
}

// GetJob returns one job.
func (s *Store) GetJob(id int64) (Job, error) {
	return scanJob(s.db.QueryRow(jobSelect+"WHERE j.id=?", id))
}

// JobsByStatus returns jobs in a status, oldest first.
func (s *Store) JobsByStatus(status string) ([]Job, error) {
	return s.queryJobs("WHERE j.status=? ORDER BY j.id", status)
}

// ActiveJobs returns the queued and running jobs of a workspace.
func (s *Store) ActiveJobs(workspaceID int64) ([]Job, error) {
	return s.queryJobs("WHERE j.workspace_id=? AND j.status IN ('queued','running') ORDER BY j.id", workspaceID)
}

// History returns finished jobs, newest first.
func (s *Store) History(limit int, workspace string) ([]Job, error) {
	if workspace != "" {
		return s.queryJobs("WHERE j.status IN ('passed','failed','cancelled') AND w.name=? ORDER BY j.finished_at DESC, j.id DESC LIMIT ?", workspace, limit)
	}
	return s.queryJobs("WHERE j.status IN ('passed','failed','cancelled') ORDER BY j.finished_at DESC, j.id DESC LIMIT ?", limit)
}

// StartJob marks a queued job as running with its reserved resources.
func (s *Store) StartJob(id, workerID int64, cpuset []int, mem int64, alone bool) error {
	_, err := s.db.Exec("UPDATE jobs SET status='running', worker_id=?, cpuset=?, mem_bytes=?, alone=?, wait_reason='', started_at=? WHERE id=? AND status='queued'",
		workerID, toJSON(cpuset), mem, b2i(alone), Now(), id)
	return err
}

// SetWait records why a queued job is waiting.
func (s *Store) SetWait(id int64, reason string) error {
	_, err := s.db.Exec("UPDATE jobs SET wait_reason=? WHERE id=? AND status='queued' AND wait_reason<>?", reason, id, reason)
	return err
}

// AddSkipped counts one more time that a later job started ahead of these.
func (s *Store) AddSkipped(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i] = "?"
		args[i] = id
	}
	_, err := s.db.Exec("UPDATE jobs SET skipped=skipped+1 WHERE id IN ("+strings.Join(marks, ",")+")", args...) // #nosec G202 -- only "?" marks are joined in
	return err
}

// SetPeak records the highest memory use seen so far.
func (s *Store) SetPeak(id, peak int64) error {
	_, err := s.db.Exec("UPDATE jobs SET peak_mem_bytes=MAX(peak_mem_bytes, ?) WHERE id=?", peak, id)
	return err
}

// FinishJob moves a job to a final status.
func (s *Store) FinishJob(id int64, status string, exit int, oom bool, msg string) error {
	_, err := s.db.Exec("UPDATE jobs SET status=?, exit_code=?, oom=?, error=?, wait_reason='', finished_at=? WHERE id=? AND status IN ('queued','running')",
		status, exit, b2i(oom), msg, Now(), id)
	return err
}

// Requeue puts a job back in the queue; alone makes it run with the machine to itself.
func (s *Store) Requeue(id int64, alone bool, retry int) error {
	_, err := s.db.Exec("UPDATE jobs SET status='queued', alone=?, retry=?, cpuset='[]', mem_bytes=0, started_at=0, wait_reason='' WHERE id=?",
		b2i(alone), retry, id)
	return err
}

// RequeueRunning puts jobs left running by a stopped server back in the queue.
func (s *Store) RequeueRunning() error {
	_, err := s.db.Exec("UPDATE jobs SET status='queued', cpuset='[]', mem_bytes=0, started_at=0 WHERE status='running'")
	return err
}

// ---------- samples ----------

// Sample is one reading of a worker's use.
type Sample struct {
	TS        int64   `json:"ts"`
	CoresUsed float64 `json:"cores"`
	CoresMax  float64 `json:"cores_max"`
	MemUsed   int64   `json:"mem"`
	MemMax    int64   `json:"mem_max"`
	DiskUsed  int64   `json:"disk"`
	DiskTotal int64   `json:"disk_total"`
	GPUUtil   float64 `json:"gpu"`
	VRAMUsed  int64   `json:"vram"`
	VRAMTotal int64   `json:"vram_total"`
}

// RawRes and RollRes are the two stored sample widths in seconds.
const (
	RawRes  = 2
	RollRes = 60
)

// AddSample stores a raw sample.
func (s *Store) AddSample(workerID int64, m Sample) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO samples(worker_id,res,ts,cores_used,cores_max,mem_used,mem_max,disk_used,disk_total,gpu_util,vram_used,vram_total)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, workerID, RawRes, m.TS, m.CoresUsed, m.CoresUsed, m.MemUsed, m.MemUsed, m.DiskUsed, m.DiskTotal, m.GPUUtil, m.VRAMUsed, m.VRAMTotal)
	return err
}

// Rollup folds raw samples into one-minute rows and drops what is past its keep time.
func (s *Store) Rollup(now, keepRaw, keepRoll int64) error {
	minute := now / RollRes * RollRes
	_, err := s.db.Exec(`INSERT OR REPLACE INTO samples(worker_id,res,ts,cores_used,cores_max,mem_used,mem_max,disk_used,disk_total,gpu_util,vram_used,vram_total)
 SELECT worker_id, ?, ts/?*?, AVG(cores_used), MAX(cores_max), CAST(AVG(mem_used) AS INTEGER), MAX(mem_max), MAX(disk_used), MAX(disk_total),
 AVG(gpu_util), MAX(vram_used), MAX(vram_total)
 FROM samples WHERE res=? AND ts>=? AND ts<? GROUP BY worker_id, ts/?`,
		RollRes, RollRes, RollRes, RawRes, minute-5*RollRes, minute, RollRes)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec("DELETE FROM samples WHERE res=? AND ts<?", RawRes, now-keepRaw); err != nil {
		return err
	}
	_, err = s.db.Exec("DELETE FROM samples WHERE res=? AND ts<?", RollRes, now-keepRoll)
	return err
}

// Series returns at most points buckets between from and to, and the bucket width used.
func (s *Store) Series(workerID, from, to int64, points int, rawWindow int64) ([]Sample, int64, error) {
	res := int64(RollRes)
	if to-from <= rawWindow {
		res = RawRes
	}
	bucket := (to - from) / int64(points)
	if bucket < res {
		bucket = res
	}
	bucket = bucket / res * res
	rows, err := s.db.Query(`SELECT ts/?*?, AVG(cores_used), MAX(cores_max), CAST(AVG(mem_used) AS INTEGER), MAX(mem_max), MAX(disk_used), MAX(disk_total),
 AVG(gpu_util), MAX(vram_used), MAX(vram_total)
 FROM samples WHERE worker_id=? AND res=? AND ts>=? AND ts<=? GROUP BY ts/? ORDER BY 1`,
		bucket, bucket, workerID, res, from, to, bucket)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Sample{}
	for rows.Next() {
		var m Sample
		if err := rows.Scan(&m.TS, &m.CoresUsed, &m.CoresMax, &m.MemUsed, &m.MemMax, &m.DiskUsed, &m.DiskTotal, &m.GPUUtil, &m.VRAMUsed, &m.VRAMTotal); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, bucket, rows.Err()
}

// ---------- settings ----------

// Settings are the server-wide rules.
type Settings struct {
	MemoryMarginPct int    `json:"memory_margin_pct"`
	StarveLimit     int    `json:"starve_limit"`
	CacheExpiryDays int    `json:"cache_expiry_days"`
	DefaultCPUs     int    `json:"default_cpus"`
	PublicURL       string `json:"public_url"`
}

// DefaultSettings are used until an admin changes them.
var DefaultSettings = Settings{MemoryMarginPct: 25, StarveLimit: 3, CacheExpiryDays: 14, DefaultCPUs: 2}

// GetSettings returns the saved settings over the defaults.
func (s *Store) GetSettings() (Settings, error) {
	out := DefaultSettings
	var raw string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key='settings'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal([]byte(raw), &out)
	return out, err
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(v Settings) error {
	_, err := s.db.Exec("INSERT INTO settings(key,value) VALUES('settings',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", toJSON(v))
	return err
}

// Instance returns this database's short random id, creating it on first use.
// It keeps one server's containers and volumes apart from another's.
func (s *Store) Instance() (string, error) {
	var id string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key='instance'").Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	id = hex.EncodeToString(buf)
	_, err = s.db.Exec("INSERT INTO settings(key,value) VALUES('instance',?)", id)
	return id, err
}
