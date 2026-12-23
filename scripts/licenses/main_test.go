package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures hold only the clauses the classifier looks for, with "..."
// between them: enough to tell the licences apart, not whole licence texts.
const mitText = `MIT License
Copyright (c) 2025 Someone
Permission is hereby granted, free of charge, to any person obtaining a copy ...
The above copyright notice and this permission notice shall be included ...
THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND ...`

const bsd3Text = `Copyright (c) 2023, Someone
Redistribution and use in source and binary forms ... are permitted ...
Redistributions in binary form must reproduce the above copyright notice ...
Neither the name of the copyright holder nor the names of its contributors ...
THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDER "AS IS" ...`

const bsd2Text = `Redistribution and use in source and binary forms ... are permitted ...
Redistributions in binary form must reproduce the above copyright notice ...
THIS SOFTWARE IS PROVIDED "AS IS" ...`

// bsd4Text is BSD-3 plus the old advertising clause: it must NOT pass for BSD-3.
const bsd4Text = bsd3Text + `
All advertising materials mentioning features or use of this software ...`

const iscText = `Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted ...
THE SOFTWARE IS PROVIDED "AS IS" ...`

const apacheText = `Apache License
Version 2.0, January 2004
TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION
8. Limitation of Liability.`

const gplText = `GNU GENERAL PUBLIC LICENSE
Version 3, 29 June 2007`

func TestClassifyRecognisesThePermissiveTexts(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"MIT":          mitText,
		"BSD-3-Clause": bsd3Text,
		"BSD-2-Clause": bsd2Text,
		"ISC":          iscText,
		"Apache-2.0":   apacheText,
	}
	for want, text := range cases {
		got, problem := classify(text)
		if got != want || problem != "" {
			t.Errorf("%s: classify = %q, %q", want, got, problem)
		}
	}
}

func TestClassifyDoesNotTakeBSD4ForBSD3(t *testing.T) {
	t.Parallel()
	got, problem := classify(bsd4Text)
	if got != "" || !strings.Contains(problem, "advertising") {
		t.Fatalf("BSD-4 must be refused, got %q, %q", got, problem)
	}
}

func TestClassifyRefusesCopyleftAndUnknownText(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"gpl":                 gplText,
		"mpl":                 "Mozilla Public License Version 2.0",
		"permissive plus gpl": mitText + "\n" + gplText,
		"unknown":             "Do whatever you want, just do not sue me.",
		"empty":               "",
	} {
		if got, problem := classify(text); got != "" || problem == "" {
			t.Errorf("%s: want a problem, got %q, %q", name, got, problem)
		}
	}
}

func TestClassifyIgnoresCopyrightLinesAndSpacing(t *testing.T) {
	t.Parallel()
	text := strings.ReplaceAll(mitText, "\n", "\r\n  ")
	text = strings.ReplaceAll(text, "Someone", "Somebody Else")
	if got, problem := classify(text); got != "MIT" || problem != "" {
		t.Fatalf("classify = %q, %q", got, problem)
	}
}

func TestClassifyAcceptsAMultiLicenceFileOfPermissiveTexts(t *testing.T) {
	t.Parallel()
	text := apacheText + "\n\n" + bsd3Text + "\n\n" + mitText
	if got, problem := classify(text); got == "" || problem != "" {
		t.Fatalf("classify = %q, %q", got, problem)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
