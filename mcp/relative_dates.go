package mcp

import (
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// isoDateText marks a tool property as a date: its schema description names the
// ISO format. Nothing is listed by hand; TestDateLikeToolPropertiesCarryTheMarker
// fails for a date-like property that lacks it (MIK-11198).
const isoDateText = "YYYY-MM-DD"

// resolveDateArgs returns args with today and tomorrow rewritten to ISO dates,
// in the zone of now, for every string property whose description carries the
// date marker. It returns a copy and leaves the caller's map alone. The server
// runs locally over stdio, so now is the user's own clock and zone; over HTTP it
// is the server's.
func resolveDateArgs(def ToolDef, args map[string]any, now time.Time) map[string]any {
	var out map[string]any
	for name, prop := range def.InputSchema.Properties {
		if prop.Type != "string" || !strings.Contains(prop.Description, isoDateText) {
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
		}
	}
	if out == nil {
		return args
	}
	return out
}

// resolveToolDates is resolveDateArgs for the named tool, with the current
// clock. A tool with no published schema is left as it is.
func (s *Server) resolveToolDates(name string, args map[string]any) map[string]any {
	def, ok := s.toolDefs[name]
	if !ok {
		return args
	}
	return resolveDateArgs(def, args, time.Now())
}
