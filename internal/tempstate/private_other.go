//go:build !unix

package tempstate

import "io/fs"

// Windows has no owner and mode of this kind. Its temporary directory is in the
// profile of the user.
func private(fs.FileInfo, int) error { return nil }
