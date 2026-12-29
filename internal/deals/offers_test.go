package deals

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const noOfferRSS = `<?xml version="1.0"?><rss version="2.0"><channel><title>x</title>
<item><title>Seven things to pack for winter</title><link>https://feed.test/pack</link></item>
</channel></rss>`

// A feed mixes offers with articles; only priced offers are deals.
func TestParseRSS_OnlyPricedOffers(t *testing.T) {
	got, err := ParseRSS([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>x</title>
<item><title>How to keep warm on a ferry</title><description>Bring a scarf.</description></item>
<item><title>Airline opens lounge, entry $50</title><category>News</category></item>
<item><title>Three nights in Rome</title><description>&lt;p&gt;Save £100. A room for two from just £1,193 per person.&lt;/p&gt;</description></item>
<item><title>Spa weekend</title><description>starting at 99€ a night</description></item>
<item><title>Flights from London to Bali for £423</title></item>
<item><title>Save £100 on a weekend in Rome</title><description>Book from £399</description></item>
<item><title>Lisbon in May</title><description>Worth $900, now from 1 299 € with £50 off</description></item>
<item><title>How to use a $300 travel credit</title><category>Guides</category></item>
<item><title>Get £20 off hotels</title></item>
<item><title>Island week</title><description>Only £50 deposit now, from £640 in all</description></item>
<item><title>Paris for £99 off-peak</title></item>
<item><title>Lake week</title><description>Deposit: £50. Holiday from £645</description></item>
<item><title>Save £100–£200 on Malta, now £398</title></item>
<item><title>Rome from £397. Discount ends Friday.</title></item>
<item><title>Alps week</title><description>From EUR  396 a person</description></item>
<item><title>Beach week for $700</title><category>London → Nowhereville</category><category>Nowhereville → Rome</category></item>
<item><title>City week for $800</title><category>London, UK → Rome, Italy</category></item>
</channel></rss>`), "fly4free")
	if err != nil {
		t.Fatal(err)
	}
	want := []Deal{
		{Title: "Three nights in Rome", Price: 1193, Currency: "GBP"},
		{Title: "Spa weekend", Price: 99, Currency: "EUR"},
		{Title: "Flights from London to Bali for £423", Price: 423, Currency: "GBP", Origin: "London", Destination: "Bali"},
		{Title: "Save £100 on a weekend in Rome", Price: 399, Currency: "GBP"},
		{Title: "Lisbon in May", Price: 1299, Currency: "EUR"},
		{Title: "Island week", Price: 640, Currency: "GBP"},
		{Title: "Paris for £99 off-peak", Price: 99, Currency: "GBP"},
		{Title: "Lake week", Price: 645, Currency: "GBP"},
		{Title: "Save £100–£200 on Malta, now £398", Price: 398, Currency: "GBP"},
		{Title: "Rome from £397. Discount ends Friday.", Price: 397, Currency: "GBP"},
		{Title: "Alps week", Price: 396, Currency: "EUR"},
		{Title: "Beach week for $700", Price: 700, Currency: "USD"},
		{Title: "City week for $800", Price: 800, Currency: "USD", Origin: "London", Destination: "Rome"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d deals, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Title != w.Title || g.Price != w.Price || g.Currency != w.Currency || g.Origin != w.Origin || g.Destination != w.Destination {
			t.Errorf("deal %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestRouteNamesRealPlaces(t *testing.T) {
	for title, want := range map[string][2]string{
		"25 nights from Bangkok to Hong Kong with a cruise":  {"Bangkok", "Hong Kong"},
		"Flights from Paris to Ho Chi Minh City from €455":   {"Paris", "Ho Chi Minh City"},
		"Cheap flights from London  to Bali, Indonesia £423": {"London", "Bali"},
		"Non-stop from Brussels to Sao Paulo, Brazil":        {"Brussels", "Sao Paulo"},
		"Full-service flights from Brussels to Thailand":     {"Brussels", "Thailand"},
		"Gulf Air flights from Buenos Aires to Barcelona":    {"Buenos Aires", "Barcelona"},
		"Mini-cruise from Newcastle to Amsterdam":            {"Newcastle", "Amsterdam"},
		"Ryanair HEL-BCN from EUR29":                         {"HEL", "BCN"},
		"How to keep your points":                            {},
		"13 great destinations to visit in winter":           {},
		"A getaway to historic Santa Fe":                     {},
		"Flights from many European cities to South America": {},
		"Flights from London to exotic islands":              {},
		"Etihad flights from Warsaw to the Philippines":      {"Warsaw", "Philippines"},
		"Welcome to Rome":                                    {},
		"Flights from London to Brand New Hotels":            {},
		"The best VIP-SPA breaks":                            {},
	} {
		d := Deal{Title: title}
		extractPriceAndRoute(&d)
		if got := [2]string{d.Origin, d.Destination}; got != want {
			t.Errorf("%q: route %q, want %q", title, got, want)
		}
	}
	var d Deal
	extractFromCategories(&d, []string{"Weekend → Beach"})
	if d.Origin != "" || d.Destination != "" {
		t.Errorf("category route = %q to %q, want none", d.Origin, d.Destination)
	}
}

func TestExtractPriceReadsWholeAmounts(t *testing.T) {
	for text, want := range map[string]struct {
		price    float64
		currency string
	}{
		"£1,299": {1299, "GBP"}, "$2,150.50": {2150.5, "USD"}, "CA$450": {450, "CAD"},
		"NZ$99": {99, "NZD"}, "EUR 1.299": {1299, "EUR"}, "595 SEK": {595, "SEK"}, "from 1 299 €": {1299, "EUR"},
		"£1 299": {1299, "GBP"}, "Rome for 595 eur": {595, "EUR"}, "£99 2027": {99, "GBP"}, "Rome 2027 299 €": {299, "EUR"},
		"Rome 2027 EUR 299": {299, "EUR"},
		"£99 100 seats":     {99, "GBP"}, "299 EUR 3 nights": {299, "EUR"}, "2 for £ 80": {80, "GBP"},
		"5 European cities for $80": {80, "USD"}, "£1,299pp": {1299, "GBP"},
	} {
		if p, c := extractPrice(text); p != want.price || c != want.currency {
			t.Errorf("extractPrice(%q) = %v %s, want %v %s", text, p, c, want.price, want.currency)
		}
	}
}

// A feed that answers without an offer has answered: a dead feed beside it does
// not turn the search into a failure.
func TestFetchDeals_FeedWithoutOffersCounts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dead" {
			http.Error(w, "gone", http.StatusGone)
			return
		}
		_, _ = w.Write([]byte(noOfferRSS))
	}))
	defer srv.Close()
	old := SourceFeeds
	SourceFeeds = map[string]string{"fly4free": srv.URL + "/dead", "holidaypirates": srv.URL}
	defer func() { SourceFeeds = old }()

	got, err := FetchDeals(context.Background(), nil, DealFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Success || got.Error == "" || got.Count != 0 {
		t.Errorf("result = %+v, want success, no deals and the dead feed named", got)
	}
}
