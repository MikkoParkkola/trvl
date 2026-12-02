package flights

// marketedKeylessProviderNames lists the flight providers a default search
// runs with no API key or endpoint setup. AF-KLM and Transavia need keys;
// easyJet, Vueling and Norwegian need a reachable endpoint, so they stay out.
var marketedKeylessProviderNames = []string{
	"google_flights",
	"kiwi",
	"skiplagged",
	"ryanair",
	"wizzair",
}

// MarketedKeylessProviderNames returns the keyless flight provider catalog
// used by public claims. The slice is a copy so callers cannot mutate it.
func MarketedKeylessProviderNames() []string {
	return append([]string(nil), marketedKeylessProviderNames...)
}
