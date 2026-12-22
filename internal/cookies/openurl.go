package cookies

import (
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"unicode"
)

// OpenURLTarget returns the address in the form the browser launchers receive
// it, or an error. It serves the three callers that open an address in a
// browser (OpenBrowserForAuth, providers' opener and trvl's open flag), through
// OpenURLArgv, and the macOS preference attempt in providers, which needs the
// address by itself.
//
// Only an http or https address with a host name is accepted, so a value that
// starts with a dash, a file or script address, or a bare host never reaches a
// launcher. The address is parsed and written out again, with a space written
// %20 and a double quote %22 in the query (the fragment and path are escaped by
// the writer). A last check refuses the result if it still holds a double quote,
// any Unicode space or separator (unicode.IsSpace covers U+0085, U+00A0,
// U+1680, U+2000 to U+200A, U+2028, U+2029, U+202F, U+205F and U+3000) or any
// control character anywhere, host included, so the argument
// never needs quoting (on Windows Go would otherwise quote it, and rundll32
// reads the rest of its command line as given). The errors name no part of the
// address: a challenge address can carry a token.
func OpenURLTarget(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", errors.New("not a web address that can be opened")
	}
	if scheme := strings.ToLower(u.Scheme); (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return "", errors.New("only http and https addresses with a host are opened")
	}
	u.RawQuery = strings.NewReplacer(" ", "%20", `"`, "%22").Replace(u.RawQuery)
	target := u.String()
	for _, r := range target {
		if r == '"' || unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", errors.New("the address holds a character that cannot be passed to a launcher")
		}
	}
	return target, nil
}

// OpenURLArgv returns the command that opens an address in the user's browser on
// goos: the executable and its arguments, with the cleaned address (see
// OpenURLTarget) as exactly one argument and no shell in between.
func OpenURLArgv(goos, address string) (name string, args []string, err error) {
	target, err := OpenURLTarget(address)
	if err != nil {
		return "", nil, err
	}
	switch goos {
	case "darwin":
		return "open", []string{target}, nil
	case "linux":
		return "xdg-open", []string{target}, nil
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", target}, nil
	}
	return "", nil, fmt.Errorf("unsupported OS %q: no browser launcher", goos)
}

// StartLauncher starts a browser launcher without waiting for it. The callers
// get name and args from OpenURLArgv: a fixed launcher and one address argument.
func StartLauncher(name string, args ...string) error {
	// #nosec G204 -- fixed launcher and one address argument, never a shell.
	return exec.Command(name, args...).Start()
}

// browserAuthGOOS is the system OpenBrowserForAuth builds its command for; a
// variable so a test can cover every system from one machine.
var browserAuthGOOS = runtime.GOOS
