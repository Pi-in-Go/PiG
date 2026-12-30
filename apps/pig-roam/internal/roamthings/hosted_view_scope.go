package roamthings

import "context"

// Hosted-view context scope (`useHostedView`, `InHostedView`): tracks whether execution
// is inside a hosted view (e.g. an app's session pane) vs the page's top view.
// Upstream: apps/p4/src/things/hosted-view-scope.ts.

type hostedViewContextKey struct{}

// WithHostedView returns a derived context marked as running inside a hosted view.
func WithHostedView(ctx context.Context) context.Context {
	return context.WithValue(ctx, hostedViewContextKey{}, true)
}

// IsHostedView reports whether ctx is inside a hosted view (false in the page's top view).
func IsHostedView(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(hostedViewContextKey{}).(bool)
	return v
}
