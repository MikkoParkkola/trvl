package watch

// RED STUB (MIK-11546). These declarations exist only so the new tests compile
// and fail on behaviour. The fix replaces every body in this file.

const (
	// notifyEnvTitle and notifyEnvMessage name the environment entries that
	// carry the notification text to PowerShell.
	notifyEnvTitle   = "TRVL_NOTIFY_TITLE"
	notifyEnvMessage = "TRVL_NOTIFY_MESSAGE"

	// notifyPSRead reads the two values out of the environment.
	notifyPSRead = ""
	// notifyPSShow shows the balloon from the values notifyPSRead read.
	notifyPSShow = ""

	// notifyOSARead and notifyOSAShow are the AppleScript halves: the first
	// takes the two values from the script arguments, the second shows them.
	notifyOSARead = ""
	notifyOSAShow = ""

	// notifyTextCap is the longest notification text, in runes.
	notifyTextCap = 255
	// notifyPieceCap is the longest outside piece (hotel, route, keywords)
	// that goes into a message, in runes.
	notifyPieceCap = 60
)

// sanitizeNotifyText turns control and bidi characters into spaces and cuts the
// text to notifyTextCap runes.
func sanitizeNotifyText(s string) string { return s }

// clipNotifyPiece cuts one outside piece to notifyPieceCap runes.
func clipNotifyPiece(s string) string { return s }

// roomAlertMessage composes the desktop text of a room alert. The hotel and the
// keywords are outside text and are cut so the price always survives the cap.
func roomAlertMessage(hotel string, rooms int, keywords string, price float64, currency string) string {
	return ""
}

// notifyCommand builds the helper command for one platform: the executable, its
// arguments, and extra environment entries.
func notifyCommand(goos, title, message string) (name string, args, env []string) {
	return "", nil, nil
}
