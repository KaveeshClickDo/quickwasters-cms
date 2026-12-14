package storage

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Private keeps the files only signed-in staff may see: the photos and videos
// customers send with an enquiry. They're written to a directory outside the
// website's folder (PRIVATE_DIR), under random names, and no route serves them
// to visitors.
type Private struct {
	Root string
}

// errBadName: a name must be a relative, slash-separated path with no "..".
var errBadName = errors.New("storage: bad private file name")

func (p Private) path(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != name || strings.HasPrefix(name, "..") {
		return "", errBadName
	}
	return filepath.Join(p.Root, filepath.FromSlash(name)), nil
}

// Put writes everything r holds to the file name ("enquiries/2026/12/a1b2.jpg")
// and returns how many bytes it wrote. A file that is there already isn't
// overwritten.
func (p Private) Put(name string, r io.Reader) (int64, error) {
	full, err := p.path(name)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(full)
		return 0, err
	}
	return n, nil
}

// Delete removes the file name; one that isn't there counts as done.
func (p Private) Delete(name string) error {
	full, err := p.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
