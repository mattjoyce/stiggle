package where

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mattjoyce/stiggle/internal/name"
)

func TestUse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, tc := range []struct {
		tab, want string
		warnings  int
	}{
		{"a.b", "a.b", 0},
		{" My_Tab \n", "my-tab", 1},
	} {
		saved, warnings, err := Use(dir, tc.tab)
		if err != nil || saved != tc.want || len(warnings) != tc.warnings {
			t.Fatalf("Use(%q) = %q, %q, %v", tc.tab, saved, warnings, err)
		}
		checkFile(t, dir, tc.want+"\n")
		if got, w := find(dir, nil); got.Tab != tc.want || len(w) != 0 {
			t.Errorf("Find after Use: %+v, %q", got, w)
		}
	}

	var empty *name.EmptyError
	if _, _, err := Use(dir, "é"); !errors.As(err, &empty) {
		t.Errorf("error = %v, want an EmptyError", err)
	}
	checkFile(t, dir, "my-tab\n")
	if _, _, err := Use("", "a"); err == nil {
		t.Error("Use with no work directory must fail, not write in the temporary directory")
	}
}

// checkFile also shows that no temporary file stays.
func checkFile(t *testing.T, dir, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil || string(data) != want {
		t.Errorf("file = %q, %v, want %q", data, err, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("entries = %v, %v, want only the file", entries, err)
	}
}

func TestUseOverADirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, dir, fileName, "keep")
	if _, _, err := Use(dir, "a"); err == nil {
		t.Fatal("want an error")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Errorf("entries = %v, %v", entries, err)
	}
}

func skipIfModesDoNotStop(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file mode does not stop access on Windows or for root")
	}
}

func TestUseKeepsTheOldFile(t *testing.T) {
	t.Parallel()
	skipIfModesDoNotStop(t)
	dir := t.TempDir()
	setFile(t, dir, "old\n")
	chmod(t, dir, 0o500)
	if _, _, err := Use(dir, "new"); err == nil {
		t.Fatal("want an error")
	}
	checkFile(t, dir, "old\n")
}

func TestUnreadableFile(t *testing.T) {
	t.Parallel()
	skipIfModesDoNotStop(t)
	dir := makeDir(t, t.TempDir(), "broken")
	setFile(t, dir, "secret\n")
	chmod(t, filepath.Join(dir, fileName), 0)
	checkUnusable(t, "unreadable", dir, "broken")
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	// The temporary directory could not be removed otherwise.
	t.Cleanup(func() { _ = os.Chmod(path, info.Mode().Perm()) })
}
