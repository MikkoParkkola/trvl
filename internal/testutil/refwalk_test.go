package testutil

import (
	"reflect"
	"slices"
	"testing"
)

type walkSample struct {
	P     *int
	S     []string
	M     map[string]int
	inner struct{ q []int }
}

// FillRefs reaches unexported fields too, and SharedRefs names exactly the
// references a shallow copy still shares, while a deep copy shares none.
func TestRefWalkFindsSharedReferences(t *testing.T) {
	orig := &walkSample{}
	FillRefs(t, reflect.ValueOf(orig).Elem())
	if orig.P == nil || len(orig.S) != 1 || len(orig.M) != 1 || len(orig.inner.q) != 1 {
		t.Fatalf("FillRefs left fields empty: %+v", orig)
	}

	shallow := *orig
	got := SharedRefs(t, reflect.ValueOf(&shallow).Elem(), reflect.ValueOf(orig).Elem())
	want := []string{"value.P", "value.S", "value.M", "value.inner.q"}
	if !slices.Equal(got, want) {
		t.Errorf("shared refs of a shallow copy = %v, want %v", got, want)
	}

	deep := shallow
	p := *orig.P
	deep.P = &p
	deep.S = slices.Clone(orig.S)
	deep.M = map[string]int{}
	for k, v := range orig.M {
		deep.M[k] = v
	}
	deep.inner.q = slices.Clone(orig.inner.q)
	if got := SharedRefs(t, reflect.ValueOf(&deep).Elem(), reflect.ValueOf(orig).Elem()); len(got) > 0 {
		t.Errorf("a deep copy still shares %v", got)
	}
}
