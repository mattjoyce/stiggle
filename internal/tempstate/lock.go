package tempstate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errLocked = errors.New("a different process has the lock")

// Lock waits until this process has the lock on path, or until ctx ends.
// Processes get the lock in the sequence in which they called Lock, as far as
// the clock and the file system tell it. This is best effort: a clock that goes
// back can change the sequence, but two processes never have the lock. The system
// releases the lock when the process ends, also when it is killed. The file
// stays. ok is false without a lock, and unlock is then safe to call.
//
// Files with the name of path, a point and more are the queue. Each process
// that waits has a lock on its own file, so one that was killed holds nobody.
func Lock(ctx context.Context, path string) (unlock func(), ok bool) {
	place := fmt.Sprintf("%s.%020d-%d", path, time.Now().UnixNano(), os.Getpid())
	if leave, err := tryLock(place); err == nil {
		defer func() {
			leave()
			_ = os.Remove(place)
		}()
	}
	for {
		if isFirst(path, place) {
			unlock, err := tryLock(path)
			if err == nil {
				return unlock, true
			}
			if !errors.Is(err, errLocked) {
				return func() {}, false // To wait would not help.
			}
		}
		select {
		case <-ctx.Done():
			return func() {}, false
		case <-time.After(3 * time.Millisecond):
		}
	}
}

// isFirst tells if no process with an earlier place waits. It removes the
// places of processes that were killed.
func isFirst(path, place string) bool {
	entries, err := os.ReadDir(filepath.Dir(path)) // They are in the sequence of their names.
	if err != nil {
		return true
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), filepath.Base(path)+".") {
			continue
		}
		if entry.Name() >= filepath.Base(place) {
			return true
		}
		other := filepath.Join(filepath.Dir(path), entry.Name())
		leave, err := tryLock(other)
		if errors.Is(err, errLocked) {
			return false
		}
		if err == nil {
			leave()
			_ = os.Remove(other)
		}
	}
	return true
}
