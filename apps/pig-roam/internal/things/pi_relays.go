// SPDX-License-Identifier: MIT

// PiRelays server-side registry seam, ported from upstream earendil-works/pi
// apps/roam/src/things/{contract.server.ts,pi-relays.ts} at commit
// cd9c7cd4bcb93a318d99a7d6e2ccc9cea3aac6c7 (not present in the v1.10.0 apps/p4 pin).
package things

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// PiLookUpKind discriminates the outcome of a relay lookup.
type PiLookUpKind string

const (
	// PiLookUpNotClaimed means no relay knows the server ID or the route is not a page route.
	PiLookUpNotClaimed PiLookUpKind = "notClaimed"
	// PiLookUpFound means the answering relay knows the server ID and describes it in Fields.
	PiLookUpFound PiLookUpKind = "pi"
	// PiLookUpSignedOut means the server is not signed in to the answering relay.
	PiLookUpSignedOut PiLookUpKind = "signedOut"
	// PiLookUpUnreachable means the answering relay could not be reached.
	PiLookUpUnreachable PiLookUpKind = "unreachable"
)

// PiLookUp is the result of asking registered relay plugins about a server ID.
type PiLookUp struct {
	Kind   PiLookUpKind      `json:"kind"`
	Relay  string            `json:"relay,omitempty"`
	Fields map[string]string `json:"pi,omitempty"`
}

// PiRelay is a single relay plugin's lookup implementation.
// Returning (nil, nil) indicates the relay does not claim the server ID so the next relay is asked.
type PiRelay interface {
	LookUp(ctx context.Context, serverID string) (*PiLookUp, error)
}

// PiRelayFunc adapts a function to PiRelay.
type PiRelayFunc func(ctx context.Context, serverID string) (*PiLookUp, error)

// LookUp calls f(ctx, serverID).
func (f PiRelayFunc) LookUp(ctx context.Context, serverID string) (*PiLookUp, error) {
	return f(ctx, serverID)
}

var reservedBaseSegments = map[string]struct{}{
	"_pi-roam": {},
	"_p4":      {},
}

// IsPageRoute reports whether route (path, optional query/fragment) can open a page.
// It rejects routes whose first decoded segment is under the base prefixes (/_pi-roam/ or /_p4/),
// routes with malformed percent-encoding or invalid UTF-8, dot segments (. or ..), or segments
// decoding to /, \, or NUL. Query and fragment contents are ignored.
func IsPageRoute(route string) bool {
	beforeQuery := route
	if idx := strings.IndexAny(beforeQuery, "?#"); idx >= 0 {
		beforeQuery = beforeQuery[:idx]
	}
	pathPart := strings.TrimPrefix(beforeQuery, "/")
	rawSegments := strings.Split(pathPart, "/")
	for i, raw := range rawSegments {
		decoded, err := url.PathUnescape(raw)
		if err != nil || !utf8.ValidString(decoded) {
			return false
		}
		if i == 0 {
			if _, reserved := reservedBaseSegments[decoded]; reserved {
				return false
			}
		}
		if decoded == "." || decoded == ".." {
			return false
		}
		if strings.ContainsAny(decoded, "/\\\x00") {
			return false
		}
	}
	return true
}

// PiRelayRegistry composes registered relay plugins in deterministic plugin-name order.
type PiRelayRegistry struct {
	mu      sync.RWMutex
	relays  map[string]PiRelay
	onError func(plugin string, err error)
}

// NewPiRelayRegistry creates an empty PiRelayRegistry.
// onError (optional) is called when a relay returns an error (or panics) while ctx is not cancelled.
func NewPiRelayRegistry(onError func(plugin string, err error)) *PiRelayRegistry {
	return &PiRelayRegistry{
		relays:  make(map[string]PiRelay),
		onError: onError,
	}
}

// Register adds or replaces plugin's relay.
func (r *PiRelayRegistry) Register(plugin string, relay PiRelay) error {
	name := strings.TrimSpace(plugin)
	if name == "" {
		return errors.New("plugin name must not be empty")
	}
	if relay == nil {
		return errors.New("relay must not be nil")
	}
	r.mu.Lock()
	r.relays[name] = relay
	r.mu.Unlock()
	return nil
}

// Unregister removes plugin's relay.
func (r *PiRelayRegistry) Unregister(plugin string) {
	r.mu.Lock()
	delete(r.relays, strings.TrimSpace(plugin))
	r.mu.Unlock()
}

type namedRelay struct {
	plugin string
	relay  PiRelay
}

func (r *PiRelayRegistry) snapshot() ([]namedRelay, func(string, error)) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.relays))
	for name := range r.relays {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]namedRelay, len(names))
	for i, name := range names {
		out[i] = namedRelay{plugin: name, relay: r.relays[name]}
	}
	return out, r.onError
}

// LookUp asks registered relays in alphabetical plugin order until one claims serverID.
// Non-page routes return PiLookUpNotClaimed immediately without consulting any relay.
func (r *PiRelayRegistry) LookUp(ctx context.Context, serverID, route string) PiLookUp {
	notClaimed := PiLookUp{Kind: PiLookUpNotClaimed}
	if !IsPageRoute(route) {
		return notClaimed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	relays, onError := r.snapshot()
	for _, entry := range relays {
		if ctx.Err() != nil {
			return notClaimed
		}
		answer, err := safeRelayLookUp(ctx, entry.relay, serverID)
		if err != nil {
			if ctx.Err() == nil && onError != nil {
				onError(entry.plugin, err)
			}
			continue
		}
		if answer != nil {
			return *answer
		}
	}
	return notClaimed
}

func safeRelayLookUp(ctx context.Context, relay PiRelay, serverID string) (res *PiLookUp, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("relay panic: %v", rec)
		}
	}()
	return relay.LookUp(ctx, serverID)
}
