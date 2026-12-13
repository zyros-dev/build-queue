// Command bq is both the build queue server and the tool that submits builds.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/zyros-dev/build-queue/internal/client"
	"github.com/zyros-dev/build-queue/internal/docker"
	"github.com/zyros-dev/build-queue/internal/engine"
	"github.com/zyros-dev/build-queue/internal/project"
	"github.com/zyros-dev/build-queue/internal/server"
	"github.com/zyros-dev/build-queue/internal/store"
	"github.com/zyros-dev/build-queue/web"
)

var version = "dev"

const defaultServer = "http://127.0.0.1:8743"

const usage = `bq is a build queue for coding agents.

Building:
  bq init                 write a starter .bq.json in this folder
  bq build [--detach]     send this folder's files and run its build
  bq status               show workers and the queue
  bq logs <id> [-f]       print a build's output
  bq cancel <id>          stop a build
  bq artifacts <id>       download a build's artifacts as a tar file

Setting up:
  bq server [--shared]    run the server and web page
  bq login --server URL --token TOKEN
  bq worker add <name> [ssh://user@host] [--gpu] [--disk-gb N]
  bq worker rm <id>
  bq user add <name> [--admin]
  bq user list
  bq version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := run(ctx, os.Args[1], os.Args[2:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bq:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func run(ctx context.Context, cmd string, args []string) (int, error) {
	switch cmd {
	case "server":
		return 0, runServer(ctx, args)
	case "login":
		return 0, login(args)
	case "init":
		c, err := project.Init(".")
		if err != nil {
			return 1, err
		}
		fmt.Printf("Wrote %s for workspace %q. Set \"image\" and \"run\", then run `bq build`.\n", project.ConfigName, c.Workspace)
		return 0, nil
	case "build":
		return build(ctx, args)
	case "status":
		return 0, status(ctx)
	case "logs":
		return logs(ctx, args)
	case "cancel":
		return 0, cancel(ctx, args)
	case "artifacts":
		return 0, artifacts(ctx, args)
	case "worker":
		return 0, worker(ctx, args)
	case "user":
		return 0, users(ctx, args)
	case "version", "--version":
		fmt.Println("bq", version)
		return 0, nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0, nil
	}
	return 2, fmt.Errorf("unknown command %q; run `bq help`", cmd)
}

// ---------- client config ----------

type clientConfig struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "bq", "config.json"), nil
}

func loadClient() *client.Client {
	cfg := clientConfig{Server: defaultServer}
	if p, err := configPath(); err == nil {
		if raw, err := os.ReadFile(p); err == nil { // #nosec G304 -- fixed path in the user's config folder
			_ = json.Unmarshal(raw, &cfg)
		}
	}
	if v := os.Getenv("BQ_SERVER"); v != "" {
		cfg.Server = v
	}
	if v := os.Getenv("BQ_TOKEN"); v != "" {
		cfg.Token = v
	}
	return client.New(cfg.Server, cfg.Token)
}

func login(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	srv := fs.String("server", defaultServer, "server address")
	token := fs.String("token", "", "your token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c := client.New(*srv, *token)
	st, err := c.State(context.Background())
	if err != nil {
		return err
	}
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(clientConfig{Server: c.Server, Token: *token}, "", "  ")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		return err
	}
	fmt.Printf("Signed in to %s as %s.\n", c.Server, st.Me.Name)
	return nil
}

// ---------- building ----------

func build(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	detach := fs.Bool("detach", false, "queue the build and return without waiting")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	cfg, err := project.Load(".")
	if err != nil {
		return 1, err
	}
	files, err := project.Files(".")
	if err != nil {
		return 1, err
	}
	manifest, err := project.Manifest(".", files)
	if err != nil {
		return 1, err
	}
	c := loadClient()
	need, err := c.Plan(ctx, cfg.Workspace, manifest)
	if err != nil {
		return 1, err
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(project.WriteUpload(pw, ".", cfg.Config, manifest, need)) }()
	sub, err := c.Submit(ctx, cfg.Workspace, pr)
	if err != nil {
		return 1, err
	}
	fmt.Fprintf(os.Stderr, "[bq] build #%d queued: %d files, %d uploaded\n", sub.Job.ID, len(manifest), len(need))
	if sub.Superseded > 0 {
		fmt.Fprintf(os.Stderr, "[bq] replaced %d earlier build(s) of this workspace\n", sub.Superseded)
	}
	if *detach {
		fmt.Println(sub.Job.ID)
		return 0, nil
	}
	return follow(ctx, c, sub.Job.ID)
}

// follow prints a build's output until it ends and returns its exit code.
func follow(ctx context.Context, c *client.Client, id int64) (int, error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		reason := ""
		for {
			j, err := c.Job(ctx, id)
			if err != nil || j.Status != store.Queued {
				return
			}
			if j.WaitReason != "" && j.WaitReason != reason {
				reason = j.WaitReason
				fmt.Fprintf(os.Stderr, "[bq] waiting: %s\n", reason)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	err := c.Logs(ctx, id, true, os.Stdout)
	if ctx.Err() != nil {
		// Interrupted: stop the build too, so it does not hold the machine.
		bg, cancelBg := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelBg()
		_, _ = c.Cancel(bg, id)
		return 130, errors.New("interrupted; the build was cancelled")
	}
	<-done
	if err != nil {
		return 1, err
	}
	j, err := c.Job(ctx, id)
	if err != nil {
		return 1, err
	}
	fmt.Fprintf(os.Stderr, "[bq] build #%d %s\n", id, j.Status)
	switch {
	case j.Status == store.Passed:
		return 0, nil
	case j.ExitCode > 0:
		return j.ExitCode, nil
	}
	return 1, nil
}

func idArg(args []string) (int64, error) {
	for _, a := range args {
		if id, err := strconv.ParseInt(strings.TrimPrefix(a, "#"), 10, 64); err == nil {
			return id, nil
		}
	}
	return 0, errors.New("give a build number")
}

func logs(ctx context.Context, args []string) (int, error) {
	id, err := idArg(args)
	if err != nil {
		return 2, err
	}
	c := loadClient()
	for _, a := range args {
		if a == "-f" || a == "--follow" {
			return follow(ctx, c, id)
		}
	}
	return 0, c.Logs(ctx, id, false, os.Stdout)
}

func cancel(ctx context.Context, args []string) error {
	id, err := idArg(args)
	if err != nil {
		return err
	}
	j, err := loadClient().Cancel(ctx, id)
	if err != nil {
		return err
	}
	if !j.Done() {
		fmt.Printf("Build #%d is stopping.\n", j.ID)
		return nil
	}
	fmt.Printf("Build #%d is %s.\n", j.ID, j.Status)
	return nil
}

func artifacts(ctx context.Context, args []string) error {
	id, err := idArg(args)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("build-%d-artifacts.tar", id)
	f, err := os.Create(name) // #nosec G304 -- name is built from a number
	if err != nil {
		return err
	}
	defer f.Close()
	if err := loadClient().Artifacts(ctx, id, f); err != nil {
		_ = os.Remove(name)
		return err
	}
	fmt.Println("Wrote", name)
	return nil
}

func status(ctx context.Context) error {
	st, err := loadClient().State(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKER\tSTATE\tCORES\tMEMORY\tRUNNING")
	for _, w := range st.Workers {
		used := 0
		ids := []string{}
		for _, j := range w.Running {
			used += len(j.CPUSet)
			ids = append(ids, fmt.Sprintf("#%d %s", j.ID, j.Workspace))
		}
		state := "online"
		if !w.Online {
			state = "offline"
		}
		fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%.0f GB\t%s\n", w.Name, state, used, w.Cores, float64(w.MemBytes)/(1<<30), strings.Join(ids, ", "))
	}
	_ = tw.Flush()
	if len(st.Queue) == 0 {
		fmt.Println("\nNothing is waiting.")
		return nil
	}
	fmt.Println()
	tw = tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "WAITING\tWORKSPACE\tBY\tREASON")
	for _, j := range st.Queue {
		fmt.Fprintf(tw, "#%d\t%s\t%s\t%s\n", j.ID, j.Workspace, j.User, j.WaitReason)
	}
	return tw.Flush()
}

// ---------- admin ----------

func worker(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: bq worker add <name> [ssh://user@host] [--gpu] [--disk-gb N] | bq worker rm <id>")
	}
	c := loadClient()
	switch args[0] {
	case "add":
		name, addr, gpu, disk := args[1], "local", false, int64(0)
		rest := args[2:]
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--gpu":
				gpu = true
			case rest[i] == "--disk-gb" && i+1 < len(rest):
				gb, err := strconv.ParseInt(rest[i+1], 10, 64)
				if err != nil {
					return errors.New("--disk-gb takes a whole number")
				}
				disk = gb << 30
				i++
			default:
				addr = rest[i]
			}
		}
		w, err := c.AddWorker(ctx, name, addr, gpu, disk)
		if err != nil {
			return err
		}
		fmt.Printf("Added worker %s (%s).\n", w.Name, w.Address)
		return nil
	case "rm":
		id, err := idArg(args[1:])
		if err != nil {
			return err
		}
		return c.RemoveWorker(ctx, id)
	}
	return fmt.Errorf("unknown worker command %q", args[0])
}

func users(ctx context.Context, args []string) error {
	c := loadClient()
	if len(args) >= 2 && args[0] == "add" {
		admin := len(args) > 2 && args[2] == "--admin"
		out, err := c.AddUser(ctx, args[1], admin)
		if err != nil {
			return err
		}
		fmt.Println(out.Guide)
		return nil
	}
	if len(args) == 1 && args[0] == "list" {
		list, err := c.Users(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tADMIN\tTOKEN")
		for _, u := range list {
			fmt.Fprintf(tw, "%d\t%s\t%v\t%s\n", u.ID, u.Name, u.Admin, u.TokenHint)
		}
		return tw.Flush()
	}
	return errors.New("usage: bq user add <name> [--admin] | bq user list")
}

// ---------- server ----------

func defaultDataDir() string {
	if v := os.Getenv("BQ_DATA"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "bq-data"
	}
	return filepath.Join(home, ".local", "share", "bq")
}

func runServer(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	listen := fs.String("listen", "", "address to listen on (default 127.0.0.1:8743, or 0.0.0.0:8743 with --shared)")
	data := fs.String("data", defaultDataDir(), "folder for the database, logs and artifacts")
	shared := fs.Bool("shared", false, "let other people in: every request then needs a user token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *listen == "" {
		*listen = "127.0.0.1:8743"
		if *shared {
			*listen = "0.0.0.0:8743"
		}
	}
	if !*shared && !loopback(*listen) {
		return errors.New("without --shared there is no sign-in, so the server only listens on this machine; add --shared to open it up")
	}
	if err := os.MkdirAll(*data, 0o750); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	st, err := store.Open(filepath.Join(*data, "bq.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	if err := firstRun(ctx, st, *shared); err != nil {
		return err
	}
	eng, err := engine.New(st, *data, log)
	if err != nil {
		return err
	}
	go eng.Run(ctx)

	srv := &http.Server{Addr: *listen, Handler: server.New(st, eng, log, *shared, web.Files()).Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { // #nosec G118 -- shutdown starts after ctx has ended, so it needs its own
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	mode := "local mode, no sign-in"
	if *shared {
		mode = "shared mode, tokens required"
	}
	fmt.Printf("bq %s is running at http://%s (%s)\n", version, *listen, mode)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// firstRun creates the first admin and, when Docker is reachable here, a
// worker for this machine.
func firstRun(ctx context.Context, st *store.Store, shared bool) error {
	if _, err := st.FirstAdmin(); errors.Is(err, store.ErrNotFound) {
		name := "admin"
		if u, err := user.Current(); err == nil && u.Username != "" {
			name = u.Username
		}
		_, token, err := st.CreateUser(name, true)
		if err != nil {
			return err
		}
		if shared {
			fmt.Printf("Created the first admin, %s. This token is shown once:\n\n  %s\n\n", name, token)
		}
	} else if err != nil {
		return err
	}
	workers, err := st.ListWorkers()
	if err != nil || len(workers) > 0 {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := docker.New("local").Info(cctx); err != nil {
		fmt.Println("Docker is not reachable on this machine, so no worker was added. Add one with `bq worker add`.")
		return nil
	}
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "local"
	}
	name = strings.ToLower(strings.Split(name, ".")[0])
	_, err = st.AddWorker(name, "local", false, 0)
	return err
}
