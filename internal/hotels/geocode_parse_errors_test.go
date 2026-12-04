package hotels

import "testing"

// An unreadable reply, no hits or an unparsable centre is an error; a bad
// bounding-box value drops the extent but keeps the centre.
func TestParseNominatimRejectsBadReplies(t *testing.T) {
	for name, body := range map[string]string{
		"not json": `{`,
		"no hits":  `[]`,
		"bad lat":  `[{"lat":"north","lon":"16.37"}]`,
		"bad lon":  `[{"lat":"48.2","lon":"east"}]`,
	} {
		if _, err := parseNominatim([]byte(body), "Vienna"); err == nil {
			t.Errorf("%s: parsed without error", name)
		}
	}
	e, err := parseNominatim([]byte(`[{"lat":"48.2","lon":"16.37","boundingbox":["48.1","x","16.1","16.5"]}]`), "Vienna")
	if err != nil {
		t.Fatal(err)
	}
	if e.bounds != nil {
		t.Errorf("bounds = %+v; a bad box value must drop the extent", e.bounds)
	}
	if e.lat != 48.2 || e.lon != 16.37 {
		t.Errorf("centre = %v,%v; want 48.2,16.37", e.lat, e.lon)
	}
}
