package okf

import (
	"fmt"
	"os"
	"path/filepath"
)

// writeFileAtomic writes data to name via a temporary file in the same directory
// followed by os.Rename, so a crash mid-write cannot truncate or corrupt an
// existing file. The parent directory is created if necessary, so writing a
// concept at a deep path does not fail on a missing directory (§3).
func writeFileAtomic(name string, data []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("okf: create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(name)+".tmp-*")
	if err != nil {
		return fmt.Errorf("okf: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("okf: write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("okf: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, name); err != nil {
		return fmt.Errorf("okf: rename temp file: %w", err)
	}
	return nil
}
