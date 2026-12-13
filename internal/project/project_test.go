package project

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/zyros-dev/build-queue/internal/snapshot"
	"github.com/zyros-dev/build-queue/internal/store"
)

func TestManifestAndUpload(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh"), 0o700))
	must(os.Symlink("a.txt", filepath.Join(dir, "link")))

	m, err := Manifest(dir, []string{"a.txt", "run.sh", "link", "deleted.txt"})
	must(err)
	if len(m) != 3 || m["link"] != "link:a.txt" || m["run.sh"][len(m["run.sh"])-2:] != ":x" || m["a.txt"][len(m["a.txt"])-2:] != ":-" {
		t.Fatalf("%v", m)
	}

	var buf bytes.Buffer
	must(WriteUpload(&buf, dir, store.Config{Image: "i", Run: "r"}, m, []string{"a.txt", "link", "run.sh"}))
	tr := tar.NewReader(&buf)
	names := []string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		must(err)
		names = append(names, h.Name)
		if h.Name == "run.sh" && h.Mode != 0o755 {
			t.Errorf("run.sh should stay executable, mode %o", h.Mode)
		}
		if h.Name == "link" && (h.Typeflag != tar.TypeSymlink || h.Linkname != "a.txt") {
			t.Errorf("link should stay a link: %+v", h)
		}
	}
	if len(names) != 4 || names[0] != snapshot.MetaName {
		t.Fatalf("%v", names)
	}
}

func TestInitAndLoad(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Fatal("loading without a config should fail")
	}
	c, err := Init(dir)
	if err != nil || c.Workspace != filepath.Base(dir) {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Init(dir); err == nil {
		t.Fatal("init must not overwrite an existing config")
	}
	got, err := Load(dir)
	if err != nil || got.Image != c.Image || got.CPUs != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}
