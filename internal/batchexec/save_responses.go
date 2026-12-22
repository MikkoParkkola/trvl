package batchexec

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
)

// saveResponsesEnv names a directory that keeps every response body this
// client reads, for diagnosing a live run after the fact (MIK-11488). It is a
// hidden developer switch: off unless set, never created by trvl, and it
// never changes what a search prints or returns.
const saveResponsesEnv = "TRVL_SAVE_RESPONSES"

// redProofSaveOff makes the save a no-op for the red-proof head only; the
// next commit removes it.
const redProofSaveOff = true

// saveResponsesUnsupported is said once: on Windows a 0600 mode does not make
// a file owner-only, so nothing is saved there.
var saveResponsesUnsupported sync.Once

// saveResponse writes body to the TRVL_SAVE_RESPONSES directory as one 0600
// file named by UTC time and the URL's log hash (the url# of the -v log);
// partial marks bytes read before the body broke off. Only the body is
// written, never request headers or cookies. A failed write leaves no file
// and is one stderr line; the search goes on.
func saveResponse(rawURL string, body []byte, partial bool) {
	dir := os.Getenv(saveResponsesEnv)
	if dir == "" {
		return
	}
	if runtime.GOOS == "windows" {
		saveResponsesUnsupported.Do(func() {
			fmt.Fprintf(os.Stderr, "trvl: %s: not supported on Windows; nothing saved\n", saveResponsesEnv)
		})
		return
	}
	suffix := ".body"
	if partial {
		suffix = ".partial.body"
	}
	base := time.Now().UTC().Format("20060102T150405.000000000Z") + "-" + strings.TrimPrefix(logredact.URL(rawURL), "url#")
	if err := writeInside(dir, base, suffix, body); err != nil {
		// %q keeps the line one line whatever the directory name holds.
		fmt.Fprintf(os.Stderr, "trvl: %s: response not saved: %q\n", saveResponsesEnv, err.Error())
	}
}

// writeInside writes body inside dir only (os.Root). The directory must be
// owner-only (no group or other mode bits): a file's own 0600 does not keep
// out access a shared directory grants. The bytes go to a staging file first
// and are linked to the final name only after the write and close succeed; a
// link never replaces an existing file, so a name taken in the same clock
// tick gets -1, -2, ... instead.
func writeInside(dir, base, suffix string, body []byte) error {
	if redProofSaveOff {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("%s must be a directory only its owner can open (chmod 700), mode is %v", dir, info.Mode().Perm())
	}
	staging := "." + base + suffix + ".staging"
	f, err := root.OpenFile(staging, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	// A restrictive umask could have taken bits off; the file is 0600 exactly.
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.Write(body)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	for i := 0; err == nil && i < 10; i++ {
		name := base + suffix
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", base, i, suffix)
		}
		if err = root.Link(staging, name); errors.Is(err, fs.ErrExist) {
			err = nil
			if i == 9 {
				err = fmt.Errorf("%s%s: ten names already taken", base, suffix)
			}
			continue
		}
		break
	}
	if rerr := root.Remove(staging); rerr != nil && err == nil {
		err = fmt.Errorf("staging file left behind: %w", rerr)
	}
	return err
}

// readAndSave reads a response body exactly as the client always has (at
// most 10 MiB) and, when TRVL_SAVE_RESPONSES is set, keeps what it read: the
// whole body, or the bytes before a broken read as a partial file, since
// those can still tell a refusal.
func readAndSave(rawURL string, r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, 10*1024*1024))
	switch {
	case err == nil:
		saveResponse(rawURL, body, false)
	case len(body) > 0:
		saveResponse(rawURL, body, true)
	}
	return body, err
}
