package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/zyros-dev/build-queue/internal/client"
	"github.com/zyros-dev/build-queue/internal/engine"
	"github.com/zyros-dev/build-queue/internal/project"
	"github.com/zyros-dev/build-queue/internal/store"
)

// start runs a server with no workers, so builds queue but never run.
func start(t *testing.T, shared bool) (*httptest.Server, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := st.CreateUser("admin", true)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := engine.New(st, dir, log)
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{"index.html": {Data: []byte("<title>page</title>")}}
	ts := httptest.NewServer(New(st, eng, log, shared, static).Handler())
	t.Cleanup(func() { ts.Close(); _ = st.Close() })
	return ts, st, token
}

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func submit(t *testing.T, c *client.Client, dir, workspace string) (client.Submitted, []string, error) {
	t.Helper()
	ctx := context.Background()
	files, err := project.Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := project.Manifest(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	need, err := c.Plan(ctx, workspace, m)
	if err != nil {
		return client.Submitted{}, nil, err
	}
	var buf bytes.Buffer
	if err := project.WriteUpload(&buf, dir, store.Config{Image: "alpine:3", Run: "true", CPUs: 2}, m, need); err != nil {
		t.Fatal(err)
	}
	out, err := c.Submit(ctx, workspace, &buf)
	return out, need, err
}

func TestSharedModeNeedsToken(t *testing.T) {
	ts, _, token := start(t, true)
	ctx := context.Background()
	if _, err := client.New(ts.URL, "").State(ctx); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("no token should be refused, got %v", err)
	}
	if _, err := client.New(ts.URL, "bq_nope").State(ctx); err == nil {
		t.Fatal("a wrong token should be refused")
	}
	st, err := client.New(ts.URL, token).State(ctx)
	if err != nil || st.Me.Name != "admin" || !st.Shared {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestLocalModeNeedsNoToken(t *testing.T) {
	ts, _, _ := start(t, false)
	st, err := client.New(ts.URL, "").State(context.Background())
	if err != nil || st.Me.Name != "admin" || st.Shared {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestSubmitQueuesAndReplaces(t *testing.T) {
	ts, st, token := start(t, true)
	c := client.New(ts.URL, token)
	dir := writeProject(t, map[string]string{"a.txt": "one", "src/b.txt": "two"})

	first, need, err := submit(t, c, dir, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(need) != 2 || first.Job.Status != store.Queued || first.Superseded != 0 || first.Job.CPUs != 2 {
		t.Fatalf("need %v, job %+v", need, first)
	}
	second, _, err := submit(t, c, dir, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if second.Superseded != 1 || second.Job.Snapshot != first.Job.Snapshot {
		t.Fatalf("%+v", second)
	}
	old, _ := st.GetJob(first.Job.ID)
	if old.Status != store.Cancelled {
		t.Fatalf("a new build replaces the workspace's earlier one, got %s", old.Status)
	}
	cancelled, err := c.Cancel(context.Background(), second.Job.ID)
	if err != nil || cancelled.Status != store.Cancelled {
		t.Fatalf("%+v %v", cancelled, err)
	}
}

func TestSubmitRejectsBadUploads(t *testing.T) {
	ts, _, token := start(t, true)
	c := client.New(ts.URL, token)
	ctx := context.Background()
	if _, err := c.Submit(ctx, "demo", strings.NewReader("not a tar")); err == nil {
		t.Fatal("garbage should be rejected")
	}
	if _, err := c.Plan(ctx, "demo", map[string]string{"../escape": "x"}); err == nil {
		t.Fatal("paths that leave the workspace should be rejected")
	}
	dir := writeProject(t, map[string]string{"a.txt": "one"})
	if _, _, err := submit(t, c, dir, "bad name!"); err == nil {
		t.Fatal("odd workspace names should be rejected")
	}
}

func TestMembersCannotAdminister(t *testing.T) {
	ts, _, token := start(t, true)
	ctx := context.Background()
	admin := client.New(ts.URL, token)
	made, err := admin.AddUser(ctx, "sam", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(made.Guide, made.Token) || !strings.Contains(made.Guide, ts.URL) || !strings.Contains(made.Guide, "bq login") {
		t.Fatalf("the guide should carry the token and address:\n%s", made.Guide)
	}
	sam := client.New(ts.URL, made.Token)
	if _, err := sam.AddUser(ctx, "eve", true); err == nil {
		t.Fatal("a member must not add users")
	}
	if _, err := sam.AddWorker(ctx, "x", "local", false, 0); err == nil {
		t.Fatal("a member must not add workers")
	}
	// A member may build, but not cancel someone else's build.
	dir := writeProject(t, map[string]string{"a.txt": "one"})
	job, _, err := submit(t, admin, dir, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sam.Cancel(ctx, job.Job.ID); err == nil {
		t.Fatal("a member must not cancel another user's build")
	}
	list, err := sam.Users(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "sam" {
		t.Fatalf("a member sees only themself: %+v %v", list, err)
	}
}

func TestPageAndUnknownAPI(t *testing.T) {
	ts, _, _ := start(t, false)
	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "page") {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	res, err = http.Get(ts.URL + "/api/v1/nope")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown endpoints should be 404, got %d", res.StatusCode)
	}
}
