// Package project reads a project folder on the user's machine: its .bq.json,
// its file list, and the upload sent to the server.
package project

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/zyros-dev/build-queue/internal/snapshot"
	"github.com/zyros-dev/build-queue/internal/store"
)

// ConfigName is the per-project config file.
const ConfigName = ".bq.json"

// Config is the content of .bq.json.
type Config struct {
	Workspace string `json:"workspace"`
	store.Config
}

// Load reads .bq.json from dir.
func Load(dir string) (Config, error) {
	var c Config
	raw, err := os.ReadFile(filepath.Join(dir, ConfigName))
	if errors.Is(err, os.ErrNotExist) {
		return c, fmt.Errorf("no %s here; run `bq init` first", ConfigName)
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("%s: %w", ConfigName, err)
	}
	if c.Workspace == "" || c.Image == "" || c.Run == "" {
		return c, fmt.Errorf("%s needs workspace, image and run", ConfigName)
	}
	return c, nil
}

// Init writes a starter .bq.json into dir and returns it.
func Init(dir string) (Config, error) {
	path := filepath.Join(dir, ConfigName)
	if _, err := os.Stat(path); err == nil {
		return Config{}, fmt.Errorf("%s already exists", ConfigName)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Config{}, err
	}
	c := Config{Workspace: filepath.Base(abs), Config: store.Config{
		Image: "ubuntu:24.04", Run: "echo 'set \"run\" in .bq.json to your build command'", CPUs: 2,
		Cache: []string{}, Artifacts: []string{}}}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return c, err
	}
	return c, os.WriteFile(path, append(raw, '\n'), 0o644) // #nosec G306 -- a project file meant to be committed
}

// Files lists the project's files: what git tracks plus untracked files that
// are not ignored. Outside a git repository it is every file under dir.
func Files(dir string) ([]string, error) {
	cmd := exec.Command("git", "-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard") // #nosec G204 -- fixed git arguments; dir is the user's own folder
	out, err := cmd.Output()
	if err != nil {
		return walk(dir)
	}
	files := []string{}
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, string(f))
		}
	}
	return files, nil
}

func walk(dir string) ([]string, error) {
	files := []string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files, err
}

// Manifest hashes the listed files. Files that no longer exist are left out.
func Manifest(dir string, files []string) (snapshot.Manifest, error) {
	m := snapshot.Manifest{}
	for _, rel := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return nil, err
			}
			m[rel] = "link:" + target
		case info.Mode().IsRegular():
			sum, err := hashFile(p)
			if err != nil {
				return nil, err
			}
			flag := "-"
			if info.Mode()&0o111 != 0 {
				flag = "x"
			}
			m[rel] = sum + ":" + flag
		}
	}
	return m, nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p) // #nosec G304 -- the user's own project file
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// WriteUpload writes the tar the server expects: the meta entry, then the
// needed files.
func WriteUpload(w io.Writer, dir string, cfg store.Config, m snapshot.Manifest, need []string) error {
	tw := tar.NewWriter(w)
	meta, err := json.Marshal(map[string]any{"config": cfg, "manifest": m})
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: snapshot.MetaName, Mode: 0o600, Size: int64(len(meta)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(meta); err != nil {
		return err
	}
	for _, rel := range need {
		if err := addFile(tw, dir, rel, m[rel]); err != nil {
			return err
		}
	}
	return tw.Close()
}

func addFile(tw *tar.Writer, dir, rel, entry string) error {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if target, ok := strings.CutPrefix(entry, "link:"); ok {
		return tw.WriteHeader(&tar.Header{Name: rel, Typeflag: tar.TypeSymlink, Linkname: target, Mode: 0o777})
	}
	f, err := os.Open(p) // #nosec G304 -- the user's own project file
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	mode := int64(0o644)
	if strings.HasSuffix(entry, ":x") {
		mode = 0o755
	}
	if err := tw.WriteHeader(&tar.Header{Name: rel, Typeflag: tar.TypeReg, Mode: mode, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, info.Size())
	return err
}
