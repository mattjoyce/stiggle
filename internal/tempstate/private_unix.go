//go:build unix

package tempstate

import (
	"errors"
	"io/fs"
	"syscall"
)

func private(info fs.FileInfo, uid int) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != uid {
		return errors.New("it belongs to a different user")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("other users have access to it")
	}
	return nil
}
