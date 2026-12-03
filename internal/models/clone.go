package models

import "slices"

// Clone methods give a caller its own copy of a result shared through
// singleflight or a cache: every slice and pointer they reach is copied, and
// nil stays nil. The clone tests in internal/flights and internal/ground fill
// every field by reflection, so a reference field added later fails them until
// it is copied here.

// clonePtr returns a pointer to a copy of *p; nil stays nil. For pointees with
// no slices or pointers of their own.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Clone returns a deep copy of c.
func (c *Confidence) Clone() *Confidence {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Signals = slices.Clone(c.Signals)
	return &cp
}

// Clone returns a deep copy of f.
func (f FlightResult) Clone() FlightResult {
	f.Warnings = slices.Clone(f.Warnings)
	f.Legs = slices.Clone(f.Legs)
	f.Sources = slices.Clone(f.Sources)
	f.SegmentSources = slices.Clone(f.SegmentSources)
	f.CarryOnIncluded = clonePtr(f.CarryOnIncluded)
	f.CheckedBagsIncluded = clonePtr(f.CheckedBagsIncluded)
	f.Confidence = f.Confidence.Clone()
	return f
}

// Clone returns a deep copy of s.
func (s *HackSaving) Clone() *HackSaving {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Risks = slices.Clone(s.Risks)
	cp.Steps = slices.Clone(s.Steps)
	cp.Citations = slices.Clone(s.Citations)
	if s.Candidates != nil {
		cp.Candidates = make([]FlightResult, len(s.Candidates))
		for i, f := range s.Candidates {
			cp.Candidates[i] = f.Clone()
		}
	}
	return &cp
}

// Clone returns a deep copy of d.
func (d *DestinationInfo) Clone() *DestinationInfo {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Country.Languages = slices.Clone(d.Country.Languages)
	cp.Country.Currencies = slices.Clone(d.Country.Currencies)
	cp.Weather.Forecast = slices.Clone(d.Weather.Forecast)
	cp.Holidays = slices.Clone(d.Holidays)
	return &cp
}
