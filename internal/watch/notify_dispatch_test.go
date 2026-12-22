//go:build unix

package watch

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// fakeNotifier puts an executable called name on this test's PATH. It records
// its arguments (NUL separated) and the two notification environment entries.
// Call it only inside a (sub)test of its own, so each fake has its own PATH.
//
// There is nothing to wait for: the dispatcher runs the helper through
// safeexec.Output, which returns only after cmd.Wait() (safeexec.go:107), and
// the fake writes all three files before it exits.
func fakeNotifier(t *testing.T, name string) (argsFile, titleFile, msgFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	titleFile = filepath.Join(dir, "title")
	msgFile = filepath.Join(dir, "msg")
	script := "#!/bin/sh\n" +
		": > '" + argsFile + "'\n" +
		"for a in \"$@\"; do printf '%s\\0' \"$a\" >> '" + argsFile + "'; done\n" +
		"printf '%s' \"$TRVL_NOTIFY_TITLE\" > '" + titleFile + "'\n" +
		"printf '%s' \"$TRVL_NOTIFY_MESSAGE\" > '" + msgFile + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile, titleFile, msgFile
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the helper left no result at %s: %v", path, err)
	}
	return string(b)
}

func recordedArgs(t *testing.T, path string) []string {
	t.Helper()
	raw := mustRead(t, path)
	if raw == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
}

// The dispatcher runs exactly what notifyCommand built, on every system. The
// pure tests pin the command; this one shows nothing rewrites it on the way,
// and, for Windows, that the recorded environment is the literal expected pair.
func TestDesktopNotifyDispatch_RunsTheBuiltCommand(t *testing.T) {
	helpers := map[string]string{"darwin": "osascript", "linux": "notify-send", "windows": "powershell"}
	for goos, helper := range helpers {
		for _, msg := range hostileCases {
			t.Run(goos+"/"+msg.name, func(t *testing.T) {
				argsFile, titleFile, msgFile := fakeNotifier(t, helper)
				desktopNotifyDispatch(goos, "trvl: Price Alert!", msg.in)

				_, wantArgs, _ := notifyCommand(goos, "trvl: Price Alert!", msg.in)
				if got := recordedArgs(t, argsFile); !reflect.DeepEqual(got, wantArgs) {
					t.Fatalf("ran %q, want %q", got, wantArgs)
				}
				gotTitle, gotMsg := mustRead(t, titleFile), mustRead(t, msgFile)
				if goos == "windows" {
					if gotTitle != "trvl: Price Alert!" || gotMsg != msg.plain {
						t.Fatalf("environment title=%q message=%q, want %q and %q", gotTitle, gotMsg, "trvl: Price Alert!", msg.plain)
					}
				} else if gotTitle != "" || gotMsg != "" {
					t.Fatalf("the text travelled in the environment: %q %q", gotTitle, gotMsg)
				}
			})
		}
	}
}

// The room-alert text: a long hotel name and a long keyword list are each cut
// to 60 runes, so the price is still in the message.
func TestRoomAlertMessage_KeepsThePrice(t *testing.T) {
	hotel := strings.Repeat("Grand ", 50)
	keywords := strings.Repeat("k", 300)
	want := strings.Repeat("Grand ", 10) + ": 1 matching room(s) found [" + strings.Repeat("k", 60) + "] from 1234 EUR"

	got := roomAlertMessage(hotel, 1, keywords, 1234, "EUR")
	if got != want {
		t.Fatalf("message = %q\nwant      %q", got, want)
	}
	if n := len([]rune(got)); n != 60+len(": 1 matching room(s) found [")+60+len("] from 1234 EUR") {
		t.Fatalf("message has %d runes", n)
	}
}

// The same message, carried as the Windows environment entry, comes out whole.
func TestRoomAlertMessage_CarriedByTheWindowsCommand(t *testing.T) {
	msg := roomAlertMessage(strings.Repeat("Grand ", 50), 1, strings.Repeat("k", 300), 1234, "EUR")
	_, _, env := notifyCommand("windows", "trvl: Room Available!", msg)
	want := "TRVL_NOTIFY_MESSAGE=" + strings.Repeat("Grand ", 10) + ": 1 matching room(s) found [" + strings.Repeat("k", 60) + "] from 1234 EUR"
	if len(env) != 2 || env[1] != want {
		t.Fatalf("env = %q", env)
	}
}

// Notify sends the same message through the host's real helper.
func TestNotifyRoom_SendsTheComposedMessage(t *testing.T) {
	helper := map[string]string{"darwin": "osascript", "linux": "notify-send"}[runtime.GOOS]
	if helper == "" {
		t.Skip("no desktop helper on " + runtime.GOOS)
	}
	argsFile, _, _ := fakeNotifier(t, helper)

	n := &Notifier{Out: io.Discard, Desktop: true}
	n.Notify(CheckResult{
		Watch:       Watch{Type: "room", HotelName: strings.Repeat("Grand ", 50), RoomKeywords: []string{strings.Repeat("k", 300)}},
		RoomFound:   true,
		RoomMatches: []RoomMatch{{Name: "Deluxe", Price: 1234, Currency: "EUR"}},
		NewPrice:    1234,
		Currency:    "EUR",
	})

	args := recordedArgs(t, argsFile)
	want := strings.Repeat("Grand ", 10) + ": 1 matching room(s) found [" + strings.Repeat("k", 60) + "] from 1234 EUR"
	if len(args) == 0 || args[len(args)-1] != want {
		t.Fatalf("last argument = %q, want %q", args, want)
	}
}
