package flights

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Review round 2 (gpt-20261223T001134Z-63808).

func TestListTokenReadIsWholeAndStrict(t *testing.T) {
	quote := "\x1a\x05\x1a\x03EUR"
	cases := []struct {
		name, token, want string
	}{
		{"url-safe, unpadded", base64.RawURLEncoding.EncodeToString([]byte("\x0a\x02\xfb\xff" + quote)), "EUR"},
		{"url-safe, padded", base64.URLEncoding.EncodeToString([]byte("\x0a\x02\xfb\xff" + quote)), "EUR"},
		{"two quotes", base64.StdEncoding.EncodeToString([]byte(quote + "\x1a\x05\x1a\x03USD")), ""},
		{"two currencies in the quote", base64.StdEncoding.EncodeToString([]byte("\x1a\x0a\x1a\x03EUR\x1a\x03USD")), ""},
		{"cut after the quote", base64.StdEncoding.EncodeToString([]byte(quote + "\x0a\x09ab")), ""},
		{"quote also as a varint", base64.StdEncoding.EncodeToString([]byte(quote + "\x18\x01")), ""},
		{"field number zero", base64.StdEncoding.EncodeToString([]byte("\x00\x01" + quote)), ""},
	}
	for _, c := range cases {
		if got := tokenCurrency([]any{nil, []any{nil, c.token}}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestListLegArrivalDateMustBeReal(t *testing.T) {
	good := p2Row("AMS>BCN@2027,2,10", "133", eurToken)
	cases := map[string]string{
		"arrival 31 April": strings.Replace(good, `[2027,2,10],["KL"`, `[2027,4,31],["KL"`, 1),
		"year 10000":       strings.Replace(good, `[2027,2,10],[2027,2,10]`, `[2027,2,10],[10000,2,10]`, 1),
	}
	for name, row := range cases {
		if row == good {
			t.Fatalf("%s: mutation did not apply", name)
		}
		if _, err := decodeListPage(p2Page(t, row), p2From, p2To, "2027-02-10", p2Opts); err == nil {
			t.Errorf("%s: page accepted", name)
		}
	}
}
