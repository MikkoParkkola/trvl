package watch

import (
	"fmt"
	"strings"
	"unicode"
)

// Desktop notifications carry text that comes from watch fields (a hotel name,
// keywords). Each platform notifier gets that text as data: an argument or an
// environment entry, never part of script text. notifyCommand builds the whole
// command for one platform and does no I/O, so it is tested without showing a
// notification.

const (
	// notifyEnvTitle and notifyEnvMessage name the environment entries that
	// carry the notification text to PowerShell.
	notifyEnvTitle   = "TRVL_NOTIFY_TITLE"
	notifyEnvMessage = "TRVL_NOTIFY_MESSAGE"

	// notifyPSRead reads the two values out of the environment.
	notifyPSRead = `$t = $env:` + notifyEnvTitle + `; $m = $env:` + notifyEnvMessage + `; `

	// The AppleScript halves: the first takes the two values from the script
	// arguments (item 1 is a fixed word, so a value that starts with a dash is
	// never read as an option), the second shows them.
	notifyOSARead = `set {t, m} to {item 2 of argv, item 3 of argv}`
	notifyOSAShow = `display notification m with title t`

	// notifyTextCap is the longest notification text, in runes.
	notifyTextCap = 255
	// notifyPieceCap is the longest outside piece (hotel, route, keywords)
	// that goes into a message, in runes. It keeps the price inside the cap.
	notifyPieceCap = 60
)

// sanitizeNotifyText turns every control character and the bidirectional
// controls into a space, replaces invalid UTF-8 with U+FFFD, and cuts the text
// to notifyTextCap runes.
func sanitizeNotifyText(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == notifyTextCap {
			break
		}
		if unicode.IsControl(r) || isBidiControl(r) {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func isBidiControl(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// clipNotifyPiece cuts one outside piece to notifyPieceCap runes.
func clipNotifyPiece(s string) string {
	if r := []rune(s); len(r) > notifyPieceCap {
		return string(r[:notifyPieceCap])
	}
	return s
}

// roomAlertMessage composes the desktop text of a room alert. The hotel and the
// keywords are outside text and are cut so the price always survives the cap.
func roomAlertMessage(hotel string, rooms int, keywords string, price float64, currency string) string {
	msg := fmt.Sprintf("%s: %d matching room(s) found [%s]",
		clipNotifyPiece(hotel), rooms, clipNotifyPiece(keywords))
	if price > 0 {
		msg += fmt.Sprintf(" from %.0f %s", price, currency)
	}
	return msg
}

// linuxBody makes a body safe for notify-send. A body is markup on most
// desktops and plain text on others, and no single escape suits both, so the
// three markup characters show as look-alikes. A backslash is doubled because
// notify-send reads backslash sequences in the body.
var linuxBody = strings.NewReplacer(
	`\`, `\\`,
	"<", string(rune(0x2039)),
	">", string(rune(0x203a)),
	"&", "+",
)

// notifyCommand builds the helper command for one platform: the executable, its
// arguments, and extra environment entries. An unknown platform builds nothing.
func notifyCommand(goos, title, message string) (name string, args, env []string) {
	title, message = sanitizeNotifyText(title), sanitizeNotifyText(message)
	switch goos {
	case "darwin":
		return "osascript", []string{
			"-e", "on run argv",
			"-e", notifyOSARead,
			"-e", notifyOSAShow,
			"-e", "end run",
			"notify", title, message,
		}, nil
	case "linux":
		return "notify-send", []string{"--", linuxBody.Replace(title), linuxBody.Replace(message)}, nil
	case "windows":
		return "powershell",
			[]string{"-NoProfile", "-NonInteractive", "-Command", notifyPSRead + notifyPSShowHalf()},
			[]string{notifyEnvTitle + "=" + title, notifyEnvMessage + "=" + message}
	}
	return "", nil, nil
}
