package providers

import "os/exec"

// openURLStart starts a browser launcher and reaps it. It is a variable so a
// test can see the command without starting a program.
var openURLStart = func(name string, args ...string) error {
	// #nosec G204 -- the callers get name and args from cookies.OpenURLArgv:
	// a fixed launcher and one address argument, never a shell.
	return startAndReap(exec.Command(name, args...))
}
