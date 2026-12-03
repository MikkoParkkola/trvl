package testutil

// Reflection walk shared by the clone tests: FillRefs sets every reachable
// field, SharedRefs reports where a copy still points at the original's
// memory. A field added to a model later is filled and checked automatically,
// so a clone that forgets it fails its test.

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"
)

// FillRefs sets every value reachable from v (which must be settable) to a
// non-zero value. Any kind it does not handle fails the test.
func FillRefs(t testing.TB, v reflect.Value) {
	t.Helper()
	fillRefs(t, v, "value", 0)
}

// SharedRefs lists the paths where a and b share a pointee, slice backing
// array or map. Both must be addressable (for example reflect.ValueOf(p).Elem()).
func SharedRefs(t testing.TB, a, b reflect.Value) []string {
	t.Helper()
	return sharedRefs(t, a, b, "value", 0)
}

// refWalkMaxDepth bounds the walk over the result's type tree. Reaching it is
// a test failure, never a silent stop: a deeper model must raise the bound.
const refWalkMaxDepth = 16

var timeType = reflect.TypeOf(time.Time{})

// structField returns field i of struct v, settable even when unexported: a
// clone must copy unexported slices and maps too. It is invalid when v is not
// addressable, which the callers treat as a failure.
func structField(v reflect.Value, i int) reflect.Value {
	f := v.Field(i)
	if v.Type().Field(i).IsExported() {
		return f
	}
	if !f.CanAddr() {
		return reflect.Value{}
	}
	// #nosec G103 -- test helper only: reads unexported fields of an addressable
	// value the test owns, to check clones; never used on untrusted memory.
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

// fillRefs sets every value reachable from v, through every field, to a
// non-zero value: pointers to new values, slices, arrays and maps to one filled
// element, strings, numbers and bools to fixed non-zero values. A copy can
// then be checked for shared references and for equal values. Any kind it
// does not handle fails the test.
func fillRefs(t testing.TB, v reflect.Value, path string, depth int) {
	t.Helper()
	if depth > refWalkMaxDepth {
		t.Fatalf("fillRefs: %s is deeper than %d levels; raise refWalkMaxDepth", path, refWalkMaxDepth)
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillRefs(t, v.Elem(), path, depth+1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillRefs(t, v.Index(0), path+"[0]", depth+1)
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fillRefs(t, v.Index(i), fmt.Sprintf("%s[%d]", path, i), depth+1)
		}
	case reflect.Map:
		k := reflect.New(v.Type().Key()).Elem()
		fillRefs(t, k, path+"{key}", depth+1)
		e := reflect.New(v.Type().Elem()).Elem()
		fillRefs(t, e, path+"{value}", depth+1)
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Struct:
		if v.Type() == timeType {
			v.Set(reflect.ValueOf(time.Date(2027, 7, 15, 9, 0, 0, 0, time.UTC)))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			fv := structField(v, i)
			if !fv.IsValid() {
				t.Fatalf("fillRefs: %s.%s is unexported and not addressable, so it cannot be checked", path, f.Name)
			}
			fillRefs(t, fv, path+"."+f.Name, depth+1)
		}
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	default:
		t.Fatalf("fillRefs: %s has kind %s, which this walk does not handle", path, v.Kind())
	}
}

// sharedRefs lists the paths where a and b point at the same pointee, slice
// backing array or map. It walks the same kinds fillRefs fills and fails on
// any other.
func sharedRefs(t testing.TB, a, b reflect.Value, path string, depth int) []string {
	t.Helper()
	if depth > refWalkMaxDepth {
		t.Fatalf("sharedRefs: %s is deeper than %d levels; raise refWalkMaxDepth", path, refWalkMaxDepth)
	}
	var out []string
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		out = append(out, sharedRefs(t, a.Elem(), b.Elem(), path, depth+1)...)
	case reflect.Slice:
		if a.Len() == 0 || b.Len() == 0 {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		for i := 0; i < a.Len() && i < b.Len(); i++ {
			out = append(out, sharedRefs(t, a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i), depth+1)...)
		}
	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			out = append(out, sharedRefs(t, a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i), depth+1)...)
		}
	case reflect.Map:
		if a.IsNil() || b.IsNil() {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		iter := a.MapRange()
		for iter.Next() {
			if bv := b.MapIndex(iter.Key()); bv.IsValid() {
				out = append(out, sharedRefs(t, iter.Value(), bv, path+"{value}", depth+1)...)
			}
		}
	case reflect.Struct:
		if a.Type() == timeType {
			return nil
		}
		for i := 0; i < a.NumField(); i++ {
			f := a.Type().Field(i)
			av, bv := structField(a, i), structField(b, i)
			if !av.IsValid() || !bv.IsValid() {
				t.Fatalf("sharedRefs: %s.%s is unexported and not addressable, so it cannot be checked", path, f.Name)
			}
			out = append(out, sharedRefs(t, av, bv, path+"."+f.Name, depth+1)...)
		}
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
	default:
		t.Fatalf("sharedRefs: %s has kind %s, which this walk does not handle", path, a.Kind())
	}
	return out
}
