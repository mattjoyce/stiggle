// Package every keeps the time of the last send, for the --every option
// (SPEC.md section 9.3). Each key has one small file.
package every

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	suffix     = ".last"
	tempPrefix = "tmp-"
	// maxAge is when a file that no send touched is removed.
	maxAge = 7 * 24 * time.Hour
	// tries covers Windows, where a file cannot be replaced while a different
	// process has it open. That lasts a very short time.
	tries = 5
)

// Dir gives the default directory of this user below the temporary directory.
func Dir() string {
	dir := "stiggle-every"
	if uid := os.Getuid(); uid >= 0 { // Windows has none, and a temp directory for each user
		dir += "-" + strconv.Itoa(uid)
	}
	return filepath.Join(os.TempDir(), dir)
}

// Allow says whether to send now. It is false if the last recorded send for the
// key was less than every before now. Otherwise it records now before the send,
// so that a server that hangs is not tried on each step of a loop.
//
// A problem with the files never stops an update: send is then true, and the
// error is a warning for the writer. Two processes at the same time can both
// send.
func Allow(dir, key string, every time.Duration, now time.Time) (send bool, err error) {
	if err := prepare(dir); err != nil {
		return true, fmt.Errorf("--every has no effect because %q cannot be used; remove it: %w", dir, err)
	}
	sum := sha256.Sum256([]byte(key))
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+suffix)

	last, readErr := read(path)
	isNew := errors.Is(readErr, fs.ErrNotExist)
	if isNew {
		readErr = nil
	} else if readErr == nil && !last.After(now) && now.Sub(last) < every {
		return false, nil
	}

	if err := write(path, now); err != nil {
		// A different process can have written it at the same moment.
		if other, e := read(path); e != nil || now.Sub(other).Abs() >= every {
			return true, fmt.Errorf("--every cannot record this send in %q; remove that directory: %w", dir, err)
		}
	}
	// Only a new key makes the directory larger, so only then is it cleaned.
	if isNew {
		clean(dir, now)
	}
	if readErr != nil {
		return true, fmt.Errorf("--every could not read the time of the last send, so it sends; "+
			"if this occurs again, remove %q: %w", path, readErr)
	}
	return true, nil
}

// prepare makes the directory and makes sure that no different user can change
// what is in it.
func prepare(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("it is not a directory")
	}
	return private(info, os.Getuid())
}

func read(path string) (last time.Time, err error) {
	err = retry(func() error {
		last, err = readOnce(path)
		return err
	})
	return last, err
}

func readOnce(path string) (last time.Time, err error) {
	// Look before the open: to open a FIFO waits for a writer.
	info, err := os.Lstat(path)
	if err != nil {
		return last, err
	}
	if !info.Mode().IsRegular() {
		return last, errors.New("it is not a regular file")
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return last, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	data, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return last, err
	}
	return time.Parse(time.RFC3339Nano, string(data))
}

// write replaces the file in one step. It does not write through a link, and a
// reader never sees half a file.
func write(path string, now time.Time) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix+"*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name()) // the first error is the useful one
		}
	}()
	_, err = f.WriteString(now.Format(time.RFC3339Nano))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return retry(func() error { return os.Rename(f.Name(), path) })
}

func retry(do func() error) error {
	err := do()
	for i := 1; i < tries && err != nil && !errors.Is(err, fs.ErrNotExist); i++ {
		time.Sleep(time.Millisecond)
		err = do()
	}
	return err
}

// clean removes old files. It is best effort: a failure costs only some space.
func clean(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		n := entry.Name()
		if !strings.HasSuffix(n, suffix) && !strings.HasPrefix(n, tempPrefix) {
			continue
		}
		if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > maxAge {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}
