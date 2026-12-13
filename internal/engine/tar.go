package engine

import (
	"archive/tar"
	"errors"
	"io"
	"os"
)

// tarNames lists the file names stored in a tar file. A missing file is an
// empty list.
func tarNames(path string) (map[string]bool, error) {
	out := map[string]bool{}
	f, err := os.Open(path) // #nosec G304 -- path is built from a job id
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out[h.Name] = true
	}
}
