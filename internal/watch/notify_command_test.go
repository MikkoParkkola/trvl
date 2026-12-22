package watch

import (
	"reflect"
	"strings"
	"testing"
)

// MIK-11546: the exact command built for each platform. Scripts and sanitised
// text are literals in this file, never computed from the code under test, so a
// changed script constant or a wrong sanitiser fails here.

// Each statement of the pinned scripts has its own name. A later edit that adds
// Invoke-Expression, ExpandString or a script block made from $t or $m changes
// the joined text and fails the pin.
const (
	psReadTitle = `$t = $env:TRVL_NOTIFY_TITLE; `
	psReadText  = `$m = $env:TRVL_NOTIFY_MESSAGE; `
	psLoad      = `[reflection.assembly]::LoadWithPartialName('System.Windows.Forms') | Out-Null; `
	psIcon      = `$n = New-Object System.Windows.Forms.NotifyIcon; `
	psImage     = `$n.Icon = [System.Drawing.SystemIcons]::Information; `
	psTexts     = `$n.BalloonTipTitle = $t; $n.BalloonTipText = $m; `
	psShow      = `$n.Visible = $true; $n.ShowBalloonTip(5000)`

	// The AppleScript halves: no `do shell script`, no `run script`, and no
	// value spliced into script text.
	wantOSARead = `set {t, m} to {item 2 of argv, item 3 of argv}`
	wantOSAShow = `display notification m with title t`
)

var (
	wantPSRead = psReadTitle + psReadText
	wantPSShow = psLoad + psIcon + psImage + psTexts + psShow
)

// hostileCase is one piece of outside text with its literal results: plain is
// the sanitised text (Windows, macOS); linux is the text after the look-alike
// replacement.
type hostileCase struct{ name, in, plain, linux string }

var hostileCases = []hostileCase{
	{"subexpression", `Grand $(Start-Process calc) Hotel`, `Grand $(Start-Process calc) Hotel`, `Grand $(Start-Process calc) Hotel`},
	{"quotes and operators", "quote \" and ' and ` and ; and | and &", "quote \" and ' and ` and ; and | and &", "quote \" and ' and ` and ; and | and +"},
	{"newlines", "line one\nline two\r\nline three", "line one line two  line three", "line one line two  line three"},
	{"leading dash", "-h x-canonical-private-synchronous:1", "-h x-canonical-private-synchronous:1", "-h x-canonical-private-synchronous:1"},
	{"environment references", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)", "$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)"},
	{"nul", "nul\x00inside", "nul inside", "nul inside"},
	{"empty", "", "", ""},
	{"markup and backslash", `<a href="https://x">y</a> a\b`, `<a href="https://x">y</a> a\b`, "‹a href=\"https://x\"›y‹/a› a\\\\b"},
	{"too long", strings.Repeat("m", 400), strings.Repeat("m", 255), strings.Repeat("m", 255)},
}

// Titles are constants today; the function must not rely on that.
var hostileTitles = []hostileCase{
	{"constant", "trvl: Price Alert!", "trvl: Price Alert!", "trvl: Price Alert!"},
	{"subexpression", "trvl: $(calc)\n", "trvl: $(calc) ", "trvl: $(calc) "},
	{"leading dash", "-t 1", "-t 1", "-t 1"},
	{"too long", strings.Repeat("T", 300), strings.Repeat("T", 255), strings.Repeat("T", 255)},
	{"bidi", "trvl‮!", "trvl !", "trvl !"},
}

func TestNotifyScripts_AreExactlyThePinnedText(t *testing.T) {
	pins := []struct{ name, got, want string }{
		{"PowerShell read half", notifyPSRead, wantPSRead},
		{"PowerShell show half", notifyPSShow, wantPSShow},
		{"AppleScript read half", notifyOSARead, wantOSARead},
		{"AppleScript show half", notifyOSAShow, wantOSAShow},
	}
	for _, p := range pins {
		if p.got != p.want {
			t.Errorf("%s = %q, want %q", p.name, p.got, p.want)
		}
	}
}

// The script is one ASCII line with single quotes only, so no quoting rule of
// the Windows command line has anything to re-interpret.
func TestNotifyScripts_WindowsScriptShape(t *testing.T) {
	for _, r := range wantPSRead + wantPSShow {
		if r < 0x20 || r > 0x7e {
			t.Fatalf("script has a non-printable or non-ASCII rune %q", r)
		}
	}
	if strings.ContainsRune(wantPSRead+wantPSShow, '"') {
		t.Fatal("script holds a double quote")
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
				wantArgs := []string{"-NoProfile", "-NonInteractive", "-Command", wantPSRead + wantPSShow}
				if !reflect.DeepEqual(args, wantArgs) {
					t.Fatalf("args = %q, want %q", args, wantArgs)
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
		{`Hotel & Spa <a href="https://x">y</a>`, "Hotel + Spa ‹a href=\"https://x\"›y‹/a›"},
		{`back\slash and \n`, `back\\slash and \\n`},
		{`<img src=x onerror=y>`, "‹img src=x onerror=y›"},
	}
	for _, c := range cases {
		_, args, _ := notifyCommand("linux", "trvl: x", c.in)
		if want := []string{"--", "trvl: x", c.want}; !reflect.DeepEqual(args, want) {
			t.Errorf("for %q: args = %q, want %q", c.in, args, want)
		}
	}
}

func TestNotifyCommand_UnknownSystemBuildsNothing(t *testing.T) {
	for _, goos := range []string{"plan9", "freebsd", ""} {
		if name, args, env := notifyCommand(goos, "t", "m"); name != "" || args != nil || env != nil {
			t.Errorf("%q built %q %q %q", goos, name, args, env)
		}
	}
}
