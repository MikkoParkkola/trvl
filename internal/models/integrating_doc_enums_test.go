package models

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Enum values the page documents, taken from the model constants so a renamed
// or removed value fails here.
var integratingEnums = map[string][]string{
	"status": {StatusOK, StatusError, StatusSkipped, StatusDisabled, StatusCheckedHit, StatusCheckedNoHit,
		StatusFailed, StatusTimeout, StatusNotConfigured, StatusNotAuthorized, StatusStale,
		StatusCircuitBroken, StatusRateLimited},
	"state":            {CompletenessComplete, CompletenessPartial, CompletenessBlocked},
	"price_basis":      {PriceBasisLeadIn, PriceBasisRoomNightly, PriceBasisRoomTotal, PriceBasisTaxInclusiveTotal, PriceBasisMonthly},
	"monthly_billing":  {MonthlyBillingProratedDaily, MonthlyBillingPerListing, MonthlyBillingNotStated},
	"price_confidence": {PriceConfidenceUnverified, PriceConfidenceRoomLevel, PriceConfidenceVerified},
	"price_provenance": {string(PriceLive), string(PriceEstimated), string(PriceUnavailable)},
	"booking_url_kind": {string(BookingURLOffer), string(BookingURLSearch), string(BookingURLUnknown)},
	"price_warnings": {PriceWarningMixedSourceCurrencies, PriceWarningCurrencyNotConverted,
		PriceWarningMinStayUnknown, PriceWarningFirstMonthRent},
}

var (
	proseFenceRE = regexp.MustCompile("(?s)```.*?```")
	backtickRE   = regexp.MustCompile("`([a-z_]+)`")
)

func exampleDocs(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, b := range fenceRE.FindAllStringSubmatch(readIntegratingDoc(t), -1) {
		var m map[string]any
		if err := json.Unmarshal([]byte(b[2]), &m); err != nil {
			t.Fatalf("example is not valid json: %v", err)
		}
		out = append(out, m)
	}
	return out
}

// walk calls fn for every key and value in a decoded json document.
func walk(v any, fn func(key string, val any)) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			fn(k, val)
			walk(val, fn)
		}
	case []any:
		for _, e := range x {
			walk(e, fn)
		}
	}
}

func TestIntegratingDocExampleEnumValuesAreReal(t *testing.T) {
	for _, doc := range exampleDocs(t) {
		walk(doc, func(key string, val any) {
			valid, isEnum := integratingEnums[key]
			if !isEnum {
				return
			}
			var values []string
			switch x := val.(type) {
			case string:
				values = []string{x}
			case []any:
				for _, e := range x {
					if s, ok := e.(string); ok {
						values = append(values, s)
					}
				}
			}
			for _, v := range values {
				if !slices.Contains(valid, v) {
					t.Errorf("example has %s %q, which is not a model value (valid: %v)", key, v, valid)
				}
			}
		})
	}
}

func TestIntegratingDocNamesEveryEnumValue(t *testing.T) {
	doc := readIntegratingDoc(t)
	for key, values := range integratingEnums {
		for _, v := range values {
			if !strings.Contains(doc, "`"+v+"`") {
				t.Errorf("page does not list %s value `%s`", key, v)
			}
		}
	}
	// The status list sentence must hold only real values.
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "Provider `status` values:") {
			continue
		}
		for _, m := range backtickRE.FindAllStringSubmatch(line, -1) {
			if m[1] != "status" && !slices.Contains(integratingEnums["status"], m[1]) {
				t.Errorf("status list names %q, which is not a model status", m[1])
			}
		}
	}
}

func TestIntegratingDocExamplesCoverPriceAndMonthlyRental(t *testing.T) {
	var all strings.Builder
	for _, b := range fenceRE.FindAllStringSubmatch(readIntegratingDoc(t), -1) {
		all.WriteString(b[2])
	}
	for _, want := range []string{`"price_basis": "room_nightly"`, `"price_basis": "monthly"`,
		`"price_confidence": "room_level"`, `"price_provenance": "live"`, `"price_provenance": "estimated"`,
		`"price_provenance": "unavailable"`, `"state": "partial"`, `"state": "complete"`, `"status": "timeout"`} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no example contains %s", want)
		}
	}
}

// jsonTags collects every json tag name reachable from the given types.
func jsonTags(types ...reflect.Type) map[string]bool {
	tags := map[string]bool{}
	seen := map[reflect.Type]bool{}
	var visit func(reflect.Type)
	visit = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || seen[rt] {
			return
		}
		seen[rt] = true
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" {
				tags[name] = true
			}
			visit(f.Type)
		}
	}
	for _, rt := range types {
		visit(rt)
	}
	return tags
}

// A field the prose names must show up in an example, so the decode test
// has checked it exists.
func TestIntegratingDocProseFieldsAppearInExamples(t *testing.T) {
	tags := jsonTags(reflect.TypeOf(HotelSearchResult{}), reflect.TypeOf(FlightSearchResult{}), reflect.TypeOf(GroundSearchResult{}))
	inExamples := map[string]bool{}
	for _, doc := range exampleDocs(t) {
		walk(doc, func(key string, _ any) { inExamples[key] = true })
	}
	prose := proseFenceRE.ReplaceAllString(readIntegratingDoc(t), "")
	for _, m := range backtickRE.FindAllStringSubmatch(prose, -1) {
		if tags[m[1]] && !inExamples[m[1]] {
			t.Errorf("prose names field `%s` but no example shows it", m[1])
		}
	}
}
