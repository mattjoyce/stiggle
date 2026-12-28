//go:build linux || darwin

package store

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

// If Open opens the FIFO, this test does not end.
func TestFIFO(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(t.Context(), path); !errors.Is(err, errNotAFile) {
		t.Errorf("Open = %v", err)
	}
}
