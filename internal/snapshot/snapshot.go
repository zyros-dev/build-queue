// Package snapshot describes a project's files as a manifest (path to content
// hash) and works out what has to change to turn one manifest into another.
package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Manifest maps a slash-separated relative path to "<sha256>:<x|->" where x
// marks an executable file.
type Manifest map[string]string

// MetaName is the first entry of an upload: JSON with the config and manifest.
const MetaName = ".bq-meta.json"

// ID is a short stable hash of the whole manifest.
func ID(m Manifest) string {
	paths := make([]string, 0, len(m))
	for p := range m {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		fmt.Fprintf(h, "%s\x00%s\n", p, m[p])
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// Need lists the paths in want whose content differs from have, sorted.
func Need(have, want Manifest) []string {
	out := []string{}
	for p, v := range want {
		if have[p] != v {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Gone lists the paths in have that are absent from want, sorted.
func Gone(have, want Manifest) []string {
	out := []string{}
	for p := range have {
		if _, ok := want[p]; !ok {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// ErrUnsafePath is returned for paths that could escape the workspace.
var ErrUnsafePath = errors.New("unsafe path")

// CheckPath rejects absolute paths, parent references and odd characters.
func CheckPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\x00\n\\") || path.Clean(p) != p || p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return fmt.Errorf("%w: %q", ErrUnsafePath, p)
	}
	return nil
}

// Check validates every path in the manifest.
func Check(m Manifest) error {
	for p := range m {
		if err := CheckPath(p); err != nil {
			return err
		}
	}
	return nil
}
