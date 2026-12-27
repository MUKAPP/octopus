//go:build !windows

package db

import (
	"fmt"
	"os"
	"path/filepath"
)

func replaceCompactedSQLite(source, target string) (bool, error) {
	if err := os.Rename(source, target); err != nil {
		return false, fmt.Errorf("replace database file: %w", err)
	}
	if err := syncSQLiteDirectory(filepath.Dir(target)); err != nil {
		return true, fmt.Errorf("database replaced but directory sync failed: %w", err)
	}
	return true, nil
}

func syncSQLiteDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open database directory for sync: %w", err)
	}
	if err = dir.Sync(); err != nil {
		_ = dir.Close()
		return fmt.Errorf("sync database directory: %w", err)
	}
	if err = dir.Close(); err != nil {
		return fmt.Errorf("close database directory: %w", err)
	}
	return nil
}
