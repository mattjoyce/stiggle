//go:build unix

package tempstate

import "syscall"

// tryLock gives nil if a different process has the lock.
func tryLock(path string) (unlock func()) {
	file, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(file, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		_ = syscall.Close(file)
		return nil
	}
	return func() { _ = syscall.Close(file) }
}
