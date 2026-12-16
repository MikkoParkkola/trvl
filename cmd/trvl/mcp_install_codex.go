package main

import "time"

// Seams for the MIK-11428 Codex delegation, with their production values.
var (
	// codexDeadline is the one deadline shared by every Codex subprocess call.
	codexDeadline = 30 * time.Second
	// installBinaryPath names the trvl binary written into the client config.
	installBinaryPath = trvlBinaryPath
)
