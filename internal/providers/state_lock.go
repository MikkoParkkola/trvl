package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// How long a writer waits for the shared state lock (#919). Variables so the
// tests can shorten them.
var (
	explicitLockWait = 10 * time.Second // user actions: enable, disable, offer answers
	healthLockWait   = time.Second      // success and failure counters on the search path
)

// errNoChange lets an operation skip its write, for example an offer another
// process answered first.
var errNoChange = errors.New("providers: no state change")

// readStateFile decodes the state file. Absent means empty; a file that cannot
// be read or decoded is an error, so no writer replaces what it does not understand.
func (r *Registry) readStateFile() (sourceRegistryState, error) {
	out := sourceRegistryState{SchemaVersion: 1, Providers: map[string]sourceProviderState{}}
	raw, err := os.ReadFile(r.statePath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return out, nil
	case err != nil:
		return out, fmt.Errorf("providers: open state file: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("providers: decode state file: %w", err)
	}
	if out.Providers == nil {
		out.Providers = map[string]sourceProviderState{}
	}
	return out, nil
}

// putRecordLocked copies a stored record into the live registry; ids this
// binary does not ship are ignored.
func (r *Registry) putRecordLocked(id string, rec sourceProviderState) {
	c := r.configs[id]
	if c == nil {
		return
	}
	r.enabled[id] = rec.Enabled
	c.Consent = rec.Consent
	c.LastSuccess, c.LastError, c.LastErrorAt, c.ErrorCount = rec.LastSuccess, rec.LastError, rec.LastErrorAt, rec.ErrorCount
}

// recordOfLocked is the live registry's view of one provider as a stored record.
func (r *Registry) recordOfLocked(id string) sourceProviderState {
	c := r.configs[id]
	if c == nil {
		return sourceProviderState{}
	}
	return sourceProviderState{Enabled: r.enabled[id], Consent: c.Consent,
		LastSuccess: c.LastSuccess, LastError: c.LastError, LastErrorAt: c.LastErrorAt, ErrorCount: c.ErrorCount}
}

// mutateState is the single writer of the state file. While holding a lock
// shared by every trvl process it rereads the file, brings memory up to date,
// applies op to a copy of the current record for id, writes the whole decoded
// map back with an atomic replace (entries for other ids, including ones this
// binary lacks, go back untouched), and publishes the record to memory only
// after that write. The file lock is taken before r.mu: waiting on another
// process never blocks this process's readers.
func (r *Registry) mutateState(id string, explicit bool, op func(*sourceProviderState) error) error {
	wait := healthLockWait
	if explicit {
		wait = explicitLockWait
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	release, err := filelock.Lock(ctx, r.statePath+".lock")
	if err != nil {
		return fmt.Errorf("providers: state lock: %w", err)
	}
	defer release()

	r.mu.Lock()
	defer r.mu.Unlock()
	disk, err := r.readStateFile()
	if err != nil {
		return err
	}
	for other, stored := range disk.Providers {
		r.putRecordLocked(other, stored)
	}
	rec, found := disk.Providers[id]
	if !found {
		rec = r.recordOfLocked(id)
	}
	if err := op(&rec); err != nil {
		if errors.Is(err, errNoChange) {
			return nil
		}
		return err
	}
	disk.Providers[id] = rec
	if err := atomicjson.Write(r.statePath, disk); err != nil {
		return fmt.Errorf("providers: save state file: %w", err)
	}
	r.putRecordLocked(id, rec)
	return nil
}

// recordHealth stores a success or failure count. A search never waits long
// for it and never fails on it: when locking or writing fails, only memory
// changes.
func (r *Registry) recordHealth(id string, op func(*sourceProviderState)) {
	if r.mutateState(id, false, func(rec *sourceProviderState) error { op(rec); return nil }) == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.recordOfLocked(id)
	op(&rec)
	r.putRecordLocked(id, rec)
}

// ships reports whether id is a provider this binary carries; writers never
// create state for anything else.
func (r *Registry) ships(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.configs[id] != nil
}

// domainOf is the endpoint domain a consent record names for id.
func (r *Registry) domainOf(id string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if c := r.configs[id]; c != nil {
		return c.EndpointDomain()
	}
	return ""
}

func (r *Registry) markShippedSuccess(id string) {
	if !r.ships(id) {
		return
	}
	now := time.Now()
	r.recordHealth(id, func(rec *sourceProviderState) {
		rec.LastSuccess, rec.ErrorCount = now, 0
	})
}

func (r *Registry) markShippedError(id, msg string) {
	if !r.ships(id) {
		return
	}
	now := time.Now()
	r.recordHealth(id, func(rec *sourceProviderState) {
		rec.ErrorCount++
		rec.LastError, rec.LastErrorAt = msg, now
	})
}

func (r *Registry) resetShippedBreaker(id string) error {
	if !r.ships(id) {
		return fmt.Errorf("providers: %s not found", id)
	}
	return r.mutateState(id, true, func(rec *sourceProviderState) error {
		rec.ErrorCount, rec.LastError, rec.LastErrorAt = 0, "", time.Time{}
		return nil
	})
}

// disableShipped is Delete for a shipped provider: off, and no consent record.
func (r *Registry) disableShipped(id string) error {
	if !r.ships(id) {
		return fmt.Errorf("providers: %s not found", id)
	}
	return r.mutateState(id, true, func(rec *sourceProviderState) error {
		rec.Enabled, rec.Consent = false, nil
		return nil
	})
}

// enableShipped records an enable: the caller's consent and, when enable is
// set, the enabled flag. Health counters stay as stored; the caller's copy of
// them may be out of date.
func (r *Registry) enableShipped(id string, consent *ConsentRecord, enable bool) error {
	var own *ConsentRecord
	if consent != nil {
		c := *consent
		own = &c
	}
	return r.mutateState(id, true, func(rec *sourceProviderState) error {
		rec.Consent = own
		if enable {
			rec.Enabled = true
		}
		return nil
	})
}
