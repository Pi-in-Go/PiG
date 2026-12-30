package roamapi

import (
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Chord call scope from Durable code (apps/p4/src/api/v1/worker/chord-scope.ts).

type chordHostContextKey struct{}

// WithChordHost attaches the session worker's host to ctx so Chord and Hold
// can access it in downstream calls.
func WithChordHost(h host.Host, ctx context.Context) context.Context {
	return context.WithValue(ctx, chordHostContextKey{}, h)
}

func hostOfContext(caller string, ctx context.Context) (host.Host, error) {
	if ctx == nil {
		return nil, errors.New(caller + ": this context carries no worker host (not a harness context)")
	}
	h, ok := ctx.Value(chordHostContextKey{}).(host.Host)
	if !ok || h == nil {
		return nil, errors.New(caller + ": this context carries no worker host (not a harness context)")
	}
	return h, nil
}

// Chord runs fn in a root call scope of the worker host carried by ctx,
// releasing its references when fn settles.
func Chord[T any](ctx context.Context, fn func(c host.Ctx) (T, error)) (T, error) {
	var zero T
	h, err := hostOfContext("chord", ctx)
	if err != nil {
		return zero, err
	}
	res, rootErr := h.Root(func(c host.Ctx) (any, error) {
		return fn(c)
	}, ctx, host.RootOptions{})
	if rootErr != nil {
		return zero, rootErr
	}
	if res == nil {
		return zero, nil
	}
	return res.(T), nil
}

// Hold returns a reference to typ(params) held as the session's worker until
// ctx is canceled, releasing it automatically on cancellation.
// Returns an error before holding when ctx carries no worker host, cannot be
// canceled (ctx.Done() == nil), or is already canceled.
func Hold(ctx context.Context, typ *contracts.Contract, params any, options ...host.GetOptions) (*host.Reference, error) {
	h, err := hostOfContext("hold", ctx)
	if err != nil {
		return nil, err
	}
	done := ctx.Done()
	if done == nil {
		return nil, errors.New("hold: this context has no abort signal (nothing would release the hold)")
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.New("hold: this context is aborted already")
	}
	var opts host.GetOptions
	if len(options) > 0 {
		opts = options[0]
	}
	ref, err := h.Hold(ctx, typ, params, opts)
	if err != nil {
		return nil, err
	}
	go func() {
		<-done
		ref.Release()
	}()
	return ref, nil
}
