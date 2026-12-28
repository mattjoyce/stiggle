package tempstate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const lockHelper = "STIGGLE_TEST_LOCK"

// TestMain is also the program that holds a lock until it is killed.
func TestMain(m *testing.M) {
	if os.Getenv(lockHelper) != "" {
		if _, ok := Lock(context.Background(), "lock"); ok {
			_, _ = os.Stdout.WriteString("locked")
		}
		time.Sleep(time.Minute)
	}
	os.Exit(m.Run())
}

func TestLockOfAKilledProcess(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	other := exec.CommandContext(t.Context(), os.Args[0])
	other.Env = append(os.Environ(), lockHelper+"=yes")
	other.Dir = dir
	out, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Read(make([]byte, 6)); err != nil {
		t.Fatal(err)
	}

	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if unlock, ok := Lock(short, path); ok {
		unlock()
		t.Error("two processes have the lock")
	}
	if err := other.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = other.Wait()
	long, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	unlock, ok := Lock(long, path)
	if !ok {
		t.Fatal("a killed process keeps the lock")
	}
	unlock()
	unlock, ok = Lock(long, path)
	unlock()
	if !ok {
		t.Error("the lock was not released")
	}
}
