//go:build linux || darwin

package where

import (
	"path/filepath"
	"syscall"
	"testing"
)

// If Find opens the FIFO, this test does not end.
func TestFIFO(t *testing.T) {
	t.Parallel()
	dir := makeDir(t, t.TempDir(), "broken")
	if err := syscall.Mkfifo(filepath.Join(dir, fileName), 0o600); err != nil {
		t.Fatal(err)
	}
	checkUnusable(t, "FIFO", dir, "broken")
}
