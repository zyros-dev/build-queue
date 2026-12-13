// Package engine holds the moving parts: it asks sched for a plan, runs builds
// on workers through docker, and samples each worker's use.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zyros-dev/build-queue/internal/docker"
	"github.com/zyros-dev/build-queue/internal/sched"
	"github.com/zyros-dev/build-queue/internal/snapshot"
	"github.com/zyros-dev/build-queue/internal/store"
)

type active struct {
	cancel    context.CancelFunc
	workerID  int64
	cancelled bool
}

// Engine runs the queue.
type Engine struct {
	st   *store.Store
	dir  string
	inst string // names this server's containers and volumes apart from another server's
	log  *slog.Logger
	wake chan struct{}

	mu       sync.Mutex
	running  map[int64]*active      // job id to its run
	live     map[int64]store.Sample // worker id to its latest sample
	monitors map[int64]context.CancelFunc
}

// New returns an engine storing logs, uploads and artifacts under dir.
func New(st *store.Store, dir string, log *slog.Logger) (*Engine, error) {
	for _, d := range []string{"logs", "spool", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			return nil, err
		}
	}
	inst, err := st.Instance()
	if err != nil {
		return nil, err
	}
	return &Engine{st: st, dir: dir, inst: inst, log: log, wake: make(chan struct{}, 1),
		running: map[int64]*active{}, live: map[int64]store.Sample{}, monitors: map[int64]context.CancelFunc{}}, nil
}

// LogPath is where a job's output is stored.
func (e *Engine) LogPath(id int64) string {
	return filepath.Join(e.dir, "logs", fmt.Sprintf("%d.log", id))
}

// SpoolPath is where a job's uploaded files wait until the build starts.
func (e *Engine) SpoolPath(id int64) string {
	return filepath.Join(e.dir, "spool", fmt.Sprintf("%d.tar", id))
}

// SpoolDir is the folder uploads are written to.
func (e *Engine) SpoolDir() string { return filepath.Join(e.dir, "spool") }

// ManifestPath is where a job's file list is stored.
func (e *Engine) ManifestPath(id int64) string {
	return filepath.Join(e.dir, "spool", fmt.Sprintf("%d.json", id))
}

// ArtifactPath is where a job's collected artifacts are stored.
func (e *Engine) ArtifactPath(id int64) string {
	return filepath.Join(e.dir, "artifacts", fmt.Sprintf("%d.tar", id))
}

// Kick asks for a scheduling pass soon.
func (e *Engine) Kick() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Live returns the latest sample of a worker.
func (e *Engine) Live(workerID int64) store.Sample {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.live[workerID]
}

// Run blocks until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	if err := e.st.RequeueRunning(); err != nil {
		e.log.Error("requeue", "err", err)
	}
	// Every worker starts offline; its first check clears leftover containers.
	if workers, err := e.st.ListWorkers(); err == nil {
		for _, w := range workers {
			_ = e.st.SetWorkerOffline(w.ID, "")
		}
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	upkeep := time.NewTicker(time.Minute)
	defer upkeep.Stop()
	e.syncMonitors(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		case <-tick.C:
		case <-upkeep.C:
			e.upkeep(ctx)
		}
		e.syncMonitors(ctx)
		if err := e.schedule(ctx); err != nil {
			e.log.Error("schedule", "err", err)
		}
	}
}

// Cancel stops a queued or running job.
func (e *Engine) Cancel(id int64) error {
	e.mu.Lock()
	a := e.running[id]
	if a != nil {
		a.cancelled = true
		a.cancel()
	}
	e.mu.Unlock()
	if a == nil {
		if err := e.st.FinishJob(id, store.Cancelled, 0, false, ""); err != nil {
			return err
		}
		e.cleanSpool(id)
	}
	e.Kick()
	return nil
}

func (e *Engine) cleanSpool(id int64) {
	_ = os.Remove(e.SpoolPath(id))
	_ = os.Remove(e.ManifestPath(id))
}

func (e *Engine) schedule(ctx context.Context) error {
	queue, err := e.st.JobsByStatus(store.Queued)
	if err != nil || len(queue) == 0 {
		return err
	}
	workers, err := e.st.ListWorkers()
	if err != nil {
		return err
	}
	runningJobs, err := e.st.JobsByStatus(store.Running)
	if err != nil {
		return err
	}
	set, err := e.st.GetSettings()
	if err != nil {
		return err
	}

	sw := make([]sched.Worker, len(workers))
	byID := map[int64]store.Worker{}
	for i, w := range workers {
		sw[i] = sched.Worker{ID: w.ID, Name: w.Name, Cores: w.Cores, Mem: w.MemBytes, GPU: w.GPU, Online: w.Online}
		byID[w.ID] = w
	}
	sr := make([]sched.Running, len(runningJobs))
	for i, j := range runningJobs {
		sr[i] = sched.Running{JobID: j.ID, WorkerID: j.WorkerID, CPUs: j.CPUSet, Mem: j.MemBytes, Alone: j.Alone}
	}
	sq := make([]sched.Queued, 0, len(queue))
	jobs := map[int64]store.Job{}
	spaces := map[int64]store.Workspace{}
	for _, j := range queue {
		ws, err := e.st.GetWorkspace(j.WorkspaceID)
		if err != nil {
			return err
		}
		cpus := j.CPUs
		if cpus <= 0 {
			cpus = set.DefaultCPUs
		}
		mem := ws.PeakMemBytes * int64(100+set.MemoryMarginPct) / 100
		sq = append(sq, sched.Queued{JobID: j.ID, WorkerID: ws.WorkerID, CPUs: cpus, Mem: mem, Alone: j.Alone, GPU: ws.Config.GPU, Skipped: j.Skipped})
		jobs[j.ID] = j
		spaces[j.ID] = ws
	}

	plan := sched.Make(sw, sr, sq, set.StarveLimit)
	for id, reason := range plan.Waits {
		if err := e.st.SetWait(id, reason); err != nil {
			return err
		}
	}
	if err := e.st.AddSkipped(plan.Skipped); err != nil {
		return err
	}
	for _, s := range plan.Starts {
		ws := spaces[s.JobID]
		if ws.WorkerID == 0 {
			if err := e.st.PinWorkspace(ws.ID, s.WorkerID); err != nil {
				return err
			}
		}
		if err := e.st.StartJob(s.JobID, s.WorkerID, s.CPUs, s.Mem, s.Alone); err != nil {
			return err
		}
		jctx, cancel := context.WithCancel(ctx)
		e.mu.Lock()
		e.running[s.JobID] = &active{cancel: cancel, workerID: s.WorkerID}
		e.mu.Unlock()
		go e.exec(jctx, jobs[s.JobID], byID[s.WorkerID], s)
	}
	return nil
}

// jobPrefix starts the name of every build container of this server.
func (e *Engine) jobPrefix() string { return "bq-" + e.inst + "-job-" }

func (e *Engine) volume(wsID int64) string { return fmt.Sprintf("bq-%s-ws-%d", e.inst, wsID) }

func (e *Engine) cacheVolume(wsID int64, i int) string {
	return fmt.Sprintf("bq-%s-cache-%d-%d", e.inst, wsID, i)
}

// volumes lists every volume a workspace may own.
func (e *Engine) volumes(ws store.Workspace) []string {
	out := []string{e.volume(ws.ID)}
	for i := range ws.Config.Cache {
		out = append(out, e.cacheVolume(ws.ID, i))
	}
	return out
}

// mounts returns volume to container path. Relative cache paths already live
// inside the workspace volume, so only absolute ones get their own volume.
func (e *Engine) mounts(ws store.Workspace) map[string]string {
	m := map[string]string{e.volume(ws.ID): "/workspace"}
	for i, p := range ws.Config.Cache {
		if strings.HasPrefix(p, "/") {
			m[e.cacheVolume(ws.ID, i)] = p
		}
	}
	return m
}

func (e *Engine) exec(ctx context.Context, job store.Job, w store.Worker, s sched.Start) {
	bg := context.WithoutCancel(ctx)
	h := docker.New(w.Address)
	name := fmt.Sprintf("%s%d", e.jobPrefix(), job.ID)
	logf, err := os.OpenFile(e.LogPath(job.ID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		e.finish(job, store.Failed, -1, false, err.Error())
		return
	}
	defer logf.Close()
	say := func(format string, a ...any) { fmt.Fprintf(logf, "[bq] "+format+"\n", a...) }

	ws, err := e.st.GetWorkspace(job.WorkspaceID)
	if err != nil {
		e.finish(job, store.Failed, -1, false, err.Error())
		return
	}
	fail := func(step string, err error) {
		if e.wasCancelled(job.ID) || ctx.Err() != nil {
			say("cancelled")
			h.Kill(bg, name)
			e.finish(job, store.Cancelled, -1, false, "")
			return
		}
		say("%s failed: %v", step, err)
		e.finish(job, store.Failed, -1, false, step+": "+err.Error())
	}

	if s.Alone {
		say("running alone on %s with %d cores", w.Name, len(s.CPUs))
	} else {
		say("running on %s with %d cores and %d MB of memory", w.Name, len(s.CPUs), s.Mem>>20)
	}
	t0 := time.Now()
	changed, removed, err := e.sync(ctx, h, ws, job)
	if err != nil {
		fail("sync", err)
		return
	}
	say("synced %d changed and %d removed files in %s (snapshot %s)", changed, removed, time.Since(t0).Round(time.Millisecond), job.Snapshot)

	spec := docker.Spec{Name: name, Image: ws.Config.Image, Script: ws.Config.Run, CPUs: s.CPUs, Mem: s.Mem, GPU: ws.Config.GPU,
		Mounts: e.mounts(ws), Env: map[string]string{"BQ_JOB": fmt.Sprint(job.ID), "BQ_CPUS": fmt.Sprint(len(s.CPUs)), "CI": "true"}}
	t1 := time.Now()
	res, err := h.Run(ctx, spec, logf)
	if err != nil {
		fail("run", err)
		return
	}
	say("exit code %d after %s", res.ExitCode, time.Since(t1).Round(time.Millisecond))

	if res.PeakMem > 0 {
		_ = e.st.SetPeak(job.ID, res.PeakMem)
	}
	fresh, _ := e.st.GetJob(job.ID)
	// Builds too short to measure still get a small reservation, so that they
	// stop needing the machine to themselves.
	fresh.PeakMemBytes = max(fresh.PeakMemBytes, 64<<20)
	if res.OOM {
		if job.Retry == 0 && !s.Alone {
			say("ran out of memory; it will run again with the machine to itself")
			_ = e.st.WorkspaceBuilt(ws.ID, max(fresh.PeakMemBytes, s.Mem))
			e.release(job.ID)
			_ = e.st.Requeue(job.ID, true, 1)
			e.Kick()
			return
		}
		e.finish(job, store.Failed, res.ExitCode, true, "ran out of memory")
		return
	}
	if res.ExitCode == 0 && len(ws.Config.Artifacts) > 0 {
		if err := e.collect(ctx, h, ws, job.ID); err != nil {
			say("collecting artifacts failed: %v", err)
		} else {
			say("artifacts collected")
		}
	}
	_ = e.st.WorkspaceBuilt(ws.ID, fresh.PeakMemBytes)
	status := store.Passed
	if res.ExitCode != 0 {
		status = store.Failed
	}
	e.finish(job, status, res.ExitCode, false, "")
}

func (e *Engine) wasCancelled(id int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.running[id]
	return a != nil && a.cancelled
}

func (e *Engine) release(id int64) {
	e.mu.Lock()
	if a := e.running[id]; a != nil {
		a.cancel()
		delete(e.running, id)
	}
	e.mu.Unlock()
}

func (e *Engine) finish(job store.Job, status string, exit int, oom bool, msg string) {
	if err := e.st.FinishJob(job.ID, status, exit, oom, msg); err != nil {
		e.log.Error("finish job", "job", job.ID, "err", err)
	}
	e.release(job.ID)
	e.cleanSpool(job.ID)
	e.log.Info("job finished", "job", job.ID, "status", status, "exit", exit)
	e.Kick()
}

// sync makes the workspace volume match the job's manifest.
func (e *Engine) sync(ctx context.Context, h docker.Host, ws store.Workspace, job store.Job) (changed, removed int, err error) {
	raw, err := os.ReadFile(e.ManifestPath(job.ID))
	if err != nil {
		return 0, 0, err
	}
	var want snapshot.Manifest
	if err := json.Unmarshal(raw, &want); err != nil {
		return 0, 0, err
	}
	have := snapshot.Manifest(ws.Manifest)
	need := snapshot.Need(have, want)
	gone := snapshot.Gone(have, want)
	if len(need) > 0 {
		uploaded, err := tarNames(e.SpoolPath(job.ID))
		if err != nil {
			return 0, 0, err
		}
		for _, p := range need {
			if !uploaded[p] {
				return 0, 0, fmt.Errorf("the workspace changed while files were uploading (%s is missing); run the build again", p)
			}
		}
	}
	if len(have) == 0 {
		// Nothing is recorded as synced, so anything in the volumes is left
		// over from an earlier workspace or a cleared cache: start clean.
		h.RemoveVolumes(ctx, e.volumes(ws)...)
	}
	if err := h.Remove(ctx, e.volume(ws.ID), gone); err != nil {
		return 0, 0, err
	}
	if len(need) > 0 {
		f, err := os.Open(e.SpoolPath(job.ID))
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		if err := h.Extract(ctx, e.volume(ws.ID), f); err != nil {
			return 0, 0, err
		}
	}
	return len(need), len(gone), e.st.SetApplied(ws.ID, want, job.Snapshot)
}

func (e *Engine) collect(ctx context.Context, h docker.Host, ws store.Workspace, jobID int64) error {
	rel := []string{}
	for _, p := range ws.Config.Artifacts {
		if snapshot.CheckPath(p) == nil {
			rel = append(rel, p)
		}
	}
	if len(rel) == 0 {
		return nil
	}
	f, err := os.Create(e.ArtifactPath(jobID))
	if err != nil {
		return err
	}
	defer f.Close()
	return h.Archive(ctx, e.volume(ws.ID), rel, f)
}

// ---------- monitoring ----------

func (e *Engine) syncMonitors(ctx context.Context) {
	workers, err := e.st.ListWorkers()
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[int64]bool{}
	for _, w := range workers {
		seen[w.ID] = true
		if _, ok := e.monitors[w.ID]; !ok {
			mctx, cancel := context.WithCancel(ctx)
			e.monitors[w.ID] = cancel
			go e.monitor(mctx, w.ID)
		}
	}
	for id, cancel := range e.monitors {
		if !seen[id] {
			cancel()
			delete(e.monitors, id)
			delete(e.live, id)
		}
	}
}

// monitor samples one worker every two seconds and checks it is reachable.
func (e *Engine) monitor(ctx context.Context, id int64) {
	var usage docker.Usage
	var lastCheck time.Time
	for {
		w, err := e.st.GetWorker(id)
		if err != nil {
			return
		}
		h := docker.New(w.Address)
		if time.Since(lastCheck) > 30*time.Second {
			lastCheck = time.Now()
			usage = e.check(ctx, h, w, usage)
			w, _ = e.st.GetWorker(id)
		}
		if w.Online {
			e.sample(ctx, h, w, usage)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(store.RawRes * time.Second):
		}
	}
}

func (e *Engine) check(ctx context.Context, h docker.Host, w store.Worker, prev docker.Usage) docker.Usage {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	info, err := h.Info(cctx)
	if err != nil {
		if ctx.Err() == nil {
			_ = e.st.SetWorkerOffline(w.ID, err.Error())
		}
		return prev
	}
	if !w.Online {
		// Containers left behind by a server that stopped mid-build.
		for _, name := range h.ListContainers(cctx, e.jobPrefix()) {
			if !e.isRunningName(name) {
				h.Kill(cctx, name)
			}
		}
		e.Kick()
	}
	_ = e.st.SetWorkerInfo(w.ID, info.Cores, info.Mem, info.OS, info.Arch)
	if err := h.EnsureProbe(cctx, w.GPU); err != nil {
		e.log.Warn("probe", "worker", w.Name, "err", err)
		return prev
	}
	u, err := h.Usage(cctx, w.GPU)
	if err != nil {
		return prev
	}
	return u
}

func (e *Engine) isRunningName(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range e.running {
		if name == fmt.Sprintf("%s%d", e.jobPrefix(), id) {
			return true
		}
	}
	return false
}

func (e *Engine) sample(ctx context.Context, h docker.Host, w store.Worker, u docker.Usage) {
	jobs, err := e.st.JobsByStatus(store.Running)
	if err != nil {
		return
	}
	m := store.Sample{TS: time.Now().Unix() / store.RawRes * store.RawRes, DiskUsed: u.DiskUsed, DiskTotal: u.DiskTotal,
		GPUUtil: u.GPUUtil, VRAMUsed: u.VRAMUsed, VRAMTotal: u.VRAMTotal}
	mine := 0
	for _, j := range jobs {
		if j.WorkerID == w.ID {
			m.CoresUsed += float64(len(j.CPUSet))
			mine++
		}
	}
	if mine > 0 {
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		mem, err := h.Memory(sctx, e.jobPrefix())
		cancel()
		if err == nil {
			for name, used := range mem {
				m.MemUsed += used
				var id int64
				if _, err := fmt.Sscanf(name, e.jobPrefix()+"%d", &id); err == nil {
					_ = e.st.SetPeak(id, used)
				}
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	_ = e.st.AddSample(w.ID, m)
	e.mu.Lock()
	e.live[w.ID] = m
	e.mu.Unlock()
}

// upkeep rolls samples up and deletes caches that have not been used for a while.
func (e *Engine) upkeep(ctx context.Context) {
	now := time.Now().Unix()
	if err := e.st.Rollup(now, 24*3600, 14*24*3600); err != nil {
		e.log.Error("rollup", "err", err)
	}
	set, err := e.st.GetSettings()
	if err != nil || set.CacheExpiryDays <= 0 {
		return
	}
	spaces, err := e.st.ListWorkspaces()
	if err != nil {
		return
	}
	for _, ws := range spaces {
		last := max(ws.LastUsedAt, ws.CreatedAt)
		if ws.WorkerID == 0 || now-last < int64(set.CacheExpiryDays)*24*3600 {
			continue
		}
		if active, _ := e.st.ActiveJobs(ws.ID); len(active) > 0 {
			continue
		}
		if err := e.DropCache(ctx, ws); err != nil {
			e.log.Warn("cache expiry", "workspace", ws.Name, "err", err)
		}
	}
}

// DropCache deletes a workspace's volumes; its next build starts cold.
func (e *Engine) DropCache(ctx context.Context, ws store.Workspace) error {
	if ws.WorkerID != 0 {
		w, err := e.st.GetWorker(ws.WorkerID)
		if err == nil {
			cctx, cancel := context.WithTimeout(ctx, time.Minute)
			docker.New(w.Address).RemoveVolumes(cctx, e.volumes(ws)...)
			cancel()
		}
	}
	return e.st.ResetWorkspace(ws.ID)
}
