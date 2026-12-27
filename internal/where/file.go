package where

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/mattjoyce/stiggle/internal/name"
)

const fileName = ".stiggle"

// maxFile is much more than a name needs. A file can be huge.
const maxFile = 1024

// realDir follows symbolic links, so that each route to a directory gives the
// same names.
func realDir(dir string) string {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	return real
}

// projectDir gives the nearest directory with a .stiggle entry, or the work
// directory. It looks above the real path first, which finds the project from a
// link into it. Then it looks above the path as given, which finds the project
// from a linked subdirectory that leads out of it.
//
// Any entry with that name ends the search, also a broken one: a file further
// up belongs to a different project, and its tab would be the wrong place.
func projectDir(real, given string) string {
	for _, start := range []string{real, given} {
		for dir := start; ; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(dir, fileName)); err == nil {
				return realDir(dir)
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return real
}

// readTab gives the first line with text. It gives no tab and no warning if
// there is no file, and no tab and a warning if the file cannot be used.
func readTab(path string) (tab, warning string) {
	unusable := func(problem, action string) (string, string) {
		return "", fmt.Sprintf("The file %q %s, so it does not set the tab; %s.", path, problem, action)
	}
	const rewrite = "write the tab name in it with 'stiggle use <tab>' in its directory"

	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return "", ""
	}
	// Look before the open: to open a FIFO waits for a writer.
	info, err := os.Stat(path)
	if err != nil {
		return unusable("cannot be read", "correct or remove it")
	}
	if !info.Mode().IsRegular() {
		return unusable("is not a regular file", "remove it, then "+rewrite)
	}
	data, err := readStart(path)
	if err != nil {
		return unusable("cannot be read", "correct its permissions or remove it")
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) && len(data) <= maxFile {
		return unusable("is not plain UTF-8 text", rewrite)
	}

	text := strings.TrimPrefix(string(data), "\ufeff")
	for text != "" {
		line, rest, ended := strings.Cut(text, "\n")
		if !ended && len(data) > maxFile {
			return unusable("has no short line with a name", rewrite)
		}
		if line = strings.TrimSpace(line); line != "" {
			if _, _, err := name.Tab(line); err != nil {
				return unusable("has no character that a tab name can have", rewrite)
			}
			return line, ""
		}
		text = rest
	}
	return unusable("is empty", rewrite)
}

// readStart reads one byte more than maxFile, to show that there is more.
func readStart(path string) (data []byte, err error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return io.ReadAll(io.LimitReader(f, maxFile+1))
}

// Use writes the corrected tab name to the .stiggle file in the work directory,
// and gives that name. If it fails, an old file stays as it was.
func Use(workDir, tab string) (saved string, warnings []string, err error) {
	saved, warnings, err = name.Tab(strings.TrimSpace(tab))
	if err != nil {
		return "", nil, err
	}
	if !filepath.IsAbs(workDir) {
		return "", warnings, errors.New("cannot write .stiggle because the work directory is not known; " +
			"go to a directory that exists and try again")
	}
	path := filepath.Join(workDir, fileName)
	if err := replace(path, saved+"\n"); err != nil {
		return "", warnings, fmt.Errorf("cannot write %q; make sure that you can write to the directory "+
			"and that .stiggle is not a directory: %w", path, err)
	}
	return saved, warnings, nil
}

// replace puts a complete new file in the place of the old one. A symbolic link
// is replaced, not followed.
func replace(path, content string) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), fileName+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name()) // the first error is the useful one
		}
	}()
	_, err = f.WriteString(content)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	// Other users of a shared project must be able to read the file.
	if err = os.Chmod(f.Name(), 0o644); err != nil { //nolint:gosec // a shared project file, not a secret
		return err
	}
	return os.Rename(f.Name(), path)
}
