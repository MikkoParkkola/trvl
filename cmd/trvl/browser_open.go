package main

import "os/exec"

// RED STUB (MIK-11546, second change). The tests next to this file compile
// against these declarations and fail on behaviour; the fix replaces them.

// browserLaunch starts the browser launcher. It is a variable so a test can see
// the command without starting a program.
var browserLaunch = func(name string, args ...string) error {
	// #nosec G204 -- stub; the real caller selects a fixed launcher.
	return exec.Command(name, args...).Start()
}

// openBrowserOn opens url in the default browser of the system named goos.
func openBrowserOn(goos, url string) error { return nil }
