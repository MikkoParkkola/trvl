//go:build !windows

package telemetry

import (
	"os"
	"syscall"
)

// linkCount returns how many names the file had when readStateLinks first
// looked at it (before, the Lstat result). The open is bound to that same file
// by os.SameFile, so this is the count of the file being read. It is taken
// before the open on purpose: replacing or unlinking another name afterwards
// lowers the live count, which would let a linked file pass as unlinked.
func linkCount(_ *os.File, before os.FileInfo) (uint64, bool) {
	st, ok := before.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Nlink), true
}

// openNonblock keeps an open of a FIFO swapped in after a check from blocking.
const openNonblock = syscall.O_NONBLOCK

// ownedPrivate reports whether info belongs to this user and has none of the
// permission bits in mask (0o022: no group or other write; 0o077: no group or
// other access at all).
func ownedPrivate(info os.FileInfo, mask os.FileMode) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && info.Mode().Perm()&mask == 0
}
