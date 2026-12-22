//go:build windows

package cookienotice

import (
	"io/fs"
	"os"
	"path/filepath"
)

// openRecord opens the record for reading. Windows has no no-follow open flag
// in the standard library, so a link or a device at the path is refused by a
// check on the path first; the swap between that check and the open stays open
// there (planting files in ~/.trvl already acts as the user).
func openRecord(path string) (*os.File, error) {
	// Fixed name inside the state directory; Clean spells that out (G304).
	clean := filepath.Clean(path)
	info, err := os.Lstat(clean)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: clean, Err: fs.ErrInvalid}
	}
	return os.Open(clean)
}
