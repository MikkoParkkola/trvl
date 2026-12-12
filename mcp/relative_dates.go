package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// isoDateText marks a tool property as a date: its schema description names the
// ISO format. Nothing is listed by hand; TestDateLikeToolPropertiesCarryTheMarker
// fails for a date-like property that lacks it (MIK-11198).
const isoDateText = models.ISODateMarker

// dateResolution records one relative date a call used and what it became.
type dateResolution struct{ Name, Word, ISO string }

type ctxKey int

const (
	invocationNowKey ctxKey = iota
	dateRecorderKey
)

// withInvocationNow stores the instant a call was resolved at. Every date check
// the handler runs reads it back, so one call has one clock.
func withInvocationNow(ctx context.Context, now time.Time) context.Context {
	return context.WithValue(ctx, invocationNowKey, now)
}

// invocationNow is the call's clock, or the wall clock outside a call.
func invocationNow(ctx context.Context) time.Time {
	if t, ok := ctx.Value(invocationNowKey).(time.Time); ok {
		return t
	}
	return time.Now()
}

// dateRecorder collects the resolutions of one call. The router resolves a
// second time for its target, inside the handler, so both land here.
type dateRecorder struct {
	mu   sync.Mutex
	list []dateResolution
}

func (r *dateRecorder) add(res []dateResolution) {
	r.mu.Lock()
	r.list = append(r.list, res...)
	r.mu.Unlock()
}

// note is the sentence added to a reply that used relative dates: what each
// word became and the zone it was read in. Empty when nothing was resolved.
func (r *dateRecorder) note(now time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.list) == 0 {
		return ""
	}
	sort.Slice(r.list, func(i, j int) bool { return r.list[i].Name < r.list[j].Name })
	var parts []string
	for _, d := range r.list {
		parts = append(parts, fmt.Sprintf("%s %q = %s", d.Name, d.Word, d.ISO))
	}
	zone, offset := now.Zone()
	return fmt.Sprintf("Relative dates were resolved in the server's time zone (%s, UTC%+03d:%02d): %s.",
		zone, offset/3600, abs(offset%3600)/60, strings.Join(parts, "; "))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// clockNow is the server's clock for a call; tests replace it.
func (s *Server) clockNow() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// withDateRecorder gives ctx a recorder and returns it.
func withDateRecorder(ctx context.Context) (context.Context, *dateRecorder) {
	r := &dateRecorder{}
	return context.WithValue(ctx, dateRecorderKey, r), r
}

// resolveDateArgs returns args with today and tomorrow rewritten to ISO dates,
// in the zone of now, for every string property whose description carries the
// date marker, with a record of each rewrite. It returns a copy and leaves the
// caller's map alone. The server runs locally over stdio, so now is the user's
// own clock and zone; over HTTP it is the server's, which the reply and the
// tool descriptions say.
func resolveDateArgs(def ToolDef, args map[string]any, now time.Time) (map[string]any, []dateResolution) {
	var out map[string]any
	var done []dateResolution
	for name, prop := range def.InputSchema.Properties {
		if !isDateProperty(prop) {
			continue
		}
		raw, ok := args[name].(string)
		if !ok {
			continue
		}
		if resolved := models.ResolveDate(raw, now); resolved != raw {
			if out == nil {
				out = make(map[string]any, len(args))
				for k, v := range args {
					out[k] = v
				}
			}
			out[name] = resolved
			done = append(done, dateResolution{Name: name, Word: strings.TrimSpace(raw), ISO: resolved})
		}
	}
	if out == nil {
		return args, nil
	}
	return out, done
}

// resolveToolDates is resolveDateArgs for the named tool on the call's clock,
// noting what it did on the call's recorder. A tool with no published schema is
// left as it is.
func (s *Server) resolveToolDates(ctx context.Context, name string, args map[string]any) map[string]any {
	def, ok := s.toolDefs[name]
	if !ok {
		return args
	}
	out, done := resolveDateArgs(def, args, invocationNow(ctx))
	if r, ok := ctx.Value(dateRecorderKey).(*dateRecorder); ok && len(done) > 0 {
		r.add(done)
	}
	return out
}

// relativeDateNote is the sentence appended to the description of every tool
// that takes a date.
const relativeDateNote = " Dates also accept today and tomorrow, read in the server's time zone."

// isDateProperty is the one test for a date input: a string property whose
// description carries the ISO marker.
func isDateProperty(p Property) bool {
	return p.Type == "string" && strings.Contains(p.Description, isoDateText)
}

// withRelativeDateNote adds relativeDateNote to a tool that has a date property.
func withRelativeDateNote(def ToolDef) ToolDef {
	for _, p := range def.InputSchema.Properties {
		if isDateProperty(p) {
			def.Description += relativeDateNote
			return def
		}
	}
	return def
}

