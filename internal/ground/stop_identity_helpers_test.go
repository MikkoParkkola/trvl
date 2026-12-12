package ground

import "github.com/MikkoParkkola/trvl/internal/models"

// pointIs reports whether a stop carries exactly this coordinate pair.
func pointIs(s models.GroundStop, lat, lon float64) bool {
	return s.Lat != nil && s.Lon != nil && *s.Lat == lat && *s.Lon == lon
}

// noPoint reports whether a stop carries no coordinate at all.
func noPoint(s models.GroundStop) bool { return s.Lat == nil && s.Lon == nil }

func floatPtr(v float64) *float64 { return &v }
