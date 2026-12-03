package ground

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// retimeStrings rewrites every string in a decoded JSON value.
func retimeStrings(v any, from, to string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = retimeStrings(e, from, to)
		}
	case []any:
		for i, e := range x {
			x[i] = retimeStrings(e, from, to)
		}
	case string:
		return strings.ReplaceAll(x, from, to)
	}
	return v
}

// TestDBAndOebbMergeSameTrain replays DB's Praha–Wien answer (travel date
// 2026-11-17) and ÖBB's shop answer for the same trains. The ÖBB capture is for
// 2026-11-20, three days later on the same timetable, so its dates are moved to
// 2026-11-17 to pair the two answers for one day. The 08:37 RJ 55 must come
// back as one route sold by ÖBB and listed by DB (#816).
func TestDBAndOebbMergeSameTrain(t *testing.T) {
	serveDBFixture(t, "db_fahrplan_praha_8103000_2026-11-15.json", nil)
	serveOebbShopCapture(t, func(conns []map[string]any) {
		for i := range conns {
			conns[i] = retimeStrings(conns[i], "2026-11-20", "2026-11-17").(map[string]any)
		}
	}, nil)

	dbRoutes, _ := SearchDeutscheBahn(context.Background(), "Prague", "Vienna", "2026-11-17", "EUR")
	oebbRoutes, err := SearchOebb(context.Background(), "Prague", "Vienna", "2026-11-17", "EUR")
	if err != nil {
		t.Fatalf("SearchOebb: %v", err)
	}

	merged := models.ResolveGroundSources(append(dbRoutes, oebbRoutes...))
	var at0837 []models.GroundRoute
	for _, r := range merged {
		if strings.HasPrefix(r.Departure.Time, "2026-11-17T08:37") {
			at0837 = append(at0837, r)
		}
	}
	if len(at0837) != 1 {
		for _, r := range at0837 {
			t.Logf("08:37 row: provider=%s dep=%s key=%s", r.Provider, r.Departure.Time, models.GroundIdentityKey(r))
		}
		t.Fatalf("08:37 rows = %d, want 1 merged route", len(at0837))
	}
	got := map[string]bool{}
	for _, s := range at0837[0].Sources {
		got[s.Provider] = true
	}
	if !got["db"] || !got["oebb"] {
		t.Errorf("sources = %v, want db and oebb", got)
	}
}

// TestDBLegNameFallsBackToMitteltext: DB's Praha–Wien legs carry no
// verkehrsmittel; the train name is in mitteltext ("RJ 55").
func TestDBLegNameFallsBackToMitteltext(t *testing.T) {
	serveDBFixture(t, "db_fahrplan_praha_8103000_2026-11-15.json", nil)
	routes, _ := SearchDeutscheBahn(context.Background(), "Prague", "Vienna", "2026-11-17", "EUR")
	for _, r := range routes {
		if strings.HasPrefix(r.Departure.Time, "2026-11-17T08:37") {
			if len(r.Legs) == 0 || r.Legs[0].Provider != "RJ 55" {
				t.Fatalf("08:37 legs = %+v, want first leg named RJ 55", r.Legs)
			}
			return
		}
	}
	t.Fatal("no 08:37 route in the DB replay")
}
