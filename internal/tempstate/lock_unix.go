//go:build unix

package tempstate

import (
	"os"
	"path/filepath"
	"syscall"
)

// tryLock gives nil if a different process has the lock.
func tryLock(path string) *os.File {
	file, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = file.Close()
		return nil
	}
	return file
}
