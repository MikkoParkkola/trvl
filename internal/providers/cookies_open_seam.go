package providers

import "os/exec"

// RED STUB (MIK-11546, second change). The test next to this file compiles
// against this declaration and fails on behaviour; the fix makes
// defaultOpenURL's plain branches call it.

// openURLStart starts a browser launcher and reaps it. It is a variable so a
// test can see the command without starting a program.
var openURLStart = func(name string, args ...string) error {
	// #nosec G204 -- stub; the real callers select a fixed launcher.
	return startAndReap(exec.Command(name, args...))
}
