package mcp

import "context"

// Watch ownership (MIK-11359). A watch belongs to the subject that created it.
// The HTTP layer works the subject out from the token once, the request carries
// it, and the tool and resource handlers read it back: they never see the token.
//
// The local subject is the empty owner: stdio, the CLI, the operator's static
// tokens (--token, --read-token, --write-token), the no-auth loopback mode, and
// every watch stored before owners existed. An OAuth caller is "oauth:", the
// claim its identity came from (sub, user or client) and its value.

type ownerKey struct{}

// ownerOfAccess maps an authenticated request to the owner of its watches.
func ownerOfAccess(access RequestAccess) string {
	if access.Source == "oauth" {
		return "oauth:" + access.SubjectKind + ":" + access.Subject
	}
	return ""
}

// withOwner puts the request's owner on a handler's context.
func withOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// ownerFrom is the owner of the call; the local subject when none was set.
func ownerFrom(ctx context.Context) string {
	owner, _ := ctx.Value(ownerKey{}).(string)
	return owner
}
