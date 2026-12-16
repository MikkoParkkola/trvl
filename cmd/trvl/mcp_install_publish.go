package main

import (
	"io"
	"os"
)

// Seams for tests of the config and backup publishing (MIK-11425). Each injected
// operation is one package-level function variable; production never reassigns them.
var (
	// stageWrite writes the bytes of a staged (or, before the change, in-place) file.
	stageWrite = func(w io.Writer, data []byte) error {
		_, err := w.Write(data)
		return err
	}
	// renameFile publishes a staged file onto its destination.
	renameFile = os.Rename
	// afterStage runs once both files are staged, before the config is re-read and
	// before anything is published.
	afterStage = func() {}
)
