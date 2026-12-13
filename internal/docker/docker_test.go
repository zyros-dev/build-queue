package docker

import (
	"strings"
	"testing"
)

func TestArgs(t *testing.T) {
	got := strings.Join(Args(Spec{Name: "bq-job-7", Image: "alpine:3", Script: "make", CPUs: []int{2, 3}, Mem: 1 << 30, GPU: true,
		Mounts: map[string]string{"bq-ws-1": "/workspace", "bq-cache-1-0": "/root/.cache"}, Env: map[string]string{"B": "2", "A": "1"}}), " ")
	for _, want := range []string{"--name bq-job-7", "--cpuset-cpus 2,3", "--memory 1073741824", "--memory-swap 1073741824", "--gpus all",
		"-v bq-cache-1-0:/root/.cache -v bq-ws-1:/workspace", "-e A=1 -e B=2", "alpine:3 sh -c"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if !strings.HasSuffix(got, " bq make") {
		t.Errorf("the script should be the last argument: %q", got)
	}
}

func TestParseStats(t *testing.T) {
	got := parseStats("bq-job-3\t512MiB / 7.6GiB\nother\t1GiB / 2GiB\nbq-job-4\t1.5GiB / 7.6GiB\n", "bq-job-")
	if len(got) != 2 || got["bq-job-3"] != 512<<20 || got["bq-job-4"] != 3<<29 {
		t.Fatalf("got %v", got)
	}
}

func TestParseDF(t *testing.T) {
	used, total := parseDF("Filesystem 1K-blocks Used Available Use% Mounted on\noverlay 1000 250 750 25% /")
	if used != 250*1024 || total != 1000*1024 {
		t.Fatalf("got %d %d", used, total)
	}
	used, total = parseDF("Filesystem 1K-blocks Used Available Use% Mounted on\n/dev/long/name\n 1000 250 750 25% /")
	if used != 250*1024 || total != 1000*1024 {
		t.Fatalf("wrapped: got %d %d", used, total)
	}
}

func TestParseSMI(t *testing.T) {
	util, used, total := parseSMI("80, 1000, 24000\n40, 3000, 24000\n")
	if util != 60 || used != 4000<<20 || total != 48000<<20 {
		t.Fatalf("got %v %d %d", util, used, total)
	}
}
