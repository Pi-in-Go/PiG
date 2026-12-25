// SPDX-License-Identifier: MIT

// PublicAddresses and PublicBase server-side registry seam, ported from upstream
// earendil-works/pi apps/roam/src/things/{contract.server.ts,public-base.ts,public-address-object.ts}
// at commit cd9c7cd4bcb93a318d99a7d6e2ccc9cea3aac6c7 (not present in the v1.10.0 apps/p4 pin).
package things

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

// PublicAddressKind discriminates relay vs host public address contributions.
type PublicAddressKind string

const (
	// PublicAddressRelay is a relay endpoint reaching the server from anywhere.
	PublicAddressRelay PublicAddressKind = "relay"
	// PublicAddressHost is a direct host origin the server answers on itself.
	PublicAddressHost PublicAddressKind = "host"
)

// publicAddressRank orders kinds best-first: relay before host.
var publicAddressRank = []PublicAddressKind{PublicAddressRelay, PublicAddressHost}

// PublicAddress is a plugin's contribution to PublicAddresses.
//   - kind == "relay": Base (no trailing "/") and JoinURL (no trailing "/").
//   - kind == "host": Origin (no trailing "/").
type PublicAddress struct {
	Kind    PublicAddressKind `json:"kind"`
	Base    string            `json:"base,omitempty"`
	JoinURL string            `json:"joinUrl,omitempty"`
	Origin  string            `json:"origin,omitempty"`
}

// PublicBase is the derived view exposed to pages:
//   - Base is the best public address base (relay.Base else host.Origin; empty when none).
//   - Host is the direct host origin (host.Origin; empty when none), used for links that must not pass a relay.
type PublicBase struct {
	Base string `json:"base"`
	Host string `json:"host"`
}

// RegistryConflict records a second contribution of an already-claimed PublicAddressKind.
type RegistryConflict struct {
	Kind       string // always "registry_conflict"
	AddressKey PublicAddressKind
	Plugin     string
	KeptPlugin string
}

// ValidatePublicAddress checks that addr has a known kind and valid http/https URLs
// with non-empty hostnames and no userinfo, query, or fragment.
func ValidatePublicAddress(addr PublicAddress) (PublicAddress, error) {
	switch addr.Kind {
	case PublicAddressRelay:
		base, err := normalizePublicURL(addr.Base)
		if err != nil {
			return PublicAddress{}, fmt.Errorf("relay base: %w", err)
		}
		joinURL, err := normalizePublicURL(addr.JoinURL)
		if err != nil {
			return PublicAddress{}, fmt.Errorf("relay joinUrl: %w", err)
		}
		return PublicAddress{Kind: PublicAddressRelay, Base: base, JoinURL: joinURL}, nil
	case PublicAddressHost:
		origin, err := normalizePublicURL(addr.Origin)
		if err != nil {
			return PublicAddress{}, fmt.Errorf("host origin: %w", err)
		}
		return PublicAddress{Kind: PublicAddressHost, Origin: origin}, nil
	default:
		return PublicAddress{}, fmt.Errorf("unknown public address kind %q", addr.Kind)
	}
}

func normalizePublicURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("URL must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("unsupported scheme %q (want http or https)", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", errors.New("URL must include a host")
	}
	if u.User != nil {
		return "", errors.New("URL must not include credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("URL must not include query or fragment")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// PublicAddressRegistry composes PublicAddresses contributions from plugins in
// deterministic registration order (first non-nil per kind kept; duplicates reported)
// and derives PublicBase + invite URLs.
type PublicAddressRegistry struct {
	mu        sync.RWMutex
	order     []string
	entries   map[string]*PublicAddress
	onReport  func(RegistryConflict)
	listeners map[int]func(PublicBase)
	nextSubID int
}

// NewPublicAddressRegistry constructs an empty PublicAddressRegistry.
// onReport (optional) receives RegistryConflict notifications when a second plugin
// contributes a kind already claimed by an earlier plugin.
func NewPublicAddressRegistry(onReport func(RegistryConflict)) *PublicAddressRegistry {
	return &PublicAddressRegistry{
		entries:   make(map[string]*PublicAddress),
		onReport:  onReport,
		listeners: make(map[int]func(PublicBase)),
	}
}

// Set records or updates plugin's contribution. Passing nil withdraws it.
func (r *PublicAddressRegistry) Set(plugin string, addr *PublicAddress) error {
	name := strings.TrimSpace(plugin)
	if name == "" {
		return errors.New("plugin name must not be empty")
	}
	var normalized *PublicAddress
	if addr != nil {
		v, err := ValidatePublicAddress(*addr)
		if err != nil {
			return err
		}
		normalized = &v
	}

	r.mu.Lock()
	if _, seen := r.entries[name]; !seen {
		r.order = append(r.order, name)
	}
	r.entries[name] = normalized
	ranked, conflicts := r.composeLocked()
	base := derivePublicBase(ranked)
	report := r.onReport
	subs := make([]func(PublicBase), 0, len(r.listeners))
	for _, fn := range r.listeners {
		subs = append(subs, fn)
	}
	r.mu.Unlock()

	if report != nil {
		for _, c := range conflicts {
			report(c)
		}
	}
	for _, fn := range subs {
		fn(base)
	}
	return nil
}

// Snapshot returns the currently composed public addresses ranked best-first
// (relay before host). Returns an empty non-nil slice when none are contributed.
func (r *PublicAddressRegistry) Snapshot() []PublicAddress {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ranked, _ := r.composeLocked()
	return ranked
}

// Base returns the derived PublicBase (best Base and direct Host origin).
func (r *PublicAddressRegistry) Base() PublicBase {
	return derivePublicBase(r.Snapshot())
}

// InviteURL formats an invite link using the highest-ranked public address:
//   - relay: <joinUrl>/<token>
//   - host:  <origin><invitePath>#<token>
//   - none:  <invitePath>#<token>
func (r *PublicAddressRegistry) InviteURL(invitePath, token string) string {
	ranked := r.Snapshot()
	if len(ranked) == 0 {
		return invitePath + "#" + token
	}
	first := ranked[0]
	if first.Kind == PublicAddressRelay {
		return first.JoinURL + "/" + token
	}
	return first.Origin + invitePath + "#" + token
}

// Subscribe registers fn to receive PublicBase updates whenever contributions change.
// Returns an unsubscribe function.
func (r *PublicAddressRegistry) Subscribe(fn func(PublicBase)) func() {
	r.mu.Lock()
	id := r.nextSubID
	r.nextSubID++
	r.listeners[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.listeners, id)
		r.mu.Unlock()
	}
}

func (r *PublicAddressRegistry) composeLocked() ([]PublicAddress, []RegistryConflict) {
	byKind := make(map[PublicAddressKind]PublicAddress, len(publicAddressRank))
	ownerByKind := make(map[PublicAddressKind]string, len(publicAddressRank))
	var conflicts []RegistryConflict

	for _, plugin := range r.order {
		addr := r.entries[plugin]
		if addr == nil {
			continue
		}
		if kept, exists := ownerByKind[addr.Kind]; exists {
			conflicts = append(conflicts, RegistryConflict{
				Kind:       "registry_conflict",
				AddressKey: addr.Kind,
				Plugin:     plugin,
				KeptPlugin: kept,
			})
			continue
		}
		byKind[addr.Kind] = *addr
		ownerByKind[addr.Kind] = plugin
	}

	out := make([]PublicAddress, 0, len(byKind))
	for _, kind := range publicAddressRank {
		if addr, ok := byKind[kind]; ok {
			out = append(out, addr)
		}
	}
	return out, conflicts
}

func derivePublicBase(ranked []PublicAddress) PublicBase {
	var out PublicBase
	if len(ranked) > 0 {
		if ranked[0].Kind == PublicAddressRelay {
			out.Base = ranked[0].Base
		} else {
			out.Base = ranked[0].Origin
		}
	}
	for _, addr := range ranked {
		if addr.Kind == PublicAddressHost {
			out.Host = addr.Origin
			break
		}
	}
	return out
}
