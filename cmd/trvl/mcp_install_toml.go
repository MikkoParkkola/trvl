package main

import "strings"

// stripTrvlTables removes every trvl table ([mcp_servers.trvl] and its subtables,
// bare or quoted keys) from TOML text, leaving all other content byte for byte.
// Header-like lines inside multi-line strings are not headers.
func stripTrvlTables(content string) string {
	var kept strings.Builder
	inString := ""
	skipping := false
	for _, line := range strings.SplitAfter(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if inString == "" && isTomlHeader(trimmed) {
			skipping = isTrvlTableHeader(trimmed)
		}
		if !skipping {
			kept.WriteString(line)
		}
		if inString != "" {
			if strings.Contains(line, inString) {
				inString = ""
			}
			continue
		}
		for _, q := range []string{`"""`, `'''`} {
			if strings.Count(trimmed, q)%2 == 1 {
				inString = q
			}
		}
	}
	return kept.String()
}

func headerText(trimmed string) string {
	if i := strings.Index(trimmed, "#"); i >= 0 {
		return strings.TrimSpace(trimmed[:i])
	}
	return trimmed
}

func isTomlHeader(trimmed string) bool {
	h := headerText(trimmed)
	return strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]")
}

func isTrvlTableHeader(trimmed string) bool {
	h := strings.NewReplacer(`"`, "", `'`, "", " ", "").Replace(headerText(trimmed))
	return h == "[mcp_servers.trvl]" || strings.HasPrefix(h, "[mcp_servers.trvl.")
}
