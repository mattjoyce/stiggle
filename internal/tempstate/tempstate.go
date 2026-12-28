// Package tempstate provides private directories and file keys for client state
// shared by separate invocations.
package tempstate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Dir gives a named directory for this user below the temporary directory.
func Dir(name string) string {
	if uid := os.Getuid(); uid >= 0 { // Windows has none, and a temp directory for each user.
		name += "-" + strconv.Itoa(uid)
	}
	return filepath.Join(os.TempDir(), name)
}

// Key gives a path component for an arbitrary string without using its text.
func Key(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// OpenDir makes a private directory if necessary. It refuses links and
// directories that other users can access. It reports whether it made the directory.
func OpenDir(dir string) (bool, error) {
	err := os.Mkdir(dir, 0o700)
	created := err == nil
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return false, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("it is not a directory")
	}
	if err := private(info, os.Getuid()); err != nil {
		return false, err
	}
	return created, nil
}
