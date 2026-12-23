package destinations

import (
	"os"

	"github.com/MikkoParkkola/trvl/internal/nominatim"
)

// setTestNominatimURL points the shared Nominatim setting at a test server (loopback allowed) and
// returns the previous value. The place cache lives in internal/nominatim and is scoped to the server,
// so each test server starts cold.
func setTestNominatimURL(url string) string {
	prev := os.Getenv(nominatim.EnvURL)
	_ = os.Setenv(nominatim.EnvURL, url)
	_ = os.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
	return prev
}
