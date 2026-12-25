package ground

import (
	"slices"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// cloneGroundSearchResult returns a caller-private deep copy of a shared
// result: every slice and pointer it reaches is copied, so a caller that edits
// its copy cannot change what other callers, the savings-pass memo or the
// cache hold.
//
// singleflight.Do shares the winner's *GroundSearchResult pointer across
// concurrent callers, and MCP handlers post-filter Routes and rewrite Count.
// TestCloneGroundSearchResult_SharesNoReferences fills every reference field
// by reflection, so a field added to the models later fails it until it is
// copied here.
func cloneGroundSearchResult(shared *models.GroundSearchResult) *models.GroundSearchResult {
	if shared == nil {
		return nil
	}
	cp := *shared
	if shared.Routes != nil {
		cp.Routes = make([]models.GroundRoute, len(shared.Routes))
		for i, route := range shared.Routes {
			route.Amenities = slices.Clone(route.Amenities)
			route.Departure, route.Arrival = cloneStop(route.Departure), cloneStop(route.Arrival)
			if route.Legs != nil {
				legs := make([]models.GroundLeg, len(route.Legs))
				for j, leg := range route.Legs {
					leg.Amenities = slices.Clone(leg.Amenities)
					leg.Departure, leg.Arrival = cloneStop(leg.Departure), cloneStop(leg.Arrival)
					legs[j] = leg
				}
				route.Legs = legs
			}
			route.SeatsLeft = clonePtr(route.SeatsLeft)
			route.Sources = slices.Clone(route.Sources)
			route.Confidence = route.Confidence.Clone()
			route.SeaState = clonePtr(route.SeaState)
			cp.Routes[i] = route
		}
	}
	cp.ProviderStatuses = slices.Clone(shared.ProviderStatuses)
	cp.Offers = slices.Clone(shared.Offers)
	cp.Completeness = shared.Completeness.Clone()
	cp.HackSaving = shared.HackSaving.Clone()
	cp.Destination = shared.Destination.Clone()
	return &cp
}

// cloneStop copies the coordinate pointers a stop holds.
func cloneStop(s models.GroundStop) models.GroundStop {
	s.Lat, s.Lon = clonePtr(s.Lat), clonePtr(s.Lon)
	return s
}

// clonePtr returns a pointer to a copy of *p; nil stays nil. For pointees
// with no slices or pointers of their own.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
