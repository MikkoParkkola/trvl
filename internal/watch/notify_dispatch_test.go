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

// fakeNotifier puts an executable called name on PATH that records the
// arguments it was started with (NUL separated) and the two notification
// environment entries, then returns where it wrote them.
func fakeNotifier(t *testing.T, name string) (argsFile, titleFile, msgFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	titleFile = filepath.Join(dir, "title")
	msgFile = filepath.Join(dir, "msg")
	script := "#!/bin/sh\n" +
		": > '" + argsFile + "'\n" +
		"for a in \"$@\"; do printf '%s\\0' \"$a\" >> '" + argsFile + "'; done\n" +
		"printf '%s' \"$" + notifyEnvTitle + "\" > '" + titleFile + "'\n" +
		"printf '%s' \"$" + notifyEnvMessage + "\" > '" + msgFile + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile, titleFile, msgFile
}

func readArgs(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the helper was never started: %v", err)
	}
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// The dispatcher must run exactly what notifyCommand built, on every system:
// the pure tests prove the command, this proves nothing rewrites it on the way.
func TestDesktopNotifyDispatch_RunsTheBuiltCommand(t *testing.T) {
	helpers := map[string]string{"darwin": "osascript", "linux": "notify-send", "windows": "powershell"}
	for goos, helper := range helpers {
		for _, msg := range hostileText {
			argsFile, titleFile, msgFile := fakeNotifier(t, helper)
			desktopNotifyDispatch(goos, "trvl: Price Alert!", msg)

			_, wantArgs, wantEnv := notifyCommand(goos, "trvl: Price Alert!", msg)
			if got := readArgs(t, argsFile); !reflect.DeepEqual(got, wantArgs) {
				t.Fatalf("%s %q: ran %q, want %q", goos, msg, got, wantArgs)
			}
			gotTitle, _ := os.ReadFile(titleFile)
			gotMsg, _ := os.ReadFile(msgFile)
			if goos == "windows" {
				if string(gotTitle) != sanitizeNotifyText("trvl: Price Alert!") || string(gotMsg) != sanitizeNotifyText(msg) {
					t.Fatalf("windows %q: env title=%q message=%q (built env %q)", msg, gotTitle, gotMsg, wantEnv)
				}
			} else if len(gotTitle) != 0 || len(gotMsg) != 0 {
				t.Fatalf("%s carried the text in the environment: %q %q", goos, gotTitle, gotMsg)
			}
		}
	}
}

// A long outside piece must not push the price out of the message.
func TestNotifyRoom_LongHotelNameKeepsThePrice(t *testing.T) {
	helper := map[string]string{"darwin": "osascript", "linux": "notify-send"}[runtime.GOOS]
	if helper == "" {
		t.Skip("no desktop helper on " + runtime.GOOS)
	}
	argsFile, _, _ := fakeNotifier(t, helper)

	long := strings.Repeat("Grand ", 50) // 300 runes
	n := &Notifier{Out: io.Discard, Desktop: true}
	n.Notify(CheckResult{
		Watch:       Watch{Type: "room", HotelName: long, RoomKeywords: []string{strings.Repeat("k", 300)}},
		RoomFound:   true,
		RoomMatches: []RoomMatch{{Name: "Deluxe", Price: 1234, Currency: "EUR"}},
		NewPrice:    1234,
		Currency:    "EUR",
	})

	args := readArgs(t, argsFile)
	if len(args) == 0 {
		t.Fatal("no notification was sent")
	}
	message := args[len(args)-1]
	if !strings.Contains(message, "from 1234 EUR") {
		t.Fatalf("the price is missing from the message: %q", message)
	}
	if strings.Count(message, "Grand ") > notifyPieceCap/len("Grand ")+1 {
		t.Fatalf("the hotel name was not cut to %d runes: %q", notifyPieceCap, message)
	}
}
