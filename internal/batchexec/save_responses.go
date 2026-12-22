package batchexec

import (
	"errors"
	"fmt"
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

// writeInside creates base+suffix inside dir only (os.Root), never
// overwriting: a name taken in the same clock tick gets -1, -2, ... A write
// or close that fails removes the file, so no truncated file is left.
func writeInside(dir, base, suffix string, body []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for i := 0; i < 10; i++ {
		name := base + suffix
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", base, i, suffix)
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := f.Write(body)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = root.Remove(name)
		}
		return werr
	}
	return fmt.Errorf("%s%s: ten names already taken", base, suffix)
}
