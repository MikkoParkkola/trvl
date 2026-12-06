package outputeval

// MIK-10382: yes/no checks distilled from 50 real trvl outputs. Each check
// returns pass, fail or n/a for one captured command output.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

type verdict string

const (
	pass verdict = "pass"
	fail verdict = "fail"
	na   verdict = "n/a"
)

// capture is one command run: its kind (first CLI word), exit code and stdout.
type capture struct {
	Kind   string
	Exit   int
	Stdout []byte
}

type result struct {
	V      verdict
	Reason string
}

// searchKinds return a provider-status envelope.
var searchKinds = map[string]bool{"flights": true, "hotels": true, "ground": true, "route": true}

// okStatuses are provider outcomes that need no explanation. Every other
// status, including ones added later, must be surfaced by the result.
var okStatuses = map[string]bool{
	"ok": true, "checked_hit": true, "checked_no_hit": true, "skipped": true,
	"disabled": true, "not_configured": true, "stale": true,
}

// decodeJSON parses stdout keeping numbers exact, so a huge number in an
// unchecked field cannot fail C1.
func decodeJSON(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON value")
	}
	return doc, nil
}

// num reads a JSON number; absent, null, strings and booleans are not numbers.
func num(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

// c1JSON: stdout is JSON; a failed command prints a JSON object with an error.
// It returns the decoded value only when the check passes.
func c1JSON(c capture) (result, any) {
	doc, err := decodeJSON(c.Stdout)
	if err != nil {
		return result{fail, fmt.Sprintf("stdout is not JSON (%d bytes, exit %d)", len(c.Stdout), c.Exit)}, nil
	}
	if c.Exit != 0 {
		obj, _ := doc.(map[string]any)
		if msg, _ := obj["error"].(string); strings.TrimSpace(msg) == "" {
			return result{fail, "failed command printed no JSON error object"}, nil
		}
	}
	return result{pass, ""}, doc
}

// c2Surfaced: a search command that exited 0 lists provider statuses and names
// every failed provider in completeness.missing or, as a whole word, in error.
// A failed command (exit not 0) is C1's concern, so C2 is n/a there.
func c2Surfaced(c capture, doc map[string]any) result {
	if !searchKinds[c.Kind] || c.Exit != 0 {
		return result{na, ""}
	}
	if doc == nil {
		return result{fail, "search output is not a JSON object"}
	}
	sts, ok := doc["provider_statuses"].([]any)
	if !ok || len(sts) == 0 {
		return result{fail, "search result carries no provider_statuses"}
	}
	named := map[string]bool{}
	if comp, ok := doc["completeness"].(map[string]any); ok {
		if miss, ok := comp["missing"].([]any); ok {
			for _, m := range miss {
				if s, ok := m.(string); ok {
					named[s] = true
				}
			}
		}
	}
	type entry struct{ id, status string }
	var entries []entry
	for _, s := range sts {
		st, _ := s.(map[string]any)
		id, _ := st["id"].(string)
		status, _ := st["status"].(string)
		if id == "" || status == "" || id != strings.TrimSpace(id) || status != strings.TrimSpace(status) {
			return result{fail, fmt.Sprintf("malformed provider status entry %q/%q", id, status)}
		}
		entries = append(entries, entry{id, status})
	}
	errText, _ := doc["error"].(string)
	for _, e := range entries {
		if okStatuses[e.status] || named[e.id] {
			continue
		}
		// Blank out whole mentions of longer ids that contain this one
		// ("eurostar snap" for "eurostar"), so naming the longer provider
		// does not count for the shorter.
		text := errText
		for _, o := range entries {
			if len(o.id) > len(e.id) && strings.Contains(o.id, e.id) {
				text = regexp.MustCompile(`\b`+regexp.QuoteMeta(o.id)+`\b`).ReplaceAllString(text, " ")
			}
		}
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(e.id) + `\b`).MatchString(text) {
			return result{fail, fmt.Sprintf("provider %s is %s but not surfaced", e.id, e.status)}
		}
	}
	return result{pass, ""}
}

// offerPrice matches a whole currency amount right after "for" or "from" (any
// case): a symbol or ISO code, then digits grouped by space, comma or dot, with
// optional decimals. Unit suffixes such as "pp" may follow directly.
var offerPrice = regexp.MustCompile(`(?i:\b(?:for|from))\s+(€|£|\$|EUR|GBP|USD)\s?(\d{1,3}(?:[ ,.]\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d{1,2})?)`)

var symbolCurrency = map[string]string{"€": "EUR", "£": "GBP", "$": "USD", "EUR": "EUR", "GBP": "GBP", "USD": "USD"}

// parseAmount reads "1,299", "1.299,50", "57.5" or "57". A separator followed
// by exactly three digits at the end of a group is a thousands separator.
func parseAmount(s string) (float64, bool) {
	s = strings.ReplaceAll(s, " ", "")
	last := strings.LastIndexAny(s, ".,")
	if last == -1 {
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	intPart, frac := s[:last], s[last+1:]
	if len(frac) == 3 {
		// Thousands separator: drop every separator.
		f, err := strconv.ParseFloat(strings.NewReplacer(".", "", ",", "").Replace(s), 64)
		return f, err == nil
	}
	intPart = strings.NewReplacer(".", "", ",", "").Replace(intPart)
	f, err := strconv.ParseFloat(intPart+"."+frac, 64)
	return f, err == nil
}

// c3DealPrice: a deal whose title states an offer price carries that price
// as a JSON number, in the same currency.
func c3DealPrice(c capture, doc map[string]any) result {
	deals, ok := doc["deals"].([]any)
	if doc == nil || c.Kind != "deals" || !ok {
		return result{na, ""}
	}
	checked, bad := 0, []string{}
	for _, d := range deals {
		deal, _ := d.(map[string]any)
		title, _ := deal["title"].(string)
		m := offerPrice.FindStringSubmatch(title)
		if m == nil {
			continue
		}
		want, ok := parseAmount(m[2])
		if !ok {
			continue
		}
		checked++
		got, isNum := num(deal["price"])
		cur, _ := deal["currency"].(string)
		if !isNum || got != want || cur != symbolCurrency[m[1]] {
			bad = append(bad, fmt.Sprintf("%q -> %v %s", m[0], deal["price"], cur))
		}
	}
	switch {
	case checked == 0:
		return result{na, ""}
	case len(bad) > 0:
		return result{fail, fmt.Sprintf("%d of %d offer prices unread, e.g. %s", len(bad), checked, bad[0])}
	}
	return result{pass, ""}
}

// c4Unpriced: an unpriced item says its price is unavailable; "estimated"
// needs an actual price.
func c4Unpriced(c capture, doc map[string]any) result {
	if doc == nil {
		return result{na, ""}
	}
	var items []any
	for _, k := range []string{"flights", "hotels", "routes"} {
		if l, ok := doc[k].([]any); ok {
			items = append(items, l...)
		}
	}
	if len(items) == 0 {
		return result{na, ""}
	}
	bad, first := 0, ""
	for i, it := range items {
		item, _ := it.(map[string]any)
		price, _ := num(item["price"]) // absent, null or non-number reads as unpriced
		prov, _ := item["price_provenance"].(string)
		if (price <= 0 && prov != "unavailable") || (price > 0 && prov == "unavailable") {
			bad++
			if first == "" {
				first = fmt.Sprintf("item %d: price %v, provenance %q", i, item["price"], prov)
			}
		}
	}
	if bad > 0 {
		return result{fail, fmt.Sprintf("%d of %d items mislabel their price, first %s", bad, len(items), first)}
	}
	return result{pass, ""}
}

// evaluate runs every check; C2 to C4 are n/a whenever C1 fails.
func evaluate(c capture) map[string]result {
	r1, doc := c1JSON(c)
	out := map[string]result{"c1": r1, "c2": {na, ""}, "c3": {na, ""}, "c4": {na, ""}}
	if r1.V != pass {
		return out
	}
	obj, _ := doc.(map[string]any)
	out["c2"] = c2Surfaced(c, obj)
	out["c3"] = c3DealPrice(c, obj)
	out["c4"] = c4Unpriced(c, obj)
	return out
}
