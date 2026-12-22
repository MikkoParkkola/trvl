package watch

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// MIK-11546: the exact command built for each platform. Scripts and sanitised
// text are literals in this file, never computed from the code under test, so a
// changed script constant or a wrong sanitiser fails here. The file holds only
// ASCII: special characters are built with cp (see notify_sanitize_test.go).

// The read halves are pinned as exact text. The PowerShell show half is
// checked by property (see psShowProblems), because what matters is that each
// value is used once, in a plain assignment, and that nothing evaluates text.
const (
	wantPSRead = `$t = $env:TRVL_NOTIFY_TITLE; $m = $env:TRVL_NOTIFY_MESSAGE; `

	// The AppleScript halves: no `do shell script`, no `run script`, and no
	// value spliced into script text.
	wantOSARead = `set {t, m} to {item 2 of argv, item 3 of argv}`
	wantOSAShow = `display notification m with title t`
)

// psShowProblems lists every way a PowerShell show half breaks the rule that
// the two values are only assigned, never evaluated.
func psShowProblems(show string) []string {
	var bad []string
	if !strings.Contains(show, "$n.BalloonTipTitle = $t; $n.BalloonTipText = $m;") {
		bad = append(bad, "does not assign the title and text from $t and $m")
	}
	if n := len(regexp.MustCompile(`\$t\b`).FindAllString(show, -1)); n != 1 {
		bad = append(bad, "$t occurs "+strconv.Itoa(n)+" times, want 1")
	}
	if n := len(regexp.MustCompile(`\$m\b`).FindAllString(show, -1)); n != 1 {
		bad = append(bad, "$m occurs "+strconv.Itoa(n)+" times, want 1")
	}
	for _, banned := range []string{`"`, "`", "$(", "iex", "Invoke-", "ExpandString", "ScriptBlock", "-EncodedCommand"} {
		if strings.Contains(strings.ToLower(show), strings.ToLower(banned)) {
			bad = append(bad, "contains "+banned)
		}
	}
	for _, r := range show {
		if r < 0x20 || r > 0x7e {
			bad = append(bad, "is not one line of printable ASCII")
			break
		}
	}
	return bad
}

// hostileCase is one piece of outside text with its literal results: plain is
// the sanitised text (Windows, macOS); linux is the text after the look-alike
// replacement.
type hostileCase struct{ name, in, plain, linux string }

var (
	lsq = cp(0x2039) // single left angle quotation mark, the Linux look-alike for <
	rsq = cp(0x203a) // single right angle quotation mark, the look-alike for >
)

var hostileCases = []hostileCase{
	{"subexpression", `Grand $(Start-Process calc) Hotel`, `Grand $(Start-Process calc) Hotel`, `Grand $(Start-Process calc) Hotel`},
	{"quotes and operators", "quote \" and ' and ` and ; and | and &", "quote \" and ' and ` and ; and | and &", "quote \" and ' and ` and ; and | and +"},
	{"newlines", "line one\nline two\r\nline three", "line one line two  line three", "line one line two  line three"},
	{"leading dash", "-h x-canonical-private-synchronous:1", "-h x-canonical-private-synchronous:1", "-h x-canonical-private-synchronous:1"},
	{"environment references", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)"},
	{"nul", "nul\x00inside", "nul inside", "nul inside"},
	{"empty", "", "", ""},
	{"markup and backslash", `<a href="https://x">y</a> a\b`, `<a href="https://x">y</a> a\b`, lsq + `a href="https://x"` + rsq + "y" + lsq + "/a" + rsq + ` a\\b`},
	{"too long", strings.Repeat("m", 400), strings.Repeat("m", 255), strings.Repeat("m", 255)},
}

// Titles are constants today; the function must not rely on that.
var hostileTitles = []hostileCase{
	{"constant", "trvl: Price Alert!", "trvl: Price Alert!", "trvl: Price Alert!"},
	{"subexpression", "trvl: $(calc)\n", "trvl: $(calc) ", "trvl: $(calc) "},
	{"leading dash", "-t 1", "-t 1", "-t 1"},
	{"too long", strings.Repeat("T", 300), strings.Repeat("T", 255), strings.Repeat("T", 255)},
	{"bidi", "trvl" + cp(0x202e) + "!", "trvl !", "trvl !"},
}

func TestNotifyScripts_AreExactlyThePinnedText(t *testing.T) {
	pins := []struct{ name, got, want string }{
		{"PowerShell read half", notifyPSRead, wantPSRead},
		{"AppleScript read half", notifyOSARead, wantOSARead},
		{"AppleScript show half", notifyOSAShow, wantOSAShow},
	}
	for _, p := range pins {
		if p.got != p.want {
			t.Errorf("%s = %q, want %q", p.name, p.got, p.want)
		}
	}
}

func TestNotifyScripts_PowerShellShowHalfOnlyAssigns(t *testing.T) {
	if bad := psShowProblems(notifyPSShow); len(bad) != 0 {
		t.Fatalf("show half %q: %q", notifyPSShow, bad)
	}
}

// The checker must catch the ways a show half could start evaluating text.
func TestPsShowProblems_CatchesEvaluation(t *testing.T) {
	const ok = "$n.BalloonTipTitle = $t; $n.BalloonTipText = $m; $n.Visible = $true"
	if bad := psShowProblems(ok); len(bad) != 0 {
		t.Fatalf("a plain assignment was flagged: %q", bad)
	}
	for name, show := range map[string]string{
		"iex":          ok + "; iex $m",
		"Invoke-":      ok + "; Invoke-Expression $m",
		"ExpandString": ok + "; $ExecutionContext.InvokeCommand.ExpandString($m)",
		"ScriptBlock":  ok + "; [scriptblock]::Create($m)",
		"subexpr":      ok + "; $(1)",
		"quote":        ok + `; "x"`,
		"backtick":     ok + "; `x",
		"second use":   ok + "; $t",
		"encoded":      ok + " -EncodedCommand",
		"two lines":    ok + "\n$x",
		"no assign":    "$n.Visible = $true",
	} {
		if bad := psShowProblems(show); len(bad) == 0 {
			t.Errorf("%s: the checker accepted %q", name, show)
		}
	}
}

// The read half is one ASCII line with single quotes only, so no quoting rule
// of the Windows command line has anything to re-interpret.
func TestNotifyScripts_WindowsReadHalfShape(t *testing.T) {
	for _, r := range wantPSRead {
		if r < 0x20 || r > 0x7e {
			t.Fatalf("read half has a non-printable or non-ASCII rune %q", r)
		}
	}
	if strings.ContainsRune(wantPSRead, '"') {
		t.Fatal("read half holds a double quote")
	}
}

func TestNotifyCommand_Windows(t *testing.T) {
	for _, title := range hostileTitles {
		for _, msg := range hostileCases {
			t.Run(title.name+"/"+msg.name, func(t *testing.T) {
				name, args, env := notifyCommand("windows", title.in, msg.in)
				if name != "powershell" {
					t.Fatalf("name = %q", name)
				}
				wantFlags := []string{"-NoProfile", "-NonInteractive", "-Command"}
				if len(args) != 4 || !reflect.DeepEqual(args[:3], wantFlags) {
					t.Fatalf("args = %q, want the flags %q and one script", args, wantFlags)
				}
				script := args[3]
				if !strings.HasPrefix(script, wantPSRead) {
					t.Fatalf("script does not start with the pinned read half: %q", script)
				}
				if bad := psShowProblems(strings.TrimPrefix(script, wantPSRead)); len(bad) != 0 {
					t.Fatalf("script remainder %q: %q", script, bad)
				}
				wantEnv := []string{"TRVL_NOTIFY_TITLE=" + title.plain, "TRVL_NOTIFY_MESSAGE=" + msg.plain}
				if !reflect.DeepEqual(env, wantEnv) {
					t.Fatalf("env = %q, want %q", env, wantEnv)
				}
			})
		}
	}
}
func TestNotifyCommand_Darwin(t *testing.T) {
	for _, title := range hostileTitles {
		for _, msg := range hostileCases {
			t.Run(title.name+"/"+msg.name, func(t *testing.T) {
				name, args, env := notifyCommand("darwin", title.in, msg.in)
				if name != "osascript" {
					t.Fatalf("name = %q", name)
				}
				want := []string{
					"-e", "on run argv",
					"-e", wantOSARead,
					"-e", wantOSAShow,
					"-e", "end run",
					"notify", title.plain, msg.plain,
				}
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("args = %q, want %q", args, want)
				}
				if len(env) != 0 {
					t.Fatalf("env = %q, want none", env)
				}
			})
		}
	}
}

func TestNotifyCommand_Linux(t *testing.T) {
	for _, title := range hostileTitles {
		for _, msg := range hostileCases {
			t.Run(title.name+"/"+msg.name, func(t *testing.T) {
				name, args, env := notifyCommand("linux", title.in, msg.in)
				if name != "notify-send" {
					t.Fatalf("name = %q", name)
				}
				want := []string{"--", title.linux, msg.linux}
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("args = %q, want %q", args, want)
				}
				if len(env) != 0 {
					t.Fatalf("env = %q, want none", env)
				}
			})
		}
	}
}

// A body is markup on most Linux desktops and plain text on others, and no
// single escape suits both, so the three markup characters show as look-alikes.
// A backslash is doubled because notify-send reads backslash sequences.
func TestNotifyCommand_LinuxLookalikes(t *testing.T) {
	cases := []struct{ in, want string }{
		{`Hotel & Spa <a href="https://x">y</a>`, `Hotel + Spa ` + lsq + `a href="https://x"` + rsq + `y` + lsq + `/a` + rsq},
		{`back\slash and \n`, `back\\slash and \\n`},
		{`<img src=x onerror=y>`, lsq + `img src=x onerror=y` + rsq},
	}
	for _, c := range cases {
		_, args, _ := notifyCommand("linux", "trvl: x", c.in)
		if want := []string{"--", "trvl: x", c.want}; !reflect.DeepEqual(args, want) {
			t.Errorf("for %q: args = %q, want %q", c.in, args, want)
		}
	}
}

// Windows counts a balloon in UTF-16 units: a character outside the Basic
// Multilingual Plane is two. A hotel and keywords made of such characters must
// still leave the whole message within 255 units and the price at its end.
func TestRoomAlertMessage_CountsUTF16UnitsAndKeepsThePrice(t *testing.T) {
	hotel := strings.Repeat(cp(0x1f3e8), 60)
	keywords := strings.Repeat(cp(0x1f511), 60)
	msg := roomAlertMessage(hotel, 1, keywords, 1234, "EUR")
	if units := len(utf16.Encode([]rune(msg))); units > 255 {
		t.Fatalf("message is %d UTF-16 units, want at most 255: %q", units, msg)
	}
	if !strings.HasSuffix(msg, "] from 1234 EUR") {
		t.Fatalf("the price is missing from the end: %q", msg)
	}
	want := strings.Repeat(cp(0x1f3e8), 30) + ": 1 matching room(s) found [" + strings.Repeat(cp(0x1f511), 30) + "] from 1234 EUR"
	if msg != want {
		t.Fatalf("message = %q, want %q", msg, want)
	}
}

// A title is plain text on every desktop (the notification summary has no
// markup), so it is only sanitised; the same text as a body is rewritten.
func TestNotifyCommand_LinuxTitleStaysPlainWhileTheBodyIsRewritten(t *testing.T) {
	const text = "A & B <c>"
	_, args, _ := notifyCommand("linux", text, text)
	want := []string{"--", text, "A + B " + lsq + "c" + rsq}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
}

func TestNotifyCommand_UnknownSystemBuildsNothing(t *testing.T) {
	for _, goos := range []string{"plan9", "freebsd", ""} {
		if name, args, env := notifyCommand(goos, "t", "m"); name != "" || args != nil || env != nil {
			t.Errorf("%q built %q %q %q", goos, name, args, env)
		}
	}
}
