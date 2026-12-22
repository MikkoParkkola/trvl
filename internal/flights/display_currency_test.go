package flights

// Tests never read the user's saved preferences: the display currency is EUR,
// the default, unless a test sets displayCurrency itself.
func init() {
	displayCurrency = func() string { return "EUR" }
}
