package models_test

import (
	"reflect"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// Each Clone method returns a copy that shares no pointer, slice or map with
// the original at any depth, and equals it. The fill is by reflection, so a
// reference field added later fails here until Clone copies it.
func TestCloneMethodsShareNoReferences(t *testing.T) {
	check := func(name string, orig, cp any) {
		t.Helper()
		a, b := reflect.ValueOf(cp).Elem(), reflect.ValueOf(orig).Elem()
		if got := testutil.SharedRefs(t, a, b); len(got) > 0 {
			t.Errorf("%s clone shares %v", name, got)
		}
		if !reflect.DeepEqual(cp, orig) {
			t.Errorf("%s clone differs from the original", name)
		}
	}

	f := &models.FlightResult{}
	testutil.FillRefs(t, reflect.ValueOf(f).Elem())
	fc := f.Clone()
	check("FlightResult", f, &fc)

	s := &models.HackSaving{}
	testutil.FillRefs(t, reflect.ValueOf(s).Elem())
	check("HackSaving", s, s.Clone())

	d := &models.DestinationInfo{}
	testutil.FillRefs(t, reflect.ValueOf(d).Elem())
	check("DestinationInfo", d, d.Clone())

	c := &models.Confidence{}
	testutil.FillRefs(t, reflect.ValueOf(c).Elem())
	check("Confidence", c, c.Clone())
}

// nil stays nil, so "no saving" stays distinguishable from an empty one.
func TestCloneMethodsKeepNil(t *testing.T) {
	if (*models.HackSaving)(nil).Clone() != nil || (*models.DestinationInfo)(nil).Clone() != nil || (*models.Confidence)(nil).Clone() != nil {
		t.Error("cloning nil returned non-nil")
	}
	if got := (models.FlightResult{}).Clone(); !reflect.DeepEqual(got, models.FlightResult{}) {
		t.Errorf("empty flight clone = %+v", got)
	}
}
