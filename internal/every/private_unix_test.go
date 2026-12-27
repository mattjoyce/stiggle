//go:build unix

package every

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDirectoryIsPrivate(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "a", 0, true, false)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
	if err := private(info, os.Getuid()+1); err == nil {
		t.Error("a directory of a different user was accepted")
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	check(t, dir, "a", second, true, true)
}

func TestNoWriteThroughLinks(t *testing.T) {
	t.Parallel()
	target := state(t) // private, so only the link is wrong with it
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, dirLink); err != nil {
		t.Fatal(err)
	}
	check(t, dirLink, "a", 0, true, true)
	if files, err := os.ReadDir(target); err != nil || len(files) != 0 {
		t.Errorf("written through the link: %v, %v", files, err)
	}

	dir := state(t)
	check(t, dir, "a", 0, true, false)
	path := onlyFile(t, dir)
	// A fresh time: to read through the link would refuse the send.
	victim := filepath.Join(target, "victim")
	if err := os.WriteFile(victim, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(victim, start, start); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	check(t, dir, "a", second, true, true)
	if info, err := os.Stat(victim); err != nil || !info.ModTime().Equal(start) {
		t.Errorf("the time of the link target changed: %v, %v", info, err)
	}
}

// If Allow opens the FIFO, this test does not end.
func TestFIFOInPlaceOfFile(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "a", 0, true, false)
	path := onlyFile(t, dir)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip(err)
	}
	check(t, dir, "a", second, true, true)
}
