//go:build windows

package tempstate

import (
	"os"
	"syscall"
)

// tryLock gives nil if a different process has the lock. A file that is open
// with no share mode cannot be opened again.
func tryLock(path string) *os.File {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil
	}
	return os.NewFile(uintptr(handle), path)
}
