package okf

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
)

// writeFileAtomic writes data to name via a temporary file in the same directory
// followed by os.Rename, so a crash mid-write cannot truncate or corrupt an
// existing file. The parent directory is created if necessary, so writing a
// concept at a deep path does not fail on a missing directory (§3). If name
// already exists its file mode is preserved; otherwise the file is created with
// mode 0644 masked by the process umask.
func writeFileAtomic(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("okf: create directory: %w", err)
	}

	var existingMode os.FileMode
	hasExisting := false
	if fi, err := os.Stat(name); err == nil {
		existingMode = fi.Mode().Perm()
		hasExisting = true
	}

	tmp, err := createTempFile(dir, "."+filepath.Base(name)+".tmp-")
	if err != nil {
		return fmt.Errorf("okf: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if hasExisting {
		if err := tmp.Chmod(existingMode); err != nil {
			tmp.Close()
			return fmt.Errorf("okf: chmod temp file: %w", err)
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("okf: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("okf: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("okf: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, name); err != nil {
		return fmt.Errorf("okf: rename temp file: %w", err)
	}
	return nil
}

// createTempFile creates a new file in dir with prefix and a random suffix,
// using mode 0644 so the OS applies the process umask.
func createTempFile(dir, prefix string) (*os.File, error) {
	for range 10000 {
		name := filepath.Join(dir, prefix+strconv.FormatUint(rand.Uint64(), 16))
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return nil, errors.New("exhausted temporary file names")
}
