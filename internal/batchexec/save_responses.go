package batchexec

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
)

// saveResponsesEnv names a directory that keeps every response body this
// client reads, for diagnosing a live run after the fact (MIK-11488). It is a
// hidden developer switch: off unless set, never created by trvl, and it
// never changes what a search prints or returns.
const saveResponsesEnv = "TRVL_SAVE_RESPONSES"

// saveResponse writes body to the TRVL_SAVE_RESPONSES directory as one 0600
// file named by UTC time and the URL's log hash (the url# of the -v log).
// Only the body is written, never request headers or cookies. A failed
// write is one stderr line; the search goes on.
func saveResponse(rawURL string, body []byte) {
	dir := os.Getenv(saveResponsesEnv)
	if dir == "" {
		return
	}
	name := time.Now().UTC().Format("20060102T150405.000000000Z") + "-" +
		strings.TrimPrefix(logredact.URL(rawURL), "url#") + ".body"
	// The file is opened inside the directory only (os.Root), with O_EXCL so
	// nothing is overwritten; the directory itself is never created here.
	root, err := os.OpenRoot(dir)
	if err == nil {
		var f *os.File
		f, err = root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = f.Write(body)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		_ = root.Close()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "trvl: %s: response not saved: %v\n", saveResponsesEnv, err)
	}
}
