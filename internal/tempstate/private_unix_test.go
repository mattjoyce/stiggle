//go:build unix

package tempstate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDifferentOwner(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "private")
	if _, err := OpenDir(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := private(info, os.Getuid()+1); err == nil {
		t.Error("a directory of a different user was accepted")
	}
}
