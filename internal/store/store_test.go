package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestUsersAndTokens(t *testing.T) {
	s := open(t)
	u, token, err := s.CreateUser("nick", true)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UserByToken(token)
	if err != nil || got.ID != u.ID || !got.Admin {
		t.Fatalf("lookup: %+v %v", got, err)
	}
	if _, err := s.UserByToken("bq_wrong"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a wrong token should not be found: %v", err)
	}
	fresh, err := s.ResetToken(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByToken(token); err == nil {
		t.Fatal("the old token should stop working")
	}
	if _, err := s.UserByToken(fresh); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateUser("nick", false); err == nil {
		t.Fatal("names are unique")
	}
}

func TestJobLifecycle(t *testing.T) {
	s := open(t)
	u, _, _ := s.CreateUser("nick", true)
	w, err := s.AddWorker("lappy", "local", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := s.UpsertWorkspace("api", u.ID, Config{Image: "alpine", Run: "true", Cache: []string{"/root/.cache"}})
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.CreateJob(ws.ID, u.ID, "abc", 2)
	if err != nil || j.Status != Queued || j.Workspace != "api" || j.User != "nick" {
		t.Fatalf("%+v %v", j, err)
	}
	if err := s.StartJob(j.ID, w.ID, []int{0, 1}, 1<<30, false); err != nil {
		t.Fatal(err)
	}
	_ = s.SetPeak(j.ID, 500)
	_ = s.SetPeak(j.ID, 300)
	j, _ = s.GetJob(j.ID)
	if j.Status != Running || len(j.CPUSet) != 2 || j.PeakMemBytes != 500 || j.Worker != "lappy" {
		t.Fatalf("%+v", j)
	}
	if err := s.FinishJob(j.ID, Passed, 0, false, ""); err != nil {
		t.Fatal(err)
	}
	_ = s.FinishJob(j.ID, Failed, 1, false, "late") // a finished job stays as it is
	j, _ = s.GetJob(j.ID)
	if j.Status != Passed || !j.Done() {
		t.Fatalf("%+v", j)
	}
	hist, _ := s.History(10, "api")
	if len(hist) != 1 {
		t.Fatalf("history: %v", hist)
	}
	_ = s.PinWorkspace(ws.ID, w.ID)
	_ = s.WorkspaceBuilt(ws.ID, 500)
	_ = s.SetApplied(ws.ID, map[string]string{"a": "1"}, "abc")
	ws, _ = s.GetWorkspace(ws.ID)
	if ws.Builds != 1 || ws.PeakMemBytes != 500 || ws.Manifest["a"] != "1" || ws.Config.Cache[0] != "/root/.cache" {
		t.Fatalf("%+v", ws)
	}
	if err := s.DeleteWorker(w.ID); err != nil {
		t.Fatal(err)
	}
	ws, _ = s.GetWorkspace(ws.ID)
	if ws.WorkerID != 0 || len(ws.Manifest) != 0 {
		t.Fatalf("removing a worker should make its workspaces cold: %+v", ws)
	}
}

func TestSamplesRollupAndSeries(t *testing.T) {
	s := open(t)
	base := int64(1_000_000_020)
	for i := range int64(60) {
		if err := s.AddSample(1, Sample{TS: base + i*2, CoresUsed: float64(i % 4), MemUsed: 100 * (i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	raw, bucket, err := s.Series(1, base, base+120, 1000, 6*3600)
	if err != nil || len(raw) != 60 || bucket != RawRes {
		t.Fatalf("raw series: %d points, bucket %d, %v", len(raw), bucket, err)
	}
	few, bucket, _ := s.Series(1, base, base+120, 10, 6*3600)
	if len(few) > 11 || bucket != 12 {
		t.Fatalf("bucketed series: %d points, bucket %d", len(few), bucket)
	}
	if err := s.Rollup(base+180, 24*3600, 14*24*3600); err != nil {
		t.Fatal(err)
	}
	rolled, bucket, _ := s.Series(1, base, base+180, 1000, 0)
	if len(rolled) != 2 || bucket != RollRes || rolled[0].CoresMax != 3 || rolled[0].MemMax != 3000 {
		t.Fatalf("rollups: %+v bucket %d", rolled, bucket)
	}
	if err := s.Rollup(base+2*24*3600, 24*3600, 14*24*3600); err != nil {
		t.Fatal(err)
	}
	raw, _, _ = s.Series(1, base, base+120, 1000, 6*3600)
	if len(raw) != 0 {
		t.Fatalf("raw samples older than a day should be gone, got %d", len(raw))
	}
}

func TestSettingsDefaults(t *testing.T) {
	s := open(t)
	got, err := s.GetSettings()
	if err != nil || got != DefaultSettings {
		t.Fatalf("%+v %v", got, err)
	}
	got.MemoryMarginPct = 50
	_ = s.SaveSettings(got)
	again, _ := s.GetSettings()
	if again.MemoryMarginPct != 50 || again.StarveLimit != DefaultSettings.StarveLimit {
		t.Fatalf("%+v", again)
	}
}
