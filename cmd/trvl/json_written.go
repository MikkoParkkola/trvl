package main

// ownJSONError marks the error of a command that already printed its own JSON
// before it failed. main's generic JSON error object skips such an error, so a
// failed run leaves one JSON object on stdout, not two (MIK-11568).
type ownJSONError struct{ err error }

func (e ownJSONError) Error() string { return e.err.Error() }
func (e ownJSONError) Unwrap() error { return e.err }

// afterOwnJSON marks err as returned after the command printed its own JSON.
// The error itself is unchanged for errors.Is, errors.As and its message.
func afterOwnJSON(err error) error {
	if err == nil {
		return nil
	}
	return ownJSONError{err: err}
}
