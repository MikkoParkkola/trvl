package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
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

// stateSchema is the provider-state.json format this binary writes. A file
// from a newer format is never rewritten: fields it added would be lost.
const stateSchema = 1

// stateDoc keeps the state file as raw JSON, so a rewrite changes only the
// one record it means to; every other value survives the rewrite (its JSON
// spacing may change): records of providers this binary lacks, and fields a
// newer trvl added to any record.
type stateDoc struct {
	top   map[string]json.RawMessage
	provs map[string]json.RawMessage
}

// readRawState decodes the state file. Absent means empty; an unreadable or
// undecodable file, or one from a newer format, is an error, so no writer
// replaces what it does not understand.
func (r *Registry) readRawState() (*stateDoc, map[string]sourceProviderState, error) {
	doc := &stateDoc{top: map[string]json.RawMessage{}, provs: map[string]json.RawMessage{}}
	recs := map[string]sourceProviderState{}
	data, err := os.ReadFile(r.statePath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		doc.top["schema_version"] = json.RawMessage(fmt.Sprint(stateSchema))
		return doc, recs, nil
	case err != nil:
		return nil, nil, fmt.Errorf("providers: open state file: %w", err)
	}
	if err := json.Unmarshal(data, &doc.top); err != nil {
		return nil, nil, fmt.Errorf("providers: decode state file: %w", err)
	}
	if doc.top == nil { // the file holds a bare null
		doc.top = map[string]json.RawMessage{"schema_version": json.RawMessage(fmt.Sprint(stateSchema))}
	}
	if err := exactKeys(doc.top, []string{"schema_version", "providers"}); err != nil {
		return nil, nil, fmt.Errorf("providers: state file: %w", err)
	}
	var version int
	if v, ok := doc.top["schema_version"]; ok {
		if err := json.Unmarshal(v, &version); err != nil {
			return nil, nil, fmt.Errorf("providers: decode state version: %w", err)
		}
	}
	if version > stateSchema {
		return nil, nil, fmt.Errorf("providers: state file uses format %d, newer than this trvl (%d); upgrade trvl", version, stateSchema)
	}
	if p, ok := doc.top["providers"]; ok && string(p) != "null" {
		if err := json.Unmarshal(p, &doc.provs); err != nil {
			return nil, nil, fmt.Errorf("providers: decode provider records: %w", err)
		}
	}
	for id, blob := range doc.provs {
		var keys map[string]json.RawMessage
		if json.Unmarshal(blob, &keys) == nil {
			if err := exactKeys(keys, recordKeys); err != nil {
				return nil, nil, fmt.Errorf("providers: record %s: %w", id, err)
			}
		}
		var rec sourceProviderState
		if err := json.Unmarshal(blob, &rec); err != nil {
			return nil, nil, fmt.Errorf("providers: decode record %s: %w", id, err)
		}
		recs[id] = rec
	}
	return doc, recs, nil
}

// setRecord writes rec into the record for id, keeping any fields this binary
// does not know about.
func (d *stateDoc) setRecord(id string, old, rec sourceProviderState) error {
	fields := map[string]json.RawMessage{}
	if blob, ok := d.provs[id]; ok {
		if err := json.Unmarshal(blob, &fields); err != nil {
			return fmt.Errorf("providers: decode record %s: %w", id, err)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	if err := exactKeys(fields, recordKeys); err != nil {
		return fmt.Errorf("providers: record %s: %w", id, err)
	}
	before, err := asFields(old)
	if err != nil {
		return err
	}
	after, err := asFields(rec)
	if err != nil {
		return err
	}
	// Touch only the fields this write changed, so a value this binary
	// cannot fully represent (extra keys inside consent, say) is left as stored.
	for _, k := range recordKeys {
		if string(before[k]) == string(after[k]) {
			continue
		}
		if v, set := after[k]; set {
			fields[k] = v
		} else {
			delete(fields, k) // omitempty: the field is now empty
		}
	}
	blob, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	d.provs[id] = blob
	provs, err := json.Marshal(d.provs)
	if err != nil {
		return err
	}
	d.top["providers"] = provs
	return nil
}

// recordKeys are the JSON fields of sourceProviderState.
var recordKeys = []string{"enabled", "consent", "last_success", "last_error", "last_error_at", "error_count"}

func asFields(rec sourceProviderState) (map[string]json.RawMessage, error) {
	blob, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	return out, json.Unmarshal(blob, &out)
}

// exactKeys refuses a document holding a known key in another capitalisation:
// Go's typed decoder would read it while the raw rewrite would not, and the
// two views would disagree.
func exactKeys(m map[string]json.RawMessage, known []string) error {
	for k := range m {
		for _, want := range known {
			if k != want && strings.EqualFold(k, want) {
				return fmt.Errorf("unexpected key %q (expected %q)", k, want)
			}
		}
	}
	return nil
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
	doc, recs, err := r.readRawState()
	if err != nil {
		return err
	}
	// Disk is the truth: a shipped provider with no stored record is in its
	// default state, whatever this process last held in memory.
	for known := range r.configs {
		r.putRecordLocked(known, recs[known])
	}
	old := recs[id]
	rec := old
	if err := op(&rec); err != nil {
		if errors.Is(err, errNoChange) {
			return nil
		}
		return err
	}
	if err := doc.setRecord(id, old, rec); err != nil {
		return err
	}
	if err := atomicjson.Write(r.statePath, doc.top); err != nil {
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
	r.recordHealth(id, func(rec *sourceProviderState) {
		rec.LastSuccess, rec.ErrorCount = time.Now(), 0 // stamped under the lock, in commit order
	})
}

func (r *Registry) markShippedError(id, msg string) {
	if !r.ships(id) {
		return
	}
	r.recordHealth(id, func(rec *sourceProviderState) {
		rec.ErrorCount++
		rec.LastError, rec.LastErrorAt = msg, time.Now()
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
