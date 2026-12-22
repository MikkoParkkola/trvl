package cookies

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

// OpenURLArgv returns the command that opens an address in the user's browser on
// goos: the executable and its arguments, with the address as exactly one
// argument and no shell in between. It is the one place that builds that
// command; every caller that opens a browser uses it.
//
// Only an http or https address with a host is opened, so a value that starts
// with a dash, a file or script address, or a bare host never reaches the
// launcher. The address is passed in its serialised form, with a space written
// %20 and a double quote %22 anywhere in it, the query included, so the
// argument holds neither (Go then never has to quote it on Windows, and
// rundll32 reads the rest of its command line as given). An address that does
// not parse is refused. The errors name no part of the address.
func OpenURLArgv(goos, address string) (name string, args []string, err error) {
	u, perr := url.Parse(address)
	if perr != nil {
		return "", nil, errors.New("not a web address that can be opened")
	}
	if scheme := strings.ToLower(u.Scheme); (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", nil, errors.New("only http and https addresses with a host are opened")
	}
	u.RawQuery = strings.NewReplacer(" ", "%20", `"`, "%22").Replace(u.RawQuery)
	target := u.String()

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

// browserAuthGOOS is the system OpenBrowserForAuth builds its command for; a
// variable so a test can cover every system from one machine.
var browserAuthGOOS = runtime.GOOS
