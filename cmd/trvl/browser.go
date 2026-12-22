package main

import (
	"fmt"
	"runtime"
)

// openBrowser opens the given URL in the user's default browser. It supports
// macOS, Linux and Windows through the shared opener; see openBrowserOn.
func openBrowser(url string) error {
	if url == "" {
		return fmt.Errorf("no URL to open")
	}
	return openBrowserOn(runtime.GOOS, url)
}
