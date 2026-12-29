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

func TestLockInSequence(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "lock")
	// A process that was killed left this place. It must hold nobody.
	if err := os.WriteFile(path+".00000000000000000001-1", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first, ok := Lock(ctx, path)
	if !ok {
		t.Fatal("the place of a killed process holds the lock")
	}
	const waiters = 8
	order := make(chan int, waiters)
	for i := range waiters {
		go func() {
			unlock, _ := Lock(ctx, path)
			order <- i
			unlock()
		}()
		for { // Wait until it has its place.
			if places, _ := filepath.Glob(path + ".*"); len(places) == i+1 {
				break
			}
			if ctx.Err() != nil {
				t.Fatal("a process that waits has no place")
			}
			time.Sleep(time.Millisecond)
		}
	}
	first()
	for i := range waiters {
		if got := <-order; got != i {
			t.Errorf("waiter %d got the lock at position %d", got, i)
		}
	}
}

func TestLockThatIsNotPossible(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	unlock, ok := Lock(ctx, filepath.Join(t.TempDir(), "missing", "lock"))
	unlock()
	if ok || ctx.Err() != nil {
		t.Errorf("Lock = %t, context %v, want an answer at once", ok, ctx.Err())
	}
}
