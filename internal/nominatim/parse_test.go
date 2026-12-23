package nominatim

import "testing"

func TestParseReadsTheExtent(t *testing.T) {
	p, err := parse([]byte(`[{"lat":"41.15","lon":"-8.61","boundingbox":["41.1","41.2","-8.7","-8.5"]}]`), "Porto")
	if err != nil {
		t.Fatal(err)
	}
	if p.Lat != 41.15 || p.Lon != -8.61 || p.Bounds == nil || p.Bounds.South != 41.1 || p.Bounds.North != 41.2 || p.Bounds.West != -8.7 || p.Bounds.East != -8.5 {
		t.Fatalf("parse = %+v, bounds %+v", p, p.Bounds)
	}
}

func TestParseFailsOnUnusableAnswersButToleratesABadExtent(t *testing.T) {
	for name, body := range map[string]string{
		"not json":       `{`,
		"empty list":     `[]`,
		"latitude text":  `[{"lat":"x","lon":"1"}]`,
		"longitude text": `[{"lat":"1","lon":"y"}]`,
	} {
		if _, err := parse([]byte(body), "Graz"); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	p, err := parse([]byte(`[{"lat":"47.07","lon":"15.44","boundingbox":["47.0","n/a","15.3","15.6"]}]`), "Graz")
	if err != nil || p.Bounds != nil || p.Lat != 47.07 {
		t.Fatalf("a bad extent must be dropped, the centre kept: %+v, %v", p, err)
	}
}
