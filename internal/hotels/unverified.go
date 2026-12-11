package hotels

import (
	"fmt"
	"strings"
)

// UnverifiedPolicy says what a filter does with a result whose attribute the
// sources did not report: stars 0 under a stars filter, property type "unknown"
// under a property-type filter.
type UnverifiedPolicy int

const (
	// UnverifiedKeep passes such results through, since "not reported" is not
	// "does not match". This is the default.
	UnverifiedKeep UnverifiedPolicy = iota
	// UnverifiedDrop removes them, so every result left is verified to match.
	UnverifiedDrop
)

// String names the policy as the flag spells it.
func (p UnverifiedPolicy) String() string {
	if p == UnverifiedDrop {
		return "drop"
	}
	return "keep"
}

// ParseUnverified parses an --unverified value: keep (default, also empty) or drop.
func ParseUnverified(raw string) (UnverifiedPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "keep":
		return UnverifiedKeep, nil
	case "drop":
		return UnverifiedDrop, nil
	}
	return UnverifiedKeep, fmt.Errorf("unsupported unverified value %q (valid: keep, drop)", strings.TrimSpace(raw))
}
