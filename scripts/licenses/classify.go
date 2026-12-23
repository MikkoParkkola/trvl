package main

import (
	"regexp"
	"sort"
	"strings"
)

// copyleft names the licence families that are never accepted without a
// reviewed entry, even when a permissive text sits next to them.
var copyleft = regexp.MustCompile(`gnu (affero |lesser |library )?general public|mozilla public licen[cs]e|server side public|european union public|common development and distribution|eclipse public licen[cs]e`)

// copyrightLine drops "Copyright (c) 2023, Someone" lines before matching.
var copyrightLine = regexp.MustCompile(`(?m)^\s*copyright[^\n]*$`)

var spaces = regexp.MustCompile(`\s+`)

func normalise(text string) string {
	text = strings.ToLower(text)
	text = copyrightLine.ReplaceAllString(text, " ")
	text = strings.NewReplacer("“", `"`, "”", `"`, "''", `"`).Replace(text)
	return strings.TrimSpace(spaces.ReplaceAllString(text, " "))
}

type fingerprint struct {
	spdx  string
	parts []string
}

// The phrases that identify each permitted licence. A text counts as that
// licence only when every phrase is present.
var fingerprints = []fingerprint{
	{"Apache-2.0", []string{"apache license", "version 2.0, january 2004", "terms and conditions for use, reproduction, and distribution", "limitation of liability"}},
	{"BSD-3-Clause", []string{
		"redistribution and use in source and binary forms",
		"redistributions in binary form must reproduce",
		"neither the name of",
		"this software is provided",
	}},
	{"BSD-2-Clause", []string{
		"redistribution and use in source and binary forms",
		"redistributions in binary form must reproduce",
		"this software is provided",
	}},
	{"MIT", []string{
		"permission is hereby granted, free of charge, to any person obtaining a copy",
		"the above copyright notice and this permission notice shall be included",
		"the software is provided",
		"without warranty of any kind",
	}},
	{"ISC", []string{"permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted", "the software is provided"}},
}

// classify names the permitted licences a text holds, joined by "/", or says
// why it is not accepted. BSD-4 (the advertising clause) is never BSD-3.
func classify(text string) (spdx, problem string) {
	n := normalise(text)
	if n == "" {
		return "", "empty licence text"
	}
	if copyleft.MatchString(n) {
		return "", "names a copyleft licence family"
	}
	if strings.Contains(n, "advertising materials") || strings.Contains(n, "all advertising") {
		return "", "BSD advertising clause (BSD-4), not an accepted licence"
	}
	var found []string
	seen := map[string]bool{}
	for _, f := range fingerprints {
		if seen["BSD"] && strings.HasPrefix(f.spdx, "BSD") {
			continue
		}
		if holdsAll(n, f.parts) {
			found = append(found, f.spdx)
			if strings.HasPrefix(f.spdx, "BSD") {
				seen["BSD"] = true
			}
		}
	}
	if len(found) == 0 {
		return "", "not a recognised permissive licence text"
	}
	return strings.Join(sorted(found), "/"), ""
}

func holdsAll(text string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(text, p) {
			return false
		}
	}
	return true
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}
