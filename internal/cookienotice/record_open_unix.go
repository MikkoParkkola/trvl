//go:build !windows

package cookienotice

import (
	"os"
	"syscall"
)

// openRecord opens the record for reading without following a symlink and
// without waiting on a FIFO: a FIFO opens at once and a symlink fails, and the
// caller then checks the opened descriptor is a regular file.
func openRecord(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
