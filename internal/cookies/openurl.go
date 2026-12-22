package cookies

// RED STUB (MIK-11546, second change). The test file next to this one compiles
// against it and fails on behaviour; the fix replaces the body.

// OpenURLArgv returns the command that opens url in the user's browser on goos:
// the executable and its arguments, with the URL as exactly one argument and no
// shell in between.
func OpenURLArgv(goos, url string) (name string, args []string, err error) {
	return "", nil, nil
}
