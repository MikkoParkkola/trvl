package inboxparser

import (
	"strconv"
	"strings"

	"golang.org/x/text/currency"
)

// totalPrice reads a reservation's stated total. Without a readable amount and
// a currency it is unknown: zero and "".
func totalPrice(r node) (float64, string) {
	raw, code := r.text("totalPrice"), r.text("priceCurrency", "totalPriceCurrency")
	if spec := r.child("totalPrice"); raw == "" {
		raw = spec.text("price", "value")
		code = firstNonEmpty(spec.text("priceCurrency", "currency"), code)
	}
	if amount, ok := parseAmount(raw); ok && isCurrency(code) {
		return amount, strings.ToUpper(code)
	}
	amount, code, _ := parseMoney(raw)
	return amount, code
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
	s = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "", "'", "", "\u2019", "").Replace(s)
	whole, cents := s, ""
	if i := strings.LastIndexAny(s, ".,"); i >= 0 {
		group := map[byte]string{'.': ",", ',': "."}[s[i]]
		switch decimals := len(s) - i - 1; {
		case decimals == 1 || decimals == 2:
			whole, cents = s[:i], "."+s[i+1:]
		case decimals == 3 && strings.Count(s, s[i:i+1]) > 1:
			group = s[i : i+1]
		default:
			return 0, false
		}
		groups := strings.Split(whole, group)
		for n, g := range groups {
			if (n > 0 && len(g) != 3) || (len(groups) > 1 && n == 0 && (g == "" || len(g) > 3)) {
				return 0, false
			}
		}
		whole = strings.Join(groups, "")
	}
	if whole == "" || strings.Trim(whole+strings.TrimPrefix(cents, "."), "0123456789") != "" {
		return 0, false
	}
	amount, err := strconv.ParseFloat(whole+cents, 64)
	return amount, err == nil && amount > 0
}
