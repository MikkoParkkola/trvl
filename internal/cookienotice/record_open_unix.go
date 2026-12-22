//go:build !windows

package cookienotice

import (
	"os"
	"path/filepath"
	"syscall"
)

// openRecord opens the record for reading without following a symlink and
// without waiting on a FIFO: a FIFO opens at once and a symlink fails, and the
// caller then checks the opened descriptor is a regular file.
func openRecord(path string) (*os.File, error) {
	// A fixed file under the state directory, not caller input: the explicit
	// Clean states that for the reader and satisfies gosec G304.
	return os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
