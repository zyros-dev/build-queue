// Package docker runs builds through the docker command, either on this
// machine or on another one over SSH (docker -H ssh://user@host).
package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Helper is the small image used to move files in and out of volumes.
const Helper = "alpine:3"

// Probe is the name of the long-lived container used to read disk and GPU use.
const Probe = "bq-probe"

// Host is one Docker engine. Addr is empty for the local engine, or an
// ssh://user@host address.
type Host struct{ Addr string }

// New returns the Host for a worker address.
func New(addr string) Host {
	if addr == "local" {
		addr = ""
	}
	return Host{Addr: addr}
}

func (h Host) cmd(ctx context.Context, args ...string) *exec.Cmd {
	if h.Addr != "" {
		args = append([]string{"-H", h.Addr}, args...)
	}
	return exec.CommandContext(ctx, "docker", args...) // #nosec G204 -- arguments are built here, not by a shell
}

func (h Host) out(ctx context.Context, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	c := h.cmd(ctx, args...)
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), errors.New(lastLine(msg))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// Info is what the engine reports about its machine.
type Info struct {
	Cores int
	Mem   int64
	OS    string
	Arch  string
}

// Info asks the engine for its size.
func (h Host) Info(ctx context.Context) (Info, error) {
	s, err := h.out(ctx, "info", "--format", "{{.NCPU}}\t{{.MemTotal}}\t{{.OperatingSystem}}\t{{.Architecture}}")
	if err != nil {
		return Info{}, err
	}
	f := strings.Split(s, "\t")
	if len(f) != 4 {
		return Info{}, fmt.Errorf("unexpected docker info output: %q", s)
	}
	cores, _ := strconv.Atoi(f[0])
	mem, _ := strconv.ParseInt(f[1], 10, 64)
	if cores == 0 {
		return Info{}, fmt.Errorf("docker reported no CPUs: %q", s)
	}
	return Info{Cores: cores, Mem: mem, OS: f[2], Arch: f[3]}, nil
}

// EnsureProbe starts the probe container if it is not running.
func (h Host) EnsureProbe(ctx context.Context, gpu bool) error {
	if s, err := h.out(ctx, "inspect", "--format", "{{.State.Running}}", Probe); err == nil && s == "true" {
		return nil
	}
	_, _ = h.out(ctx, "rm", "-f", Probe)
	args := []string{"run", "-d", "--name", Probe, "--restart", "unless-stopped"}
	if gpu {
		args = append(args, "--gpus", "all")
	}
	args = append(args, Helper, "sleep", "infinity")
	_, err := h.out(ctx, args...)
	return err
}

// Usage is disk and GPU use read through the probe container.
type Usage struct {
	DiskUsed, DiskTotal int64
	GPUUtil             float64
	VRAMUsed, VRAMTotal int64
}

// Usage reads disk use, and GPU use when gpu is set.
func (h Host) Usage(ctx context.Context, gpu bool) (Usage, error) {
	var u Usage
	s, err := h.out(ctx, "exec", Probe, "df", "-k", "/")
	if err != nil {
		return u, err
	}
	u.DiskUsed, u.DiskTotal = parseDF(s)
	if gpu {
		g, err := h.out(ctx, "exec", Probe, "nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total", "--format=csv,noheader,nounits")
		if err == nil {
			u.GPUUtil, u.VRAMUsed, u.VRAMTotal = parseSMI(g)
		}
	}
	return u, nil
}

// parseDF reads used and total bytes from `df -k /`.
func parseDF(s string) (used, total int64) {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	f := strings.Fields(lines[len(lines)-1])
	// The device name may sit on its own line, leaving 5 fields instead of 6.
	if len(f) >= 6 {
		f = f[1:]
	}
	if len(f) < 3 {
		return 0, 0
	}
	t, _ := strconv.ParseInt(f[0], 10, 64)
	u, _ := strconv.ParseInt(f[1], 10, 64)
	return u * 1024, t * 1024
}

// parseSMI sums the rows of nvidia-smi CSV output (one row per GPU).
func parseSMI(s string) (util float64, used, total int64) {
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 3 {
			continue
		}
		u, _ := strconv.ParseFloat(strings.TrimSpace(f[0]), 64)
		mu, _ := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		mt, _ := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
		util += u
		used += mu << 20
		total += mt << 20
		n++
	}
	if n > 0 {
		util /= float64(n)
	}
	return util, used, total
}

// Remove deletes files (paths relative to the volume root) from a volume.
func (h Host) Remove(ctx context.Context, volume string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	c := h.cmd(ctx, "run", "--rm", "-i", "-v", volume+":/ws", "-w", "/ws", Helper, "xargs", "-0", "rm", "-f", "--")
	c.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	return run(c)
}

// Extract unpacks a tar stream into a volume.
func (h Host) Extract(ctx context.Context, volume string, tar io.Reader) error {
	c := h.cmd(ctx, "run", "--rm", "-i", "-v", volume+":/ws", "-w", "/ws", Helper, "tar", "-xf", "-")
	c.Stdin = tar
	return run(c)
}

// Archive writes a tar of the given paths (relative to the volume root) to w.
// Paths that do not exist are skipped.
func (h Host) Archive(ctx context.Context, volume string, paths []string, w io.Writer) error {
	script := `set -e; for p in "$@"; do [ -e "$p" ] && echo "$p"; done > /tmp/list; tar -cf - -T /tmp/list`
	args := append([]string{"run", "--rm", "-v", volume + ":/ws:ro", "-w", "/ws", Helper, "sh", "-c", script, "sh"}, paths...)
	c := h.cmd(ctx, args...)
	var stderr bytes.Buffer
	c.Stdout, c.Stderr = w, &stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", lastLine(stderr.String()), err)
	}
	return nil
}

func run(c *exec.Cmd) error {
	var stderr bytes.Buffer
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return err
		}
		return errors.New(lastLine(msg))
	}
	return nil
}

// Spec describes one build container.
type Spec struct {
	Name   string
	Image  string
	Script string
	CPUs   []int
	Mem    int64 // 0 for no limit
	GPU    bool
	Mounts map[string]string // volume name to container path
	Env    map[string]string
}

// Result is how a build container ended.
type Result struct {
	ExitCode int
	OOM      bool
	PeakMem  int64 // 0 when the kernel does not report it
}

// Args returns the docker arguments for a spec. It is pure, for testing.
func Args(s Spec) []string {
	args := []string{"run", "--name", s.Name, "--init", "-w", "/workspace"}
	if len(s.CPUs) > 0 {
		ids := make([]string, len(s.CPUs))
		for i, c := range s.CPUs {
			ids[i] = strconv.Itoa(c)
		}
		args = append(args, "--cpuset-cpus", strings.Join(ids, ","))
	}
	if s.Mem > 0 {
		m := strconv.FormatInt(s.Mem, 10)
		args = append(args, "--memory", m, "--memory-swap", m)
	}
	if s.GPU {
		args = append(args, "--gpus", "all")
	}
	for _, k := range sortedKeys(s.Mounts) {
		args = append(args, "-v", k+":"+s.Mounts[k])
	}
	for _, k := range sortedKeys(s.Env) {
		args = append(args, "-e", k+"="+s.Env[k])
	}
	return append(args, s.Image, "sh", "-c", wrapper, "bq", s.Script)
}

// peakFile is where the wrapper leaves the build's peak memory use.
const peakFile = "/tmp/.bq-peak"

// wrapper runs the build script, then records the container's peak memory use
// (from the kernel's own counter) and passes on the script's exit code.
const wrapper = `sh -c "$1"; c=$?; cat /sys/fs/cgroup/memory.peak > ` + peakFile + ` 2>/dev/null; exit $c`

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// insertion sort keeps this dependency-free and the maps are tiny
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// Run runs a build to completion, copying its output to log.
func (h Host) Run(ctx context.Context, s Spec, log io.Writer) (Result, error) {
	_, _ = h.out(context.WithoutCancel(ctx), "rm", "-f", s.Name)
	c := h.cmd(ctx, Args(s)...)
	c.Stdout, c.Stderr = log, log
	runErr := c.Run()

	bg := context.WithoutCancel(ctx)
	defer func() { _, _ = h.out(bg, "rm", "-f", s.Name) }()
	if ctx.Err() != nil {
		return Result{ExitCode: -1}, ctx.Err()
	}
	state, err := h.out(bg, "inspect", "--format", "{{.State.ExitCode}} {{.State.OOMKilled}}", s.Name)
	if err != nil {
		if runErr != nil {
			return Result{ExitCode: -1}, fmt.Errorf("container did not start: %w", runErr)
		}
		return Result{ExitCode: -1}, err
	}
	f := strings.Fields(state)
	if len(f) != 2 {
		return Result{ExitCode: -1}, fmt.Errorf("unexpected inspect output: %q", state)
	}
	code, _ := strconv.Atoi(f[0])
	return Result{ExitCode: code, OOM: f[1] == "true", PeakMem: h.peak(bg, s.Name)}, nil
}

// peak reads the peak memory file out of a stopped container.
func (h Host) peak(ctx context.Context, name string) int64 {
	var stdout bytes.Buffer
	c := h.cmd(ctx, "cp", name+":"+peakFile, "-")
	c.Stdout = &stdout
	if c.Run() != nil {
		return 0
	}
	tr := tar.NewReader(&stdout)
	if _, err := tr.Next(); err != nil {
		return 0
	}
	raw, err := io.ReadAll(io.LimitReader(tr, 64))
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	return n
}

// Kill stops and removes a container.
func (h Host) Kill(ctx context.Context, name string) {
	_, _ = h.out(ctx, "rm", "-f", name)
}

// Memory returns current memory use in bytes for each running container whose
// name starts with prefix.
func (h Host) Memory(ctx context.Context, prefix string) (map[string]int64, error) {
	s, err := h.out(ctx, "stats", "--no-stream", "--format", "{{.Name}}\t{{.MemUsage}}")
	if err != nil {
		return nil, err
	}
	return parseStats(s, prefix), nil
}

func parseStats(s, prefix string) map[string]int64 {
	out := map[string]int64{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 2 || !strings.HasPrefix(f[0], prefix) {
			continue
		}
		used := strings.TrimSpace(strings.Split(f[1], "/")[0])
		out[f[0]] = parseSize(used)
	}
	return out
}

// parseSize reads sizes like "512MiB", "1.5GiB" or "900kB".
func parseSize(s string) int64 {
	units := []struct {
		suffix string
		mult   float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(s, u.suffix), 64)
			return int64(v * u.mult)
		}
	}
	return 0
}

// RemoveVolumes deletes volumes, ignoring ones that do not exist.
func (h Host) RemoveVolumes(ctx context.Context, names ...string) {
	for _, n := range names {
		_, _ = h.out(ctx, "volume", "rm", "-f", n)
	}
}

// ListContainers returns the names of containers whose name starts with prefix.
func (h Host) ListContainers(ctx context.Context, prefix string) []string {
	s, err := h.out(ctx, "ps", "-a", "--filter", "name=^"+prefix, "--format", "{{.Names}}")
	if err != nil || s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
