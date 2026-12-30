package inboxparser

import (
	"encoding/json"
	"strconv"
	"strings"

	"golang.org/x/text/currency"
)

// totalPrice reads a reservation's stated total. Without a readable amount and
// one clear currency it is unknown: zero and "".
func totalPrice(r node) (float64, string) {
	code := r.text("priceCurrency", "totalPriceCurrency")
	key := "totalPrice"
	if spec := r.child(key); spec.props != nil {
		own := spec.text("priceCurrency", "currency")
		if own != "" && code != "" && !strings.EqualFold(own, code) {
			return 0, ""
		}
		code, r, key = firstNonEmpty(own, code), spec, "price"
		if spec.props[key] == nil {
			key = "value"
		}
	}
	if n, ok := r.props[key].(json.Number); ok { // no thousands signs to weigh
		if amount, err := n.Float64(); err == nil && amount > 0 && isCurrency(code) {
			return amount, strings.ToUpper(code)
		}
		return 0, ""
	}
	raw := r.text(key)
	if amount, ok := parseAmount(raw); ok && isCurrency(code) {
		return amount, strings.ToUpper(code)
	}
	amount, own, ok := parseMoney(raw)
	if !ok || (code != "" && !strings.EqualFold(code, own)) {
		return 0, ""
	}
	return amount, own
}

// textTotal reads "Total: EUR 123.45" lines. Lines that disagree give nothing.
func textTotal(body string) (amount float64, code string) {
	for _, line := range strings.Split(body, "\n") {
		for _, label := range []string{"Total price:", "Total amount:", "Total:"} {
			a, c, ok := parseMoney(valueAfter(line, label))
			if !ok {
				continue
			}
			if amount != 0 && (a != amount || c != code) {
				return 0, ""
			}
			amount, code = a, c
		}
	}
	return amount, code
}

// parseMoney reads an amount with its currency before or after it. "$" names
// several currencies, so it is not read.
func parseMoney(s string) (float64, string, bool) {
	s = strings.NewReplacer("€", " EUR ", "£", " GBP ").Replace(s)
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0, "", false
	}
	code, rest := fields[0], fields[1:]
	if !isCurrency(code) {
		code, rest = fields[len(fields)-1], fields[:len(fields)-1]
	}
	amount, ok := parseAmount(strings.Join(rest, " "))
	if !ok || !isCurrency(code) {
		return 0, "", false
	}
	return amount, strings.ToUpper(code), true
}

func isCurrency(s string) bool {
	_, err := currency.ParseISO(s)
	return err == nil
}

// parseAmount reads "1,234.50", "1.234,50" and "1 234,50". An amount that can
// be read two ways, such as "1.234", is refused rather than guessed.
func parseAmount(s string) (float64, bool) {
	s = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "\u2019", "'").Replace(strings.TrimSpace(s))
	whole, cents := s, ""
	if i := strings.LastIndexAny(s, ".,"); i >= 0 && len(s)-i-1 <= 2 {
		whole, cents = s[:i], s[i+1:]
		if cents == "" || strings.Contains(whole, s[i:i+1]) {
			return 0, false
		}
	}
	if i := strings.IndexAny(whole, " '.,"); i >= 0 {
		groups := strings.Split(whole, whole[i:i+1])
		for n, g := range groups {
			if len(g) > 3 || g == "" || (n > 0 && len(g) != 3) {
				return 0, false
			}
		}
		if cents == "" && len(groups) == 2 && (whole[i] == '.' || whole[i] == ',') {
			return 0, false
		}
		whole = strings.Join(groups, "")
	}
	if whole == "" || strings.Trim(whole+cents, "0123456789") != "" {
		return 0, false
	}
	amount, err := strconv.ParseFloat(whole+"."+cents, 64)
	return amount, err == nil && amount > 0
}
