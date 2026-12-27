package every

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 2, 3, 4, 5, 600, time.UTC)

const second = time.Second

func state(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "state")
}

func check(t *testing.T, dir, key string, at time.Duration, wantSend, wantErr bool) {
	t.Helper()
	send, err := Allow(dir, key, 10*second, start.Add(at))
	if send != wantSend || (err != nil) != wantErr {
		t.Errorf("Allow(%q) at %v = %v, %v; want send %v, error %v", key, at, send, err, wantSend, wantErr)
	}
}

func onlyFile(t *testing.T, dir string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v, want one", files, err)
	}
	return files[0]
}

func TestRate(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "a", 0, true, false)
	check(t, dir, "a", 0, false, false)
	check(t, dir, "a", 9*second, false, false)
	// A refused send does not move the time.
	check(t, dir, "a", 10*second, true, false)
	check(t, dir, "a", 19*second, false, false)
}

func TestKeys(t *testing.T) {
	t.Parallel()
	dir := state(t)
	for _, key := range []string{"a", "A", "", "../../x", "con", "a\x00b", "http://box/?*:|\"<>", string(make([]byte, 5000))} {
		check(t, dir, key, 0, true, false)
		check(t, dir, key, second, false, false)
	}
}

func TestClockWentBack(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "a", time.Hour, true, false)
	check(t, dir, "a", 0, true, false)
	check(t, dir, "a", second, false, false)
}

func TestDamagedFile(t *testing.T) {
	t.Parallel()
	for _, content := range []string{"", "rubbish", "2026-01-02T03:04:05Z and more"} {
		dir := state(t)
		check(t, dir, "a", 0, true, false)
		if err := os.WriteFile(onlyFile(t, dir), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		check(t, dir, "a", second, true, true)
		check(t, dir, "a", 2*second, false, false)
	}
}

func TestDirectoryInPlaceOfFile(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "a", 0, true, false)
	path := onlyFile(t, dir)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	check(t, dir, "a", second, true, true)
	check(t, dir, "a", 2*second, true, true)
	onlyFile(t, dir) // no temporary file stays
}

func TestNoDirectory(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{file, filepath.Join(file, "below"), filepath.Join(t.TempDir(), "a", "b")} {
		check(t, dir, "a", 0, true, true)
		check(t, dir, "a", second, true, true)
	}
}

func TestAtTheSameTime(t *testing.T) {
	t.Parallel()
	dir := state(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 50 {
				if _, err := Allow(dir, "a", second, start.Add(time.Duration(i)*second)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	onlyFile(t, dir)
}

func TestCleanup(t *testing.T) {
	t.Parallel()
	dir := state(t)
	check(t, dir, "old", 0, true, false)
	old := onlyFile(t, dir)
	left := filepath.Join(dir, tempPrefix+"left")
	foreign := filepath.Join(dir, "foreign")
	for _, path := range []string{left, foreign} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{old, left, foreign} {
		if err := os.Chtimes(path, start, start); err != nil {
			t.Fatal(err)
		}
	}
	// A key that exists does not start a cleanup.
	check(t, dir, "old", maxAge+time.Hour, true, false)
	if _, err := os.Stat(left); err != nil {
		t.Errorf("cleaned for a key that exists: %v", err)
	}
	if err := os.Chtimes(old, start, start); err != nil {
		t.Fatal(err)
	}

	check(t, dir, "new", maxAge+time.Hour, true, false)
	for path, want := range map[string]bool{old: false, left: false, foreign: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
}

func TestDefaultDirectory(t *testing.T) {
	t.Parallel()
	if dir := Dir(); filepath.Dir(dir) != filepath.Clean(os.TempDir()) {
		t.Errorf("Dir() = %q, want a directory below %q", dir, os.TempDir())
	}
}
