// Package server is the HTTP API and the embedded web page.
package server

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zyros-dev/build-queue/internal/docker"
	"github.com/zyros-dev/build-queue/internal/engine"
	"github.com/zyros-dev/build-queue/internal/snapshot"
	"github.com/zyros-dev/build-queue/internal/store"
)

// Server holds what the handlers need.
type Server struct {
	st     *store.Store
	eng    *engine.Engine
	log    *slog.Logger
	shared bool
	static fs.FS
}

// New returns a server. In shared mode every request needs a user token; in
// local mode every request acts as the first admin.
func New(st *store.Store, eng *engine.Engine, log *slog.Logger, shared bool, static fs.FS) *Server {
	return &Server{st: st, eng: eng, log: log, shared: shared, static: static}
}

type apiError struct {
	Code int
	Msg  string
}

func (e apiError) Error() string { return e.Msg }

func bad(format string, a ...any) error {
	return apiError{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

var (
	errForbidden = apiError{http.StatusForbidden, "only an admin can do this"}
	errAuth      = apiError{http.StatusUnauthorized, "a valid token is required"}
)

type handler func(w http.ResponseWriter, r *http.Request, u store.User) (any, error)

func (s *Server) user(r *http.Request) (store.User, error) {
	if !s.shared {
		return s.st.FirstAdmin()
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		return store.User{}, errAuth
	}
	u, err := s.st.UserByToken(token)
	if err != nil {
		return store.User{}, errAuth
	}
	return u, nil
}

func (s *Server) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.user(r)
		var out any
		if err == nil {
			out, err = h(w, r, u)
		}
		if err != nil {
			code := http.StatusInternalServerError
			var ae apiError
			switch {
			case errors.As(err, &ae):
				code = ae.Code
			case errors.Is(err, store.ErrNotFound):
				code = http.StatusNotFound
			default:
				s.log.Error("request failed", "path", r.URL.Path, "err", err)
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		if out != nil {
			writeJSON(w, http.StatusOK, out)
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(v); err != nil {
		return bad("invalid JSON: %v", err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, bad("invalid id")
	}
	return id, nil
}

// Handler returns the routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(pattern string, h handler) { mux.HandleFunc(pattern, s.wrap(h)) }

	mux.HandleFunc("GET /api/v1/info", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"shared": s.shared, "name": "build-queue"})
	})
	api("GET /api/v1/state", s.state)
	api("GET /api/v1/jobs", s.history)
	api("GET /api/v1/jobs/{id}", s.job)
	api("DELETE /api/v1/jobs/{id}", s.cancelJob)
	api("GET /api/v1/jobs/{id}/logs", s.logs)
	api("GET /api/v1/jobs/{id}/artifacts", s.artifacts)
	api("GET /api/v1/workspaces", s.workspaces)
	api("POST /api/v1/workspaces/{name}/plan", s.plan)
	api("POST /api/v1/workspaces/{name}/jobs", s.submit)
	api("DELETE /api/v1/workspaces/{name}", s.deleteWorkspace)
	api("DELETE /api/v1/workspaces/{name}/cache", s.dropCache)
	api("POST /api/v1/workers", s.addWorker)
	api("PATCH /api/v1/workers/{id}", s.updateWorker)
	api("DELETE /api/v1/workers/{id}", s.deleteWorker)
	api("GET /api/v1/workers/{id}/metrics", s.metrics)
	api("GET /api/v1/users", s.users)
	api("POST /api/v1/users", s.addUser)
	api("POST /api/v1/users/{id}/token", s.resetToken)
	api("DELETE /api/v1/users/{id}", s.deleteUser)
	api("GET /api/v1/settings", s.getSettings)
	api("PUT /api/v1/settings", s.putSettings)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such endpoint"})
	})
	mux.Handle("/", s.page())
	return mux
}

func (s *Server) page() http.Handler {
	files := http.FileServerFS(s.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(s.static, "index.html"); err != nil {
			http.Error(w, "The web page was not built into this binary. Run `make build`.", http.StatusNotFound)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}

// ---------- state ----------

type workerView struct {
	store.Worker
	Live    store.Sample `json:"live"`
	Running []store.Job  `json:"running"`
}

func (s *Server) state(_ http.ResponseWriter, _ *http.Request, u store.User) (any, error) {
	workers, err := s.st.ListWorkers()
	if err != nil {
		return nil, err
	}
	running, err := s.st.JobsByStatus(store.Running)
	if err != nil {
		return nil, err
	}
	queue, err := s.st.JobsByStatus(store.Queued)
	if err != nil {
		return nil, err
	}
	recent, err := s.st.History(8, "")
	if err != nil {
		return nil, err
	}
	views := make([]workerView, len(workers))
	for i, w := range workers {
		views[i] = workerView{Worker: w, Live: s.eng.Live(w.ID), Running: []store.Job{}}
		for _, j := range running {
			if j.WorkerID == w.ID {
				views[i].Running = append(views[i].Running, j)
			}
		}
	}
	return map[string]any{"me": u, "shared": s.shared, "workers": views, "queue": queue, "recent": recent, "now": time.Now().Unix()}, nil
}

func (s *Server) history(_ http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.st.History(limit, r.URL.Query().Get("workspace"))
}

func (s *Server) job(_ http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	j, err := s.st.GetJob(id)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(s.eng.ArtifactPath(id))
	return map[string]any{"job": j, "has_artifacts": statErr == nil}, nil
}

func (s *Server) cancelJob(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	j, err := s.st.GetJob(id)
	if err != nil {
		return nil, err
	}
	if !u.Admin && j.UserID != u.ID {
		return nil, apiError{http.StatusForbidden, "only the person who started a build, or an admin, can cancel it"}
	}
	if j.Done() {
		return j, nil
	}
	if err := s.eng.Cancel(id); err != nil {
		return nil, err
	}
	return s.st.GetJob(id)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if _, err := s.st.GetJob(id); err != nil {
		return nil, err
	}
	follow := r.URL.Query().Get("follow") == "1"
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	last := false
	for {
		f, err := os.Open(s.eng.LogPath(id))
		if err == nil {
			if _, err := f.Seek(offset, io.SeekStart); err == nil {
				for {
					n, rerr := f.Read(buf)
					if n > 0 {
						offset += int64(n)
						if _, werr := w.Write(buf[:n]); werr != nil {
							_ = f.Close()
							return nil, nil
						}
					}
					if rerr != nil {
						break
					}
				}
			}
			_ = f.Close()
			if flusher != nil {
				flusher.Flush()
			}
		}
		if !follow || last {
			return nil, nil
		}
		if j, err := s.st.GetJob(id); err != nil || j.Done() {
			last = true // read once more to pick up the final lines
			continue
		}
		select {
		case <-r.Context().Done():
			return nil, nil
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (s *Server) artifacts(w http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(s.eng.ArtifactPath(id))
	if err != nil {
		return nil, store.ErrNotFound
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="build-%d-artifacts.tar"`, id))
	_, _ = io.Copy(w, f)
	return nil, nil
}

// ---------- workspaces and submitting ----------

var nameRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

func (s *Server) workspaces(_ http.ResponseWriter, _ *http.Request, _ store.User) (any, error) {
	return s.st.ListWorkspaces()
}

// plan tells the client which files it has to upload.
func (s *Server) plan(_ http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	var in struct {
		Manifest snapshot.Manifest `json:"manifest"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if err := snapshot.Check(in.Manifest); err != nil {
		return nil, bad("%v", err)
	}
	have := snapshot.Manifest{}
	if ws, err := s.st.WorkspaceByName(r.PathValue("name")); err == nil {
		have = ws.Manifest
	}
	return map[string]any{"need": snapshot.Need(have, in.Manifest)}, nil
}

type meta struct {
	Config   store.Config      `json:"config"`
	Manifest snapshot.Manifest `json:"manifest"`
}

// submit takes a tar whose first entry is the meta file, followed by the files
// the plan asked for, and queues a build.
func (s *Server) submit(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	name := r.PathValue("name")
	if !nameRE.MatchString(name) {
		return nil, bad("workspace names use letters, digits, dot, dash and underscore")
	}
	tr := tar.NewReader(r.Body)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != snapshot.MetaName {
		return nil, bad("upload must start with %s", snapshot.MetaName)
	}
	var m meta
	if err := json.NewDecoder(io.LimitReader(tr, 256<<20)).Decode(&m); err != nil {
		return nil, bad("invalid %s: %v", snapshot.MetaName, err)
	}
	if m.Config.Image == "" || m.Config.Run == "" {
		return nil, bad("the config needs both image and run")
	}
	if err := snapshot.Check(m.Manifest); err != nil {
		return nil, bad("%v", err)
	}

	tmp, err := os.CreateTemp(s.eng.SpoolDir(), "upload-*.tar")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if err := copyTar(tr, tmp, m.Manifest); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	ws, err := s.st.UpsertWorkspace(name, u.ID, m.Config)
	if err != nil {
		return nil, err
	}
	active, err := s.st.ActiveJobs(ws.ID)
	if err != nil {
		return nil, err
	}
	for _, j := range active {
		if err := s.eng.Cancel(j.ID); err != nil {
			return nil, err
		}
	}
	job, err := s.st.CreateJob(ws.ID, u.ID, snapshot.ID(m.Manifest), m.Config.CPUs)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(m.Manifest)
	if err := os.WriteFile(s.eng.ManifestPath(job.ID), raw, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), s.eng.SpoolPath(job.ID)); err != nil {
		return nil, err
	}
	s.eng.Kick()
	return map[string]any{"job": job, "superseded": len(active)}, nil
}

// copyTar copies the uploaded entries, allowing only plain files and links
// whose paths are in the manifest.
func copyTar(tr *tar.Reader, dst io.Writer, m snapshot.Manifest) error {
	tw := tar.NewWriter(dst)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tw.Close()
		}
		if err != nil {
			return bad("invalid upload: %v", err)
		}
		if _, ok := m[h.Name]; !ok {
			return bad("upload contains %q, which is not in the file list", h.Name)
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeSymlink {
			return bad("upload contains %q, which is not a plain file or link", h.Name)
		}
		out := &tar.Header{Name: h.Name, Typeflag: h.Typeflag, Mode: h.Mode & 0o777, Size: h.Size, Linkname: h.Linkname, ModTime: h.ModTime}
		if err := tw.WriteHeader(out); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil { // #nosec G110 -- size is bounded by the request body
			return err
		}
	}
}

func (s *Server) ownedWorkspace(r *http.Request, u store.User) (store.Workspace, error) {
	ws, err := s.st.WorkspaceByName(r.PathValue("name"))
	if err != nil {
		return ws, err
	}
	if !u.Admin && ws.OwnerID != u.ID {
		return ws, apiError{http.StatusForbidden, "only the workspace's owner, or an admin, can do this"}
	}
	return ws, nil
}

func (s *Server) stopWorkspace(ws store.Workspace) error {
	active, err := s.st.ActiveJobs(ws.ID)
	if err != nil {
		return err
	}
	for _, j := range active {
		if err := s.eng.Cancel(j.ID); err != nil {
			return err
		}
	}
	// Give running containers a moment to go before their volumes are removed.
	for range 50 {
		if left, _ := s.st.ActiveJobs(ws.ID); len(left) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (s *Server) dropCache(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	ws, err := s.ownedWorkspace(r, u)
	if err != nil {
		return nil, err
	}
	if err := s.stopWorkspace(ws); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.eng.DropCache(r.Context(), ws)
}

func (s *Server) deleteWorkspace(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	ws, err := s.ownedWorkspace(r, u)
	if err != nil {
		return nil, err
	}
	if err := s.stopWorkspace(ws); err != nil {
		return nil, err
	}
	if err := s.eng.DropCache(r.Context(), ws); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.st.DeleteWorkspace(ws.ID)
}

// ---------- workers ----------

type workerInput struct {
	Name            string `json:"name"`
	Address         string `json:"address"`
	GPU             bool   `json:"gpu"`
	DiskBudgetBytes int64  `json:"disk_budget_bytes"`
}

var addrRE = regexp.MustCompile(`^(local|ssh://[A-Za-z0-9._@:\-\[\]]+)$`)

func (s *Server) addWorker(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	var in workerInput
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.Address == "" {
		in.Address = "local"
	}
	if !nameRE.MatchString(in.Name) {
		return nil, bad("worker names use letters, digits, dot, dash and underscore")
	}
	if !addrRE.MatchString(in.Address) {
		return nil, bad(`the address is "local" or ssh://user@host`)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	info, err := docker.New(in.Address).Info(ctx)
	if err != nil {
		return nil, bad("could not reach Docker at %s: %v", in.Address, err)
	}
	w, err := s.st.AddWorker(in.Name, in.Address, in.GPU, max(in.DiskBudgetBytes, 0))
	if err != nil {
		return nil, bad("could not add worker: %v", err)
	}
	// It stays offline until the engine's first check, which also clears
	// containers left by an earlier server.
	_ = info
	s.eng.Kick()
	return w, nil
}

func (s *Server) updateWorker(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in workerInput
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if err := s.st.UpdateWorker(id, in.GPU, max(in.DiskBudgetBytes, 0)); err != nil {
		return nil, err
	}
	return s.st.GetWorker(id)
}

func (s *Server) deleteWorker(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	running, err := s.st.JobsByStatus(store.Running)
	if err != nil {
		return nil, err
	}
	for _, j := range running {
		if j.WorkerID == id {
			return nil, bad("build #%d is running on this worker; cancel it first", j.ID)
		}
	}
	return map[string]bool{"ok": true}, s.st.DeleteWorker(id)
}

func (s *Server) metrics(_ http.ResponseWriter, r *http.Request, _ store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	now := time.Now().Unix()
	to, _ := strconv.ParseInt(q.Get("to"), 10, 64)
	from, _ := strconv.ParseInt(q.Get("from"), 10, 64)
	if to <= 0 || to > now {
		to = now
	}
	if from <= 0 || from >= to {
		from = to - 3600
	}
	points, _ := strconv.Atoi(q.Get("points"))
	if points < 10 || points > 2000 {
		points = 300
	}
	// Raw two-second samples are kept for a day; older ranges use the rollups.
	rawWindow := int64(6 * 3600)
	if now-from > 23*3600 {
		rawWindow = 0
	}
	series, bucket, err := s.st.Series(id, from, to, points, rawWindow)
	if err != nil {
		return nil, err
	}
	return map[string]any{"from": from, "to": to, "bucket": bucket, "points": series}, nil
}

// ---------- users ----------

func (s *Server) users(_ http.ResponseWriter, _ *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return []store.User{u}, nil
	}
	return s.st.ListUsers()
}

func (s *Server) publicURL(r *http.Request) string {
	if set, err := s.st.GetSettings(); err == nil && set.PublicURL != "" {
		return strings.TrimRight(set.PublicURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) addUser(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	var in struct {
		Name  string `json:"name"`
		Admin bool   `json:"admin"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if !nameRE.MatchString(in.Name) {
		return nil, bad("user names use letters, digits, dot, dash and underscore")
	}
	nu, token, err := s.st.CreateUser(in.Name, in.Admin)
	if err != nil {
		return nil, bad("could not add user: %v", err)
	}
	return map[string]any{"user": nu, "token": token, "guide": Guide(u.Name, s.publicURL(r), token)}, nil
}

func (s *Server) resetToken(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if !u.Admin && u.ID != id {
		return nil, errForbidden
	}
	token, err := s.st.ResetToken(id)
	if err != nil {
		return nil, err
	}
	target, err := s.st.GetUser(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"user": target, "token": token, "guide": Guide(u.Name, s.publicURL(r), token)}, nil
}

func (s *Server) deleteUser(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if id == u.ID {
		return nil, bad("you cannot remove yourself")
	}
	if err := s.st.DeleteUser(id); err != nil {
		return nil, bad("this user still owns workspaces or builds; remove those first")
	}
	return map[string]bool{"ok": true}, nil
}

// ---------- settings ----------

func (s *Server) getSettings(_ http.ResponseWriter, _ *http.Request, _ store.User) (any, error) {
	return s.st.GetSettings()
}

func (s *Server) putSettings(_ http.ResponseWriter, r *http.Request, u store.User) (any, error) {
	if !u.Admin {
		return nil, errForbidden
	}
	in, err := s.st.GetSettings()
	if err != nil {
		return nil, err
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	if in.MemoryMarginPct < 0 || in.MemoryMarginPct > 400 || in.StarveLimit < 0 || in.CacheExpiryDays < 0 || in.DefaultCPUs < 1 {
		return nil, bad("a setting is out of range")
	}
	return in, s.st.SaveSettings(in)
}
