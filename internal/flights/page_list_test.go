package flights

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Synthetic list pages in P2's shape (MIK-11488 M1): the echo layout and the
// row layout are the ones P2 served; each test changes one thing.

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("bad test JSON %s: %v", s, err)
	}
	return v
}

// p2Echo is P2's ds:0 echo with its segments, trip type, cabin and
// travellers replaceable.
func p2Echo(t *testing.T, segs, trip, cabin, pax string) any {
	return mustJSON(t, `[[null,null,0,"x"],[2,[null,null,`+trip+`,null,[],`+cabin+`,`+pax+
		`,null,null,null,null,null,null,`+segs+`,null,null,null,1]],[]]`)
}

const (
	p2Out  = `[[[["AMS",0],["RTM",0]]],[[["BCN",0],["GRO",0]]],null,0,null,null,"2027-02-10"]`
	p2Back = `[[[["BCN",0],["GRO",0]]],[[["AMS",0],["RTM",0]]],null,0,null,null,"2027-02-17"]`
)

var p2Opts = SearchOptions{ReturnDate: "2027-02-17", Adults: 1, CabinClass: models.Economy}

func TestListEchoChecksTheWholeSearch(t *testing.T) {
	from, to := []string{"AMS", "RTM"}, []string{"BCN", "GRO"}
	ok := p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", "[1,0,0,0]")
	if err := listEchoMatches(ok, from, to, "2027-02-10", p2Opts); err != nil {
		t.Fatalf("P2's own echo refused: %v", err)
	}
	reordered := strings.Replace(p2Out, `["AMS",0],["RTM",0]`, `["RTM",0],["AMS",0]`, 1)
	if err := listEchoMatches(p2Echo(t, "["+reordered+","+p2Back+"]", "1", "1", "[1,0,0,0]"), from, to, "2027-02-10", p2Opts); err != nil {
		t.Fatalf("same set in another order refused: %v", err)
	}
	bad := map[string]any{
		"missing place":    p2Echo(t, "["+strings.Replace(p2Out, `,["RTM",0]`, ``, 1)+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		"extra place":      p2Echo(t, "["+strings.Replace(p2Out, `["RTM",0]`, `["RTM",0],["EIN",0]`, 1)+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		"place twice":      p2Echo(t, "["+strings.Replace(p2Out, `["RTM",0]`, `["AMS",0]`, 1)+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		"city echo":        p2Echo(t, "["+strings.Replace(p2Out, `["RTM",0]`, `["RTM",4]`, 1)+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		"outbound date":    p2Echo(t, "["+strings.Replace(p2Out, "2027-02-10", "2027-02-11", 1)+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		"return date":      p2Echo(t, "["+p2Out+","+strings.Replace(p2Back, "2027-02-17", "2027-02-18", 1)+"]", "1", "1", "[1,0,0,0]"),
		"no return":        p2Echo(t, "["+p2Out+"]", "1", "1", "[1,0,0,0]"),
		"not mirrored":     p2Echo(t, "["+p2Out+","+p2Out+"]", "1", "1", "[1,0,0,0]"),
		"trip type":        p2Echo(t, "["+p2Out+","+p2Back+"]", "2", "1", "[1,0,0,0]"),
		"trip type absent": p2Echo(t, "["+p2Out+","+p2Back+"]", "null", "1", "[1,0,0,0]"),
		"cabin":            p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "3", "[1,0,0,0]"),
		"travellers":       p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", "[2,0,0,0]"),
		"travellers bad":   p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", `[1,0,"x",0]`),
		"travellers short": p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", "[1,0,0]"),
	}
	for name, q := range bad {
		if err := listEchoMatches(q, from, to, "2027-02-10", p2Opts); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := listEchoMatches(ok, from, []string{"BCN"}, "2027-02-10", p2Opts); err == nil {
		t.Errorf("a list echo accepted for a narrower search")
	}
}

// eurToken is a booking token whose price (field 3) names EUR (3.3), the
// layout of every row on P2 and P4.
var eurToken = base64.StdEncoding.EncodeToString([]byte("\x1a\x05\x1a\x03EUR"))

// p2Row is one row of P2's layout: legs "FROM>TO@YYYY,M,D;..." and a price.
func p2Row(legs, price, token string) string {
	var out []string
	for _, l := range strings.Split(legs, ";") {
		a, rest, _ := strings.Cut(l, ">")
		b, day, _ := strings.Cut(rest, "@")
		out = append(out, `[null,null,"KL","`+a+`","A","B","`+b+`",null,[7,0],null,[9,0],120,null,null,null,null,null,"73H",null,null,[`+day+`],[`+day+`],["KL","1",null,"KLM"]]`)
	}
	return `[[null,null,[` + strings.Join(out, ",") + `]],[[null,` + price + `],"` + token + `"]]`
}

func p2Page(t *testing.T, rows ...string) batchexec.FlightsPage {
	return batchexec.FlightsPage{
		Query: p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", "[1,0,0,0]"),
		Data:  mustJSON(t, `[null,null,[[`+strings.Join(rows, ",")+`]],null]`),
	}
}

var p2From, p2To = []string{"AMS", "RTM"}, []string{"BCN", "GRO"}

func TestListRowsMustBeWholeAndInsideTheSearch(t *testing.T) {
	good := p2Row("AMS>BCN@2027,2,10", "133", eurToken)
	if _, err := decodeListPage(p2Page(t, good), p2From, p2To, "2027-02-10", p2Opts); err != nil {
		t.Fatalf("a good row refused: %v", err)
	}
	bad := map[string]string{
		"unasked origin":   p2Row("EIN>BCN@2027,2,10", "133", eurToken),
		"unasked arrival":  p2Row("AMS>MAD@2027,2,10", "133", eurToken),
		"other date":       p2Row("AMS>BCN@2027,2,11", "133", eurToken),
		"no legs":          `[[null,null,[]],[[null,133],"` + eurToken + `"]]`,
		"leg not a list":   `[[null,null,["x"]],[[null,133],"` + eurToken + `"]]`,
		"leg missing code": strings.Replace(good, `"BCN"`, `null`, 1),
		"leg missing date": strings.Replace(good, `[2027,2,10],[2027,2,10]`, `null,[2027,2,10]`, 1),
		"middle leg cut":   strings.Replace(p2Row("AMS>CDG@2027,2,10;CDG>BCN@2027,2,10", "133", eurToken), `"CDG",null`, `"",null`, 1),
	}
	for name, row := range bad {
		if _, err := decodeListPage(p2Page(t, good, row), p2From, p2To, "2027-02-10", p2Opts); err == nil {
			t.Errorf("%s: page accepted", name)
		}
	}
}

func TestOnListPage_SkipsCityCodes(t *testing.T) {
	skipped := map[string]string{}
	if page := onListPage([]string{"STO", "ARN", "REK"}, skipped); !slices.Equal(page, []string{"ARN"}) {
		t.Errorf("page %v, want ARN alone", page)
	}
	for _, c := range []string{"STO", "REK"} {
		if !strings.Contains(skipped[c], c+" is a city code") {
			t.Errorf("%s: note %q, want it named a city code", c, skipped[c])
		}
	}
}

func TestListPageFansOutPerPair(t *testing.T) {
	rows, err := decodeListPage(p2Page(t,
		p2Row("AMS>BCN@2027,2,10", "133", eurToken), p2Row("AMS>BCN@2027,2,10", "140", eurToken),
		p2Row("RTM>BCN@2027,2,10", "121", eurToken)), p2From, p2To, "2027-02-10", p2Opts)
	if err != nil {
		t.Fatal(err)
	}
	skipped := map[string]string{}
	onListPage([]string{"AMS", "RTM", "LON", "AMS"}, skipped)
	ctx := context.WithValue(context.Background(), listPageKey{}, &listPage{date: "2027-02-10", returnDate: "2027-02-17", rows: rows, skippedFrom: skipped})
	if res, ok, err := listPageFor(ctx, "AMS", "BCN", "2027-02-10", "2027-02-17"); !ok || err != nil || res.Count != 2 {
		t.Fatalf("AMS-BCN: %v %v %v", res, ok, err)
	}
	for _, f := range rows[[2]string{"AMS", "BCN"}] {
		if f.Provider != "google_flights" || !strings.Contains(strings.Join(f.Warnings, ";"), listWholeTripWarning) {
			t.Errorf("round-trip list fare lacks the whole-list warning: %+v", f.Warnings)
		}
	}
	if _, ok, err := listPageFor(ctx, "AMS", "GRO", "2027-02-10", "2027-02-17"); !ok || err != errNoListRow {
		t.Errorf("AMS-GRO: %v %v, want %q", ok, err, errNoListRow)
	}
	if _, ok, err := listPageFor(ctx, "LON", "BCN", "2027-02-10", "2027-02-17"); !ok || !isListSkip(err) || !strings.Contains(err.Error(), "LON is a city code") {
		t.Errorf("LON-BCN: %v %v", ok, err)
	}
	if _, ok, _ := listPageFor(withRoundTripLeg(ctx), "AMS", "BCN", "2027-02-10", ""); ok {
		t.Errorf("a composed round-trip leg read the list page")
	}
	if got := googleSkipNote(ctx, errNoListRow); got != "no fare among the rows Google returned for this list" {
		t.Errorf("skip note %q", got)
	}
	failed := context.WithValue(context.Background(), listPageKey{}, &listPage{date: "2027-02-10", returnDate: "2027-02-17", err: errors.New("page refused")})
	if _, ok, err := listPageFor(failed, "RTM", "GRO", "2027-02-10", "2027-02-17"); !ok || err == nil || err.Error() != "page refused" {
		t.Errorf("a failed page did not reach every pair")
	}
	extra := map[string]string{}
	if got := onListPage([]string{"A1A", "B2B", "C3C", "D4D", "E5E", "F6F"}, extra); len(got) != 5 || extra["F6F"] != "not asked: Google's page holds 5 airports per side" {
		t.Errorf("sixth airport: %v %v", got, extra)
	}
}

func TestListPriceNeedsAConfirmedCurrency(t *testing.T) {
	usd := base64.StdEncoding.EncodeToString([]byte("\x1a\x05\x1a\x03USD"))
	page := p2Page(t, p2Row("AMS>BCN@2027,2,10", "133", eurToken), p2Row("AMS>BCN@2027,2,10", "99", usd), p2Row("AMS>BCN@2027,2,10", "90", "no-token"))
	eur := p2Opts
	eur.Currency = "EUR"
	page.Query = p2Echo(t, "["+p2Out+","+p2Back+"]", "1", "1", "[1,0,0,0]")
	rows, err := decodeListPage(page, p2From, p2To, "2027-02-10", eur)
	if err != nil {
		t.Fatal(err)
	}
	got := rows[[2]string{"AMS", "BCN"}]
	if got[0].Price != 133 || got[1].Price != 0 || got[2].Price != 0 || !strings.Contains(strings.Join(got[2].Warnings, ";"), listUnconfirmedCurrency) {
		t.Fatalf("prices %v %v %v", got[0].Price, got[1].Price, got[2].Price)
	}
	sortFlightResults(got, models.SortCheapest)
	if got[0].Price != 133 || models.CheapestPriced(got) != 0 {
		t.Errorf("an unpriced fare ranked before the priced one: %+v", got)
	}
	// No currency sent: the token's own currency labels the price.
	if rows, _ := decodeListPage(page, p2From, p2To, "2027-02-10", p2Opts); rows[[2]string{"AMS", "BCN"}][1].Currency != "USD" {
		t.Errorf("token currency not kept when no currency was sent")
	}
}
