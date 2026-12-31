package hotels

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

// Trivago moved the price and the link from the hotel into one entry per
// seller, "deals" (MIK-12069). The sample is a real reply of 2026-12-31, cut to
// two hotels; the cheapest seller of the second one is not listed first.
func TestParseTrivagoAccommodationsTakesTheCheapestDeal(t *testing.T) {
	raw, err := parseTrivagoResponse(readTrivagoFixture(t, "trivago_accommodation_deals.json"))
	if err != nil {
		t.Fatal(err)
	}
	// The default currency differs on purpose: the seller's own one counts.
	got, err := parseTrivagoAccommodations(raw, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("hotels = %d, want 2", len(got))
	}
	for i, want := range []struct {
		price float64
		link  string
	}{{112, "cds=deal1&"}, {107, "cds=deal5&"}} {
		h := got[i]
		if h.Price != want.price || h.Currency != "EUR" {
			t.Errorf("%s: price = %v %s, want %v EUR", h.Name, h.Price, h.Currency, want.price)
		}
		if !strings.Contains(h.BookingURL, want.link) {
			t.Errorf("%s: link = %q, want the cheapest seller's (%s)", h.Name, h.BookingURL, want.link)
		}
		if s := h.Sources[0]; s.Price != h.Price || s.Currency != h.Currency || s.BookingURL != h.BookingURL {
			t.Errorf("%s: source %+v does not match the hotel", h.Name, s)
		}
	}
}

func TestParseTrivagoAccommodationsDealEdges(t *testing.T) {
	const (
		page   = `"accommodation_url":"https://www.trivago.com/page",`
		none   = `{"price_per_night":"","currency":"EUR","deal_url":"https://www.trivago.com/none"}`
		unsafe = `{"price_per_night":"€90","currency":"EUR","deal_url":"javascript:alert(1)"}`
		euro   = `{"price_per_night":"€100","currency":"EUR","deal_url":"https://www.trivago.com/euro"}`
		pound  = `{"price_per_night":"£95","currency":"GBP","deal_url":"https://www.trivago.com/pound"}`
		dollar = `{"price_per_night":"$120","currency":"USD","deal_url":"https://www.trivago.com/dollar"}`
	)
	for _, tc := range []struct {
		name, hotel string
		price       float64
		currency    string
		link        string
	}{
		{"unpriced offer passed over, unsafe link dropped and not replaced",
			page + `"deals":[` + none + `,` + unsafe + `]`, 90, "EUR", ""},
		{"another currency is not compared",
			`"deals":[` + euro + `,` + pound + `]`, 100, "EUR", "https://www.trivago.com/euro"},
		{"the currency searched in goes first, also when listed last",
			`"deals":[` + pound + `,` + dollar + `]`, 120, "USD", "https://www.trivago.com/dollar"},
		{"no priced offer keeps the hotel's own price",
			page + `"price_per_night":"$200","deals":[` + none + `]`, 200, "USD", "https://www.trivago.com/page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(`{"accommodations":[{"accommodation_name":"A",` + tc.hotel + `}]}`)
			got, err := parseTrivagoAccommodations(raw, "USD")
			if err != nil || len(got) != 1 {
				t.Fatalf("got %v, %v", got, err)
			}
			if h := got[0]; h.Price != tc.price || h.Currency != tc.currency || h.BookingURL != tc.link {
				t.Errorf("got %v %s %q, want %v %s %q", h.Price, h.Currency, h.BookingURL, tc.price, tc.currency, tc.link)
			}
		})
	}
}

// A search asks for the tool list only when Trivago rejects the call, because
// the list costs every search about half a second. A new name in it gets a
// second try.
func TestSearchTrivagoAsksForTheToolListOnlyAfterARejectedCall(t *testing.T) {
	const search, renamed = "call " + trivagoDefaultSearchTool, "eu-accommodation-search"
	for _, tc := range []struct {
		name    string
		serves  string // the tool the server answers; any other gets failure
		listed  string
		failure string
		want    []string
		wantErr string
	}{
		{name: "usual tool", serves: trivagoDefaultSearchTool, want: []string{"initialize", search}},
		{name: "renamed", serves: renamed, listed: renamed,
			failure: `{"code":-32602,"message":"Unknown tool: invalid_tool_name"}`,
			want:    []string{"initialize", search, "tools/list", "call " + renamed}},
		{name: "bad request, same tool", listed: trivagoDefaultSearchTool,
			failure: `{"code":-32602,"message":"arrival is in the past"}`,
			want:    []string{"initialize", search, "tools/list"}, wantErr: "arrival is in the past"},
		{name: "no search tool left", listed: "trivago-destination-price-trends",
			failure: `{"code":-32602,"message":"Unknown tool: invalid_tool_name"}`,
			want:    []string{"initialize", search, "tools/list"}, wantErr: "no accommodation-search tool"},
		{name: "server trouble", failure: `{"code":-32603,"message":"internal"}`,
			want: []string{"initialize", search}, wantErr: "internal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sample := readTrivagoFixture(t, "trivago_accommodation_deals.json")
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Method string                `json:"method"`
					Params trivagoToolCallParams `json:"params"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				step := req.Method
				if step == "tools/call" {
					step = "call " + req.Params.Name
				}
				calls = append(calls, step)
				switch {
				case step == "initialize":
					w.Header().Set("Mcp-Session-Id", "s")
					_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
				case step == "tools/list":
					_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":%q}]}}`, tc.listed)
				case tc.serves != "" && req.Params.Name == tc.serves:
					_, _ = w.Write(sample)
				default:
					_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"error":%s}`, tc.failure)
				}
			}))
			defer srv.Close()

			origEnabled, origClient, origLimiter := trivagoEnabled, trivagoHTTPClient, trivagoLimiter
			trivagoEnabled = true
			trivagoHTTPClient = &http.Client{Transport: &rewriteTransport{target: srv.URL}}
			trivagoLimiter = rate.NewLimiter(rate.Inf, 1)
			defer func() {
				trivagoEnabled, trivagoHTTPClient, trivagoLimiter = origEnabled, origClient, origLimiter
			}()

			got, err := SearchTrivago(context.Background(), "Helsinki", HotelSearchOptions{
				CheckIn: "2031-04-14", CheckOut: "2031-04-17", Guests: 2, Currency: "EUR",
			})
			if !slices.Equal(calls, tc.want) {
				t.Errorf("calls = %v, want %v", calls, tc.want)
			}
			if tc.wantErr == "" {
				if err != nil || len(got) != 2 {
					t.Errorf("got %d hotels, err %v; want 2", len(got), err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
