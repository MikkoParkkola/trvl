package outputeval

// MIK-10382: yes/no checks distilled from 50 real trvl outputs. Each check
// returns pass, fail or n/a for one captured command output.

import (
	"encoding/json"
	"fmt"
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

// failedStatuses are provider outcomes a result must surface, because they
// make an empty or short answer untrustworthy.
var failedStatuses = map[string]bool{
	"error": true, "failed": true, "timeout": true, "not_authorized": true,
	"circuit_broken": true, "rate_limited": true,
}

// c1JSON: stdout is JSON; a failed command prints a JSON object with an error.
func c1JSON(c capture) (result, map[string]any) {
	var doc any
	if err := json.Unmarshal(c.Stdout, &doc); err != nil {
		return result{fail, fmt.Sprintf("stdout is not JSON (%d bytes, exit %d)", len(c.Stdout), c.Exit)}, nil
	}
	obj, _ := doc.(map[string]any)
	if c.Exit != 0 {
		if msg, _ := obj["error"].(string); strings.TrimSpace(msg) == "" {
			return result{fail, "failed command printed no JSON error object"}, obj
		}
	}
	return result{pass, ""}, obj
}

// c2Surfaced: a search command that exited 0 lists provider statuses and names
// every failed provider in completeness.missing or, as a whole word, in error.
// A failed command (exit not 0) is C1's concern, so C2 is n/a there.
func c2Surfaced(c capture, doc map[string]any) result {
	if doc == nil || !searchKinds[c.Kind] || c.Exit != 0 {
		return result{na, ""}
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
	errText, _ := doc["error"].(string)
	for _, s := range sts {
		st, _ := s.(map[string]any)
		id, _ := st["id"].(string)
		status, _ := st["status"].(string)
		inError := regexp.MustCompile(`\b` + regexp.QuoteMeta(id) + `\b`).MatchString(errText)
		if failedStatuses[status] && !named[id] && !inError {
			return result{fail, fmt.Sprintf("provider %s is %s but not surfaced", id, status)}
		}
	}
	return result{pass, ""}
}

// offerPrice matches a currency amount right after "for" or "from".
var offerPrice = regexp.MustCompile(`\b(?:for|from)\s+(€|£|\$)\s?(\d+(?:[.,]\d{2})?)`)

var symbolCurrency = map[string]string{"€": "EUR", "£": "GBP", "$": "USD"}

// c3DealPrice: a deal whose title states an offer price carries that price.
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
		checked++
		want, _ := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "."), 64)
		got, _ := deal["price"].(float64)
		cur, _ := deal["currency"].(string)
		if got != want || cur != symbolCurrency[m[1]] {
			bad = append(bad, fmt.Sprintf("%q -> %v %s", m[0], got, cur))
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
	bad := 0
	for _, it := range items {
		item, _ := it.(map[string]any)
		price, _ := item["price"].(float64) // absent or null reads as 0
		prov, _ := item["price_provenance"].(string)
		if price <= 0 && prov != "unavailable" {
			bad++
		}
		if price > 0 && prov == "unavailable" {
			bad++
		}
	}
	if bad > 0 {
		return result{fail, fmt.Sprintf("%d of %d items mislabel their price", bad, len(items))}
	}
	return result{pass, ""}
}

// evaluate runs every check; C2 to C4 are n/a when stdout is not JSON.
func evaluate(c capture) map[string]result {
	r1, doc := c1JSON(c)
	out := map[string]result{"c1": r1}
	out["c2"] = c2Surfaced(c, doc)
	out["c3"] = c3DealPrice(c, doc)
	out["c4"] = c4Unpriced(c, doc)
	return out
}
