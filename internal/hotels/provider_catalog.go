package hotels

// marketedKeylessProviderNames lists the hotel sources a default search runs
// with no API key or setup. Expedia needs an endpoint; Airbnb and Hostelworld
// are catalog providers that run only once configured, so they stay out.
var marketedKeylessProviderNames = []string{
	"google_hotels",
	"trivago",
	"hometogo",
	"anyplace",
	"uniplaces",
	"wunderflats",
	"housinganywhere",
	"landing",
	"spotahome",
	"flatio",
	"blueground",
	"agoda",
	"booking",
}

// MarketedKeylessProviderNames returns the keyless hotel source catalog used
// by public claims. The slice is a copy so callers cannot mutate it.
func MarketedKeylessProviderNames() []string {
	return append([]string(nil), marketedKeylessProviderNames...)
}
