//go:build !unix && !windows

package filelock

import (
	"errors"
	"os"
)

// ErrUnsupported is returned where no inter-process file lock exists, so
// callers that need exclusion fail closed instead of writing unguarded.
var ErrUnsupported = errors.New("filelock: no inter-process file lock on this platform")

func tryLockFile(*os.File) (bool, error) { return false, ErrUnsupported }

func unlockFile(*os.File) {}
