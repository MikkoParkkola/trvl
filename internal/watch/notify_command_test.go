package watch

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// MIK-11546: the text of a watch alert (a hotel name, keywords) must reach the
// platform notifier as data. These tests pin the exact command built for each
// platform; none of them shows a notification.

// hostileText is text a crafted watch field could hold. The expectations below
// never search for "no fragment of the input": they compare the whole fixed
// part of a command with a fixed value and the data part with the exact
// normalised input.
var hostileText = []string{
	`Grand $(Start-Process calc) Hotel`,
	"quote \" and ' and ` and ; and | and &",
	"line one\nline two\r\nline three",
	"-h x-canonical-private-synchronous:1",
	"$env:USERNAME ${env:PATH} %PATH% $(New-Item marker)",
	"nul\x00inside",
	"",
}

func TestSanitizeNotifyText_ReplacesControlAndBidiWithSpace(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"a\x00b", "a b"},
		{"a\nb\r\nc\td", "a b  c d"},
		{"a‮b", "a b"},
		{"a⁦b⁩c", "a b c"},
		{"café über 中文", "café über 中文"},
	}
	for _, c := range cases {
		if got := sanitizeNotifyText(c.in); got != c.want {
			t.Errorf("sanitizeNotifyText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSanitizeNotifyText_CutsByRunesNotBytes(t *testing.T) {
	in := strings.Repeat("中", notifyTextCap+45) // three bytes each
	got := sanitizeNotifyText(in)
	if n := utf8.RuneCountInString(got); n != notifyTextCap {
		t.Fatalf("got %d runes, want %d", n, notifyTextCap)
	}
	if !utf8.ValidString(got) {
		t.Fatal("the cut left invalid UTF-8")
	}
}

func TestClipNotifyPiece_KeepsTheStartAndStaysValid(t *testing.T) {
	in := strings.Repeat("å", 300)
	got := clipNotifyPiece(in)
	if n := utf8.RuneCountInString(got); n != notifyPieceCap {
		t.Fatalf("got %d runes, want %d", n, notifyPieceCap)
	}
	if got != strings.Repeat("å", notifyPieceCap) {
		t.Fatalf("clip changed the kept text: %q", got)
	}
	if clipNotifyPiece("Hotel Aurora") != "Hotel Aurora" {
		t.Fatal("a short piece must pass unchanged")
	}
}

func TestNotifyCommand_Windows(t *testing.T) {
	const title = "trvl: Price Alert!"
	for _, msg := range hostileText {
		name, args, env := notifyCommand("windows", title, msg)
		if name != "powershell" {
			t.Fatalf("name = %q", name)
		}
		script := notifyPSRead + notifyPSShow
		want := []string{"-NoProfile", "-NonInteractive", "-Command", script}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("args for %q = %q, want %q", msg, args, want)
		}
		wantEnv := []string{
			notifyEnvTitle + "=" + sanitizeNotifyText(title),
			notifyEnvMessage + "=" + sanitizeNotifyText(msg),
		}
		if !reflect.DeepEqual(env, wantEnv) {
			t.Fatalf("env for %q = %q, want %q", msg, env, wantEnv)
		}
	}
}

// The script is a constant on one ASCII line with single quotes only, so no
// quoting rule of the Windows command line has anything to re-interpret.
func TestNotifyCommand_WindowsScriptShape(t *testing.T) {
	script := notifyPSRead + notifyPSShow
	if script == "" {
		t.Fatal("the PowerShell script is empty")
	}
	for _, r := range script {
		if r > 0x7e || (r < 0x20) {
			t.Fatalf("script has a non-printable or non-ASCII rune %q", r)
		}
	}
	if strings.ContainsRune(script, '"') {
		t.Fatal("script holds a double quote")
	}
	if !strings.Contains(notifyPSRead, "$env:"+notifyEnvTitle) || !strings.Contains(notifyPSRead, "$env:"+notifyEnvMessage) {
		t.Fatalf("read half does not read both environment entries: %q", notifyPSRead)
	}
}

func TestNotifyCommand_Darwin(t *testing.T) {
	const title = "trvl: Price Alert!"
	for _, msg := range hostileText {
		name, args, env := notifyCommand("darwin", title, msg)
		if name != "osascript" {
			t.Fatalf("name = %q", name)
		}
		want := []string{
			"-e", "on run argv",
			"-e", notifyOSARead,
			"-e", notifyOSAShow,
			"-e", "end run",
			"notify", sanitizeNotifyText(title), sanitizeNotifyText(msg),
		}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("args for %q = %q, want %q", msg, args, want)
		}
		if len(env) != 0 {
			t.Fatalf("env = %q, want none", env)
		}
	}
}

func TestNotifyCommand_LinuxPlainText(t *testing.T) {
	name, args, env := notifyCommand("linux", "trvl: Price Alert!", "Grand Hotel: 1 room found")
	if name != "notify-send" {
		t.Fatalf("name = %q", name)
	}
	want := []string{"--", "trvl: Price Alert!", "Grand Hotel: 1 room found"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
	if len(env) != 0 {
		t.Fatalf("env = %q, want none", env)
	}
}

// A message that starts with a dash must not be read as a notify-send option.
func TestNotifyCommand_LinuxDashMessageFollowsTheSeparator(t *testing.T) {
	_, args, _ := notifyCommand("linux", "trvl: x", "-t 1 hotel")
	if len(args) != 3 || args[0] != "--" {
		t.Fatalf("args = %q, want the separator first", args)
	}
}

// A notification body is markup on most Linux desktops and plain text on
// others, and no single escape is right on both. So the three markup
// characters are shown as look-alikes, and a backslash is doubled because
// notify-send reads backslash sequences in the body.
func TestNotifyCommand_LinuxBodyShowsMarkupCharactersAsLookalikes(t *testing.T) {
	cases := []struct{ in, want string }{
		{`Hotel & Spa <a href="https://x">y</a>`, "Hotel + Spa ‹a href=\"https://x\"›y‹/a›"},
		{`back\slash and \n`, `back\\slash and \\n`},
		{"a\nb", "a b"},
		{`<img src=x onerror=y>`, "‹img src=x onerror=y›"},
	}
	for _, c := range cases {
		_, args, _ := notifyCommand("linux", "trvl: x", c.in)
		if len(args) != 3 || args[2] != c.want {
			t.Errorf("body for %q = %q, want %q", c.in, args, c.want)
		}
	}
}

// The title is a constant with no outside text, so it is not rewritten for
// markup; it only goes through the shared sanitiser.
func TestNotifyCommand_LinuxTitleOnlyGoesThroughTheSanitiser(t *testing.T) {
	_, args, _ := notifyCommand("linux", "trvl: A & B\n", "m")
	if len(args) != 3 || args[1] != "trvl: A & B " {
		t.Fatalf("args = %q", args)
	}
}

func TestNotifyCommand_UnknownSystemBuildsNothing(t *testing.T) {
	for _, goos := range []string{"plan9", "freebsd", ""} {
		if name, args, env := notifyCommand(goos, "t", "m"); name != "" || args != nil || env != nil {
			t.Errorf("%q built %q %q %q", goos, name, args, env)
		}
	}
}
