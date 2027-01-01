package durable

import "context"

type sessionIDContextKey struct{}

// WithSessionID binds a host session identity to ctx. Tools whose authority is
// scoped by both a session and a durable conversation id read it back with
// SessionIDFromContext.
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, sessionIDContextKey{}, sessionID)
}

// SessionIDFromContext returns the host session identity bound to ctx.
func SessionIDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	id, ok := ctx.Value(sessionIDContextKey{}).(string)
	return id, ok && id != ""
}
