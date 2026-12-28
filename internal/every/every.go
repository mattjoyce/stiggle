// Package every keeps the time of the last send, for the --every option
// (SPEC.md section 9.3). Each key has one empty file, and the modification time
// of the file is the time of the last send. Thus there is no content to damage,
// and no file to replace: Windows does not permit that while a different process
// has the file open.
package every

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattjoyce/stiggle/internal/tempstate"
)

const (
	suffix = ".last"
	// maxAge is when a file that no send touched is removed.
	maxAge = 7 * 24 * time.Hour
)

// Dir gives the default directory of this user below the temporary directory.
func Dir() string {
	return tempstate.Dir("stiggle-every")
}

// Allow says whether to send now. It is false if the last recorded send for the
// key was less than every before now. Otherwise it records now before the send,
// so that a server that hangs is not tried on each step of a loop.
//
// A problem with the files never stops an update: send is then true, and the
// error is a warning for the writer. Two processes at the same time can both
// send.
func Allow(dir, key string, every time.Duration, now time.Time) (send bool, err error) {
	if _, err := tempstate.OpenDir(dir); err != nil {
		return true, fmt.Errorf("--every has no effect because %q cannot be used; remove it: %w", dir, err)
	}
	path := filepath.Join(dir, tempstate.Key(key)+suffix)

	info, err := os.Lstat(path)
	isNew := errors.Is(err, fs.ErrNotExist)
	if err == nil {
		if last := info.ModTime(); info.Mode().IsRegular() && !last.After(now) && now.Sub(last) < every {
			return false, nil
		}
		if !info.Mode().IsRegular() {
			err = errors.New("it is not a regular file")
		}
	} else if isNew {
		err = create(path)
	}
	if err == nil {
		err = os.Chtimes(path, now, now)
	}
	if err != nil {
		return true, fmt.Errorf("--every cannot record this send in %q; remove that directory: %w", dir, err)
	}
	// Only a new key makes the directory larger, so only then is it cleaned.
	if isNew {
		clean(dir, now)
	}
	return true, nil
}

func create(path string) error {
	f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// clean removes old files. It is best effort: a failure costs only some space.
func clean(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), suffix) {
			continue
		}
		if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}
