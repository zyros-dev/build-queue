package sched

import (
	"strings"
	"testing"
)

const gig = int64(1) << 30

func worker(id int64, cores int, memGB int64) Worker {
	return Worker{ID: id, Name: "w", Cores: cores, Mem: memGB * gig, Online: true}
}

func TestFirstBuildRunsAlone(t *testing.T) {
	p := Make([]Worker{worker(1, 8, 16)}, nil, []Queued{{JobID: 1, CPUs: 4}, {JobID: 2, CPUs: 2, Mem: gig}}, 3)
	if len(p.Starts) != 1 || !p.Starts[0].Alone || p.Starts[0].JobID != 1 || p.Starts[0].Mem != 0 {
		t.Fatalf("want job 1 alone, got %+v", p.Starts)
	}
	if !strings.Contains(p.Waits[2], "to itself") {
		t.Fatalf("job 2 should wait for the lone build, got %q", p.Waits[2])
	}
}

func TestUnmeasuredBuildWaitsForEmptyMachine(t *testing.T) {
	running := []Running{{JobID: 9, WorkerID: 1, CPUs: []int{0, 1}, Mem: gig}}
	p := Make([]Worker{worker(1, 8, 16)}, running, []Queued{{JobID: 1, WorkerID: 1, CPUs: 2}}, 3)
	if len(p.Starts) != 0 || !strings.Contains(p.Waits[1], "First build runs alone") {
		t.Fatalf("got starts %+v waits %v", p.Starts, p.Waits)
	}
}

func TestPacksByCoresAndMemory(t *testing.T) {
	q := []Queued{
		{JobID: 1, WorkerID: 1, CPUs: 4, Mem: 4 * gig},
		{JobID: 2, WorkerID: 1, CPUs: 4, Mem: 4 * gig},
		{JobID: 3, WorkerID: 1, CPUs: 2, Mem: gig},
	}
	p := Make([]Worker{worker(1, 8, 16)}, nil, q, 3)
	if len(p.Starts) != 2 {
		t.Fatalf("want two starts, got %+v", p.Starts)
	}
	seen := map[int]bool{}
	for _, s := range p.Starts {
		for _, c := range s.CPUs {
			if seen[c] {
				t.Fatalf("core %d given to two builds", c)
			}
			seen[c] = true
		}
	}
	if !strings.Contains(p.Waits[3], "Needs 2 cores, 0 free") {
		t.Fatalf("job 3 reason: %q", p.Waits[3])
	}
}

func TestMemoryLimitsPacking(t *testing.T) {
	q := []Queued{{JobID: 1, WorkerID: 1, CPUs: 1, Mem: 10 * gig}, {JobID: 2, WorkerID: 1, CPUs: 1, Mem: 10 * gig}}
	p := Make([]Worker{worker(1, 8, 16)}, nil, q, 3)
	if len(p.Starts) != 1 || !strings.Contains(p.Waits[2], "of memory") {
		t.Fatalf("got starts %+v waits %v", p.Starts, p.Waits)
	}
}

func TestSkipAheadAndStarvationLimit(t *testing.T) {
	running := []Running{{JobID: 9, WorkerID: 1, CPUs: []int{0, 1, 2, 3, 4, 5}, Mem: gig}}
	big := Queued{JobID: 1, WorkerID: 1, CPUs: 4, Mem: gig}
	small := Queued{JobID: 2, WorkerID: 1, CPUs: 2, Mem: gig}

	p := Make([]Worker{worker(1, 8, 16)}, running, []Queued{big, small}, 3)
	if len(p.Starts) != 1 || p.Starts[0].JobID != 2 {
		t.Fatalf("small job should pass the big one, got %+v", p.Starts)
	}
	if len(p.Skipped) != 1 || p.Skipped[0] != 1 {
		t.Fatalf("job 1 should be counted as passed, got %v", p.Skipped)
	}

	big.Skipped = 3
	p = Make([]Worker{worker(1, 8, 16)}, running, []Queued{big, small}, 3)
	if len(p.Starts) != 0 || !strings.Contains(p.Waits[2], "Behind #1") {
		t.Fatalf("after the limit nothing may pass: starts %+v waits %v", p.Starts, p.Waits)
	}
}

func TestPicksWorkerWithMostFreeCoresAndGPU(t *testing.T) {
	a, b := worker(1, 8, 16), worker(2, 32, 64)
	g := worker(3, 4, 16)
	g.GPU = true
	p := Make([]Worker{a, b, g}, nil, []Queued{{JobID: 1, CPUs: 4, Mem: gig}, {JobID: 2, CPUs: 2, Mem: gig, GPU: true}}, 3)
	if p.Starts[0].WorkerID != 2 || p.Starts[1].WorkerID != 3 {
		t.Fatalf("got %+v", p.Starts)
	}
}

func TestOfflineAndMissingWorkers(t *testing.T) {
	off := worker(1, 8, 16)
	off.Online = false
	p := Make([]Worker{off}, nil, []Queued{{JobID: 1, WorkerID: 1, CPUs: 1, Mem: gig}, {JobID: 2, CPUs: 1, Mem: gig}}, 3)
	if len(p.Starts) != 0 || !strings.Contains(p.Waits[1], "offline") || p.Waits[2] != "No worker is online" {
		t.Fatalf("got %+v %v", p.Starts, p.Waits)
	}
	p = Make(nil, nil, []Queued{{JobID: 1, CPUs: 1}}, 3)
	if p.Waits[1] != "No workers are registered" {
		t.Fatalf("got %v", p.Waits)
	}
}

func TestRequestLargerThanMachineIsClamped(t *testing.T) {
	p := Make([]Worker{worker(1, 4, 8)}, nil, []Queued{{JobID: 1, WorkerID: 1, CPUs: 64, Mem: 100 * gig}}, 3)
	if len(p.Starts) != 1 || len(p.Starts[0].CPUs) != 4 || !p.Starts[0].Alone {
		t.Fatalf("got %+v", p.Starts)
	}
}
