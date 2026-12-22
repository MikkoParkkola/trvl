package main

import (
	"os/exec"

	"github.com/MikkoParkkola/trvl/internal/cookies"
)

// browserLaunch starts the browser launcher. It is a variable so a test can see
// the command without starting a program.
var browserLaunch = func(name string, args ...string) error {
	// #nosec G204 -- the caller gets name and args from cookies.OpenURLArgv: a
	// fixed launcher and one address argument, never a shell.
	return exec.Command(name, args...).Start()
}

// openBrowserOn opens url in the default browser of the system named goos, with
// the command the shared opener builds.
func openBrowserOn(goos, url string) error {
	name, args, err := cookies.OpenURLArgv(goos, url)
	if err != nil {
		return err
	}
	return browserLaunch(name, args...)
}
