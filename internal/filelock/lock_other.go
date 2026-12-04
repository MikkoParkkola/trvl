//go:build !unix && !windows

package filelock

import "os"

func tryLockFile(*os.File) (bool, error) { return false, ErrUnsupported }

func unlockFile(*os.File) {}
