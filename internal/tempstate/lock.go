package tempstate

import (
	"context"
	"time"
)

// Lock waits until this process has the lock on path, or until ctx ends. The
// system releases the lock when the process ends, also when it is killed. The
// file stays. ok is false without a lock, and unlock is then safe to call.
func Lock(ctx context.Context, path string) (unlock func(), ok bool) {
	for {
		if file := tryLock(path); file != nil {
			return func() { _ = file.Close() }, true
		}
		select {
		case <-ctx.Done():
			return func() {}, false
		case <-time.After(3 * time.Millisecond):
		}
	}
}
