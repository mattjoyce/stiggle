//go:build windows

package tempstate

import "syscall"

// tryLock gives nil if a different process has the lock. A file that is open
// with no share mode cannot be opened again.
func tryLock(path string) (unlock func()) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil
	}
	return func() { _ = syscall.CloseHandle(handle) }
}
