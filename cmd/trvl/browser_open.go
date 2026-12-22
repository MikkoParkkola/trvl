package main

import "github.com/MikkoParkkola/trvl/internal/cookies"

// browserLaunch starts the browser launcher. It is a variable so a test can see
// the command without starting a program.
var browserLaunch = cookies.StartLauncher

// openBrowserOn opens url in the default browser of the system named goos, with
// the command the shared opener builds.
func openBrowserOn(goos, url string) error {
	name, args, err := cookies.OpenURLArgv(goos, url)
	if err != nil {
		return err
	}
	return browserLaunch(name, args...)
}
