// Package sched decides which queued builds start now. It is pure: it reads
// plain values and returns a plan, and never touches the database or Docker.
package sched

import (
	"fmt"
	"sort"
)

// Worker is a machine that can run builds.
type Worker struct {
	ID     int64
	Name   string
	Cores  int
	Mem    int64
	GPU    bool
	Online bool
}

// Running is a build that already holds resources.
type Running struct {
	JobID    int64
	WorkerID int64
	CPUs     []int
	Mem      int64
	Alone    bool
}

// Queued is a build waiting to start, in queue order.
type Queued struct {
	JobID    int64
	WorkerID int64 // 0 until the workspace is tied to a worker
	CPUs     int
	Mem      int64 // 0 means unknown: the build must run alone to be measured
	Alone    bool
	GPU      bool
	Skipped  int
}

// Start is a decision to run a build.
type Start struct {
	JobID    int64
	WorkerID int64
	CPUs     []int
	Mem      int64 // 0 means no limit (the build has the machine to itself)
	Alone    bool
}

// Plan is the result of one scheduling pass.
type Plan struct {
	Starts  []Start
	Waits   map[int64]string // job id to the reason it is still waiting
	Skipped []int64          // jobs that a later job started ahead of
}

type slot struct {
	w       Worker
	free    []int
	freeMem int64
	busy    int   // builds running or just started
	alone   bool  // a build has the machine to itself
	blocked int64 // job id that later jobs may no longer pass, or 0
}

// Make returns the plan for the given state. starveLimit is how many times a
// job may be passed by later jobs before everything behind it has to wait.
func Make(workers []Worker, running []Running, queue []Queued, starveLimit int) Plan {
	slots := map[int64]*slot{}
	order := []*slot{}
	for _, w := range workers {
		s := &slot{w: w, freeMem: w.Mem}
		for i := range w.Cores {
			s.free = append(s.free, i)
		}
		slots[w.ID] = s
		order = append(order, s)
	}
	for _, r := range running {
		s, ok := slots[r.WorkerID]
		if !ok {
			continue
		}
		s.free = without(s.free, r.CPUs)
		s.freeMem -= r.Mem
		s.busy++
		s.alone = s.alone || r.Alone
	}

	plan := Plan{Waits: map[int64]string{}}
	waiting := map[int64][]int64{} // worker id to jobs waiting on it, for skip counting
	for _, q := range queue {
		s := pick(q, slots, order)
		if s == nil {
			plan.Waits[q.JobID] = noWorkerReason(q, len(workers))
			continue
		}
		start, reason := try(q, s)
		if reason != "" {
			plan.Waits[q.JobID] = reason
			waiting[s.w.ID] = append(waiting[s.w.ID], q.JobID)
			if q.Skipped >= starveLimit && s.blocked == 0 && s.w.Online {
				s.blocked = q.JobID
			}
			continue
		}
		plan.Starts = append(plan.Starts, start)
		plan.Skipped = append(plan.Skipped, waiting[s.w.ID]...)
		s.free = without(s.free, start.CPUs)
		s.freeMem -= start.Mem
		s.busy++
		s.alone = s.alone || start.Alone
	}
	plan.Skipped = unique(plan.Skipped)
	return plan
}

// pick chooses the worker for a job: its own if it has one, else the online
// worker with the most free cores that can run it.
func pick(q Queued, slots map[int64]*slot, order []*slot) *slot {
	if q.WorkerID != 0 {
		return slots[q.WorkerID]
	}
	var best *slot
	for _, s := range order {
		if !s.w.Online || (q.GPU && !s.w.GPU) {
			continue
		}
		if best == nil || score(s) > score(best) {
			best = s
		}
	}
	return best
}

func score(s *slot) int {
	if s.alone || s.blocked != 0 {
		return -1
	}
	return len(s.free)
}

func noWorkerReason(q Queued, workers int) string {
	switch {
	case workers == 0:
		return "No workers are registered"
	case q.GPU:
		return "No online worker has a GPU"
	default:
		return "No worker is online"
	}
}

// try returns the start for q on s, or the reason it cannot start yet.
func try(q Queued, s *slot) (Start, string) {
	if !s.w.Online {
		return Start{}, fmt.Sprintf("Worker %s is offline", s.w.Name)
	}
	if q.GPU && !s.w.GPU {
		return Start{}, fmt.Sprintf("Worker %s has no GPU", s.w.Name)
	}
	if s.blocked != 0 {
		return Start{}, fmt.Sprintf("Behind #%d, which has been passed too often", s.blocked)
	}
	if s.alone {
		return Start{}, fmt.Sprintf("A build has %s to itself", s.w.Name)
	}
	cpus := min(max(q.CPUs, 1), s.w.Cores)
	if q.Alone || q.Mem == 0 || q.Mem > s.w.Mem {
		if s.busy > 0 {
			if q.Mem == 0 {
				return Start{}, "First build runs alone so its memory can be measured"
			}
			return Start{}, "Runs alone after running out of memory"
		}
		return Start{JobID: q.JobID, WorkerID: s.w.ID, CPUs: take(s.free, cpus), Alone: true}, ""
	}
	if len(s.free) < cpus {
		return Start{}, fmt.Sprintf("Needs %d cores, %d free on %s", cpus, len(s.free), s.w.Name)
	}
	if s.freeMem < q.Mem {
		return Start{}, fmt.Sprintf("Needs %s of memory, %s free on %s", gb(q.Mem), gb(max(s.freeMem, 0)), s.w.Name)
	}
	return Start{JobID: q.JobID, WorkerID: s.w.ID, CPUs: take(s.free, cpus), Mem: q.Mem}, ""
}

func gb(b int64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

func take(free []int, n int) []int {
	out := make([]int, n)
	copy(out, free[:n])
	return out
}

func without(all, drop []int) []int {
	gone := map[int]bool{}
	for _, d := range drop {
		gone[d] = true
	}
	out := make([]int, 0, len(all))
	for _, a := range all {
		if !gone[a] {
			out = append(out, a)
		}
	}
	return out
}

func unique(ids []int64) []int64 {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := ids[:0]
	for i, id := range ids {
		if i == 0 || id != ids[i-1] {
			out = append(out, id)
		}
	}
	return out
}
