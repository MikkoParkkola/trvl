package flights

import (
	"net/http"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// A page whose flight data has an unexpected shape fails with the structural
// reason (types and lengths only, never page content), so a refused page can
// be diagnosed from the error alone (MIK-11547). What is accepted or refused
// does not change.
func TestFlightsBlockProblemNamesTheShape(t *testing.T) {
	cases := []struct {
		name string
		data any
		want string // "" = well-formed
	}{
		{"not an array", map[string]any{"x": 1.0}, "the flight data is an object, want an array"},
		{"a string", "rows", "the flight data is a string, want an array"},
		{"too short", []any{nil, nil}, "the flight data is an array of 2 entries, want at least 4"},
		{"bucket not a list", []any{nil, nil, "rows", nil}, "entry 2 is a string, want a list or null"},
		{"second bucket not a list", []any{nil, nil, nil, 3.0}, "entry 3 is a number, want a list or null"},
		{"first entry not a list", []any{nil, nil, []any{"not rows"}, nil}, "entry 2 starts with a string, want a row list"},
		{"first entry an object", []any{nil, nil, nil, []any{map[string]any{}}}, "entry 3 starts with an object, want a row list"},
		// Shapes accepted before stay accepted.
		{"empty buckets", []any{nil, nil, nil, nil}, ""},
		{"empty lists", []any{nil, nil, []any{}, []any{}}, ""},
		{"rows", []any{nil, nil, []any{[]any{[]any{"row"}}}, nil}, ""},
		{"null first entry", []any{nil, nil, []any{nil}, nil, "extra"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := flightsBlockProblem(tc.data); got != tc.want {
				t.Errorf("flightsBlockProblem = %q, want %q", got, tc.want)
			}
		})
	}
}

// The results page's error keeps its opening words and "(layout changed?)",
// and carries the reason between them.
func TestDecodeGooglePageErrorCarriesTheShapeReason(t *testing.T) {
	page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: []any{nil, nil}}
	_, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{})
	want := "google flights results page has an unexpected data shape: the flight data is an array of 2 entries, want at least 4 (layout changed?)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
