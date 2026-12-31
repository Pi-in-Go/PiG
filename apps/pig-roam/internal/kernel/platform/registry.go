// SPDX-License-Identifier: MIT

// Package platform implements the product-neutral, thread-safe platform plugin
// registries (Relays, RolePersons, RelayedIdentities) and policy-lock
// enforcement for PiG Roam.
//
// This package is AST-pure with respect to cmd/roam-verify purity rules:
// synchronization uses built-in Go channels and time is injected via an
// explicit Unix-millisecond clock function rather than ambient wall-clock calls.
package platform

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// Sentinel errors returned (wrapped inside *RegistryError) on fail-closed refusals.
var (
	ErrPolicyLocked    = errors.New("platform registry policy locked")
	ErrInvalidEntry    = errors.New("invalid platform registry entry")
	ErrUnknownRelay    = errors.New("unknown or unregistered relay")
	ErrIdentityExpired = errors.New("relayed identity expired")
	ErrNotFound        = errors.New("platform registry entry not found")
)

// Error codes emitted in RegistryError.Code.
const (
	CodePolicyLocked    = "ERR_POLICY_LOCKED"
	CodeInvalidEntry    = "ERR_INVALID_ENTRY"
	CodeUnknownRelay    = "ERR_UNKNOWN_RELAY"
	CodeIdentityExpired = "ERR_IDENTITY_EXPIRED"
)

// RegistryError is a deterministic, typed refusal returned by platform registries.
type RegistryError struct {
	Code   string
	Detail string
	Err    error
}

func (e *RegistryError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Detail)
}

func (e *RegistryError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func registryErr(code, detail string, sentinel error) *RegistryError {
	return &RegistryError{Code: code, Detail: detail, Err: sentinel}
}

// RelayStatus describes the operational state of a registered relay.
type RelayStatus string

const (
	RelayStatusActive   RelayStatus = "active"
	RelayStatusDegraded RelayStatus = "degraded"
	RelayStatusOffline  RelayStatus = "offline"
)

// Relay describes a pluggable relay endpoint contributed by a platform or transport plugin.
type Relay struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	BaseURL        string            `json:"baseUrl"`
	Priority       int               `json:"priority"`
	ProviderPlugin string            `json:"providerPlugin"`
	Status         RelayStatus       `json:"status"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

func cloneRelay(r Relay) Relay {
	out := r
	if r.Metadata != nil {
		out.Metadata = maps.Clone(r.Metadata)
	}
	return out
}

// RelayPolicy configures fail-closed admission rules for RelayRegistry.
//
// When PolicyLocked is true, only relays whose normalized Kind and ProviderPlugin
// appear in the configured allowlists are admitted. If PolicyLocked is true and
// DenyAll is true (or both allowlists are empty), all relay registrations are
// rejected fail-closed.
type RelayPolicy struct {
	PolicyLocked     bool
	DenyAll          bool
	AllowedKinds     map[string]bool
	AllowedProviders map[string]bool
}

func cloneNormalizedAllowlist(in map[string]bool) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for k, v := range in {
		if !v {
			continue
		}
		norm := strings.ToLower(strings.TrimSpace(k))
		if norm != "" {
			out[norm] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// RelayRegistry manages registered platform relays with policy-lock enforcement.
type RelayRegistry struct {
	mu               chan struct{}
	policyLocked     bool
	denyAll          bool
	allowedKinds     map[string]bool
	allowedProviders map[string]bool
	relays           map[string]Relay
}

// NewRelayRegistry constructs a thread-safe RelayRegistry governed by policy.
func NewRelayRegistry(policy RelayPolicy) *RelayRegistry {
	return &RelayRegistry{
		mu:               make(chan struct{}, 1),
		policyLocked:     policy.PolicyLocked,
		denyAll:          policy.DenyAll,
		allowedKinds:     cloneNormalizedAllowlist(policy.AllowedKinds),
		allowedProviders: cloneNormalizedAllowlist(policy.AllowedProviders),
		relays:           make(map[string]Relay),
	}
}

func (r *RelayRegistry) lock()   { r.mu <- struct{}{} }
func (r *RelayRegistry) unlock() { <-r.mu }

// PolicyLocked reports whether relay registration is locked to configured allowlists.
func (r *RelayRegistry) PolicyLocked() bool {
	if r == nil {
		return false
	}
	r.lock()
	locked := r.policyLocked
	r.unlock()
	return locked
}

func validateRelayBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", registryErr(CodeInvalidEntry, "relay baseUrl is required", ErrInvalidEntry)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", registryErr(CodeInvalidEntry, fmt.Sprintf("invalid relay baseUrl %q: %v", raw, err), ErrInvalidEntry)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", registryErr(CodeInvalidEntry, fmt.Sprintf("relay baseUrl scheme %q must be http or https", u.Scheme), ErrInvalidEntry)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", registryErr(CodeInvalidEntry, "relay baseUrl host is required", ErrInvalidEntry)
	}
	if u.User != nil {
		return "", registryErr(CodeInvalidEntry, "relay baseUrl must not contain userinfo", ErrInvalidEntry)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", registryErr(CodeInvalidEntry, "relay baseUrl must not contain query or fragment", ErrInvalidEntry)
	}
	u.Scheme = scheme
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

// Register validates and stores (or updates) a relay entry.
func (r *RelayRegistry) Register(relay Relay) error {
	if r == nil {
		return registryErr(CodeInvalidEntry, "relay registry is nil", ErrInvalidEntry)
	}
	relay.ID = strings.TrimSpace(relay.ID)
	relay.Name = strings.TrimSpace(relay.Name)
	relay.Kind = strings.ToLower(strings.TrimSpace(relay.Kind))
	relay.ProviderPlugin = strings.TrimSpace(relay.ProviderPlugin)
	if relay.ID == "" {
		return registryErr(CodeInvalidEntry, "relay id is required", ErrInvalidEntry)
	}
	if relay.Kind == "" {
		return registryErr(CodeInvalidEntry, "relay kind is required", ErrInvalidEntry)
	}
	normalizedURL, err := validateRelayBaseURL(relay.BaseURL)
	if err != nil {
		return err
	}
	relay.BaseURL = normalizedURL
	if relay.Name == "" {
		relay.Name = relay.ID
	}
	switch RelayStatus(strings.ToLower(strings.TrimSpace(string(relay.Status)))) {
	case "", RelayStatusActive:
		relay.Status = RelayStatusActive
	case RelayStatusDegraded:
		relay.Status = RelayStatusDegraded
	case RelayStatusOffline:
		relay.Status = RelayStatusOffline
	default:
		return registryErr(CodeInvalidEntry, fmt.Sprintf("invalid relay status %q", relay.Status), ErrInvalidEntry)
	}

	r.lock()
	defer r.unlock()

	if r.policyLocked {
		if r.denyAll {
			return registryErr(CodePolicyLocked, fmt.Sprintf("policy locked: relay %q (kind=%q) rejected because policy denies all relays", relay.ID, relay.Kind), ErrPolicyLocked)
		}
		if len(r.allowedKinds) == 0 && len(r.allowedProviders) == 0 {
			return registryErr(CodePolicyLocked, fmt.Sprintf("policy locked: relay %q (kind=%q) rejected because no allowlist is configured", relay.ID, relay.Kind), ErrPolicyLocked)
		}
		if len(r.allowedKinds) > 0 && !r.allowedKinds[relay.Kind] {
			return registryErr(CodePolicyLocked, fmt.Sprintf("policy locked: relay kind %q is not allowlisted", relay.Kind), ErrPolicyLocked)
		}
		if len(r.allowedProviders) > 0 {
			normProvider := strings.ToLower(relay.ProviderPlugin)
			if normProvider == "" || !r.allowedProviders[normProvider] {
				return registryErr(CodePolicyLocked, fmt.Sprintf("policy locked: relay provider %q is not allowlisted", relay.ProviderPlugin), ErrPolicyLocked)
			}
		}
	}

	r.relays[relay.ID] = cloneRelay(relay)
	return nil
}

// Unregister removes a relay by ID and reports whether an entry was removed.
func (r *RelayRegistry) Unregister(id string) bool {
	if r == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	r.lock()
	defer r.unlock()
	if _, ok := r.relays[id]; !ok {
		return false
	}
	delete(r.relays, id)
	return true
}

// Get returns a defensive copy of the registered relay with the given ID, regardless of status.
func (r *RelayRegistry) Get(id string) (Relay, bool) {
	if r == nil {
		return Relay{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return Relay{}, false
	}
	r.lock()
	defer r.unlock()
	entry, ok := r.relays[id]
	if !ok {
		return Relay{}, false
	}
	return cloneRelay(entry), true
}

// Resolve returns a defensive copy of the relay with the given ID only if it is active.
func (r *RelayRegistry) Resolve(id string) (Relay, bool) {
	entry, ok := r.Get(id)
	if !ok || entry.Status != RelayStatusActive {
		return Relay{}, false
	}
	return entry, true
}

func sortRelays(list []Relay) {
	slices.SortFunc(list, func(a, b Relay) int {
		if a.Priority != b.Priority {
			if a.Priority > b.Priority {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// List returns defensive copies of all registered relays sorted by Priority descending, then ID ascending.
func (r *RelayRegistry) List() []Relay {
	if r == nil {
		return []Relay{}
	}
	r.lock()
	out := make([]Relay, 0, len(r.relays))
	for _, entry := range r.relays {
		out = append(out, cloneRelay(entry))
	}
	r.unlock()
	sortRelays(out)
	return out
}

// ResolveActive returns defensive copies of all active relays sorted by Priority descending, then ID ascending.
func (r *RelayRegistry) ResolveActive() []Relay {
	if r == nil {
		return []Relay{}
	}
	r.lock()
	out := make([]Relay, 0, len(r.relays))
	for _, entry := range r.relays {
		if entry.Status == RelayStatusActive {
			out = append(out, cloneRelay(entry))
		}
	}
	r.unlock()
	sortRelays(out)
	return out
}

// RolePerson describes a role-bearing identity contributed by an external
// identity or governance plugin.
type RolePerson struct {
	ID             string `json:"id"`
	Subject        string `json:"subject"`
	DisplayName    string `json:"displayName,omitempty"`
	Email          string `json:"email,omitempty"`
	Role           string `json:"role"`
	Source         string `json:"source,omitempty"`
	ProviderPlugin string `json:"providerPlugin,omitempty"`
	Locked         bool   `json:"locked"`
}

// RolePersonRegistry manages role-bearing identities contributed by plugins.
type RolePersonRegistry struct {
	mu      chan struct{}
	persons map[string]RolePerson
}

// NewRolePersonRegistry constructs a thread-safe RolePersonRegistry.
func NewRolePersonRegistry() *RolePersonRegistry {
	return &RolePersonRegistry{
		mu:      make(chan struct{}, 1),
		persons: make(map[string]RolePerson),
	}
}

func (r *RolePersonRegistry) lock()   { r.mu <- struct{}{} }
func (r *RolePersonRegistry) unlock() { <-r.mu }

// Register validates and stores (or updates) a role-bearing person.
// ID, Subject, and Role must be non-empty. A locked entry cannot be overwritten
// by a different provider plugin.
func (r *RolePersonRegistry) Register(person RolePerson) error {
	if r == nil {
		return registryErr(CodeInvalidEntry, "role person registry is nil", ErrInvalidEntry)
	}
	person.ID = strings.TrimSpace(person.ID)
	person.Subject = strings.TrimSpace(person.Subject)
	person.DisplayName = strings.TrimSpace(person.DisplayName)
	person.Email = strings.TrimSpace(person.Email)
	person.Role = strings.TrimSpace(person.Role)
	person.Source = strings.TrimSpace(person.Source)
	person.ProviderPlugin = strings.TrimSpace(person.ProviderPlugin)

	if person.ID == "" {
		return registryErr(CodeInvalidEntry, "role person id is required", ErrInvalidEntry)
	}
	if person.Subject == "" {
		return registryErr(CodeInvalidEntry, "role person subject is required", ErrInvalidEntry)
	}
	if person.Role == "" {
		return registryErr(CodeInvalidEntry, "role person role is required", ErrInvalidEntry)
	}

	r.lock()
	defer r.unlock()

	if existing, ok := r.persons[person.ID]; ok && existing.Locked {
		if existing.ProviderPlugin != person.ProviderPlugin {
			return registryErr(CodePolicyLocked, fmt.Sprintf("role person %q is locked by provider %q", person.ID, existing.ProviderPlugin), ErrPolicyLocked)
		}
	}

	r.persons[person.ID] = person
	return nil
}

// Unregister removes a role person by ID and reports whether an entry was removed.
func (r *RolePersonRegistry) Unregister(id string) bool {
	if r == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	r.lock()
	defer r.unlock()
	if _, ok := r.persons[id]; !ok {
		return false
	}
	delete(r.persons, id)
	return true
}

// Lookup returns the RolePerson registered under id.
func (r *RolePersonRegistry) Lookup(id string) (RolePerson, bool) {
	if r == nil {
		return RolePerson{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return RolePerson{}, false
	}
	r.lock()
	defer r.unlock()
	entry, ok := r.persons[id]
	return entry, ok
}

// LookupBySubject returns the deterministically lowest-ID RolePerson matching subject.
func (r *RolePersonRegistry) LookupBySubject(subject string) (RolePerson, bool) {
	if r == nil {
		return RolePerson{}, false
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return RolePerson{}, false
	}
	r.lock()
	defer r.unlock()
	var (
		found bool
		best  RolePerson
	)
	for _, entry := range r.persons {
		if entry.Subject != subject {
			continue
		}
		if !found || entry.ID < best.ID {
			best = entry
			found = true
		}
	}
	return best, found
}

// List returns all registered role persons sorted deterministically by ID ascending.
func (r *RolePersonRegistry) List() []RolePerson {
	if r == nil {
		return []RolePerson{}
	}
	r.lock()
	out := make([]RolePerson, 0, len(r.persons))
	for _, entry := range r.persons {
		out = append(out, entry)
	}
	r.unlock()
	slices.SortFunc(out, func(a, b RolePerson) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// RelayedIdentity describes a verified identity arriving over a registered relay.
// VerifiedAt and ExpiresAt are Unix millisecond timestamps.
type RelayedIdentity struct {
	ID             string `json:"id"`
	RelayID        string `json:"relayId"`
	RemoteSubject  string `json:"remoteSubject"`
	LocalPersonID  string `json:"localPersonId,omitempty"`
	Audience       string `json:"audience,omitempty"`
	VerifiedAt     int64  `json:"verifiedAt"`
	ExpiresAt      int64  `json:"expiresAt"`
	ProviderPlugin string `json:"providerPlugin,omitempty"`
}

// RelayedIdentityRegistry manages verified identities arriving over registered relays.
// Expired entries and entries referencing unregistered relays are rejected fail-closed.
type RelayedIdentityRegistry struct {
	mu         chan struct{}
	relays     *RelayRegistry
	nowMs      func() int64
	identities map[string]RelayedIdentity
}

// NewRelayedIdentityRegistry constructs a thread-safe RelayedIdentityRegistry bound to relays.
// nowMs supplies the current Unix millisecond timestamp for expiry enforcement.
func NewRelayedIdentityRegistry(relays *RelayRegistry, nowMs func() int64) *RelayedIdentityRegistry {
	return &RelayedIdentityRegistry{
		mu:         make(chan struct{}, 1),
		relays:     relays,
		nowMs:      nowMs,
		identities: make(map[string]RelayedIdentity),
	}
}

func (r *RelayedIdentityRegistry) lock()   { r.mu <- struct{}{} }
func (r *RelayedIdentityRegistry) unlock() { <-r.mu }

func (r *RelayedIdentityRegistry) now() int64 {
	if r == nil || r.nowMs == nil {
		return 0
	}
	return r.nowMs()
}

func isExpiredAt(entry RelayedIdentity, nowMs int64) bool {
	if entry.ExpiresAt <= 0 {
		return true
	}
	if entry.VerifiedAt > 0 && entry.ExpiresAt <= entry.VerifiedAt {
		return true
	}
	if nowMs > 0 && entry.ExpiresAt <= nowMs {
		return true
	}
	return false
}

// Register validates and stores a verified relayed identity.
// It fails closed if required fields are missing, the identity is already expired,
// or RelayID is not currently registered in the backing RelayRegistry.
func (r *RelayedIdentityRegistry) Register(identity RelayedIdentity) error {
	if r == nil {
		return registryErr(CodeInvalidEntry, "relayed identity registry is nil", ErrInvalidEntry)
	}
	identity.ID = strings.TrimSpace(identity.ID)
	identity.RelayID = strings.TrimSpace(identity.RelayID)
	identity.RemoteSubject = strings.TrimSpace(identity.RemoteSubject)
	identity.LocalPersonID = strings.TrimSpace(identity.LocalPersonID)
	identity.Audience = strings.TrimSpace(identity.Audience)
	identity.ProviderPlugin = strings.TrimSpace(identity.ProviderPlugin)

	if identity.ID == "" {
		return registryErr(CodeInvalidEntry, "relayed identity id is required", ErrInvalidEntry)
	}
	if identity.RelayID == "" {
		return registryErr(CodeInvalidEntry, "relayed identity relayId is required", ErrInvalidEntry)
	}
	if identity.RemoteSubject == "" {
		return registryErr(CodeInvalidEntry, "relayed identity remoteSubject is required", ErrInvalidEntry)
	}
	if identity.ExpiresAt <= 0 {
		return registryErr(CodeInvalidEntry, "relayed identity expiresAt must be positive", ErrInvalidEntry)
	}

	now := r.now()
	if isExpiredAt(identity, now) {
		return registryErr(CodeIdentityExpired, fmt.Sprintf("relayed identity %q is expired", identity.ID), ErrIdentityExpired)
	}

	r.lock()
	defer r.unlock()

	if r.relays == nil {
		return registryErr(CodeUnknownRelay, fmt.Sprintf("relay %q is not registered", identity.RelayID), ErrUnknownRelay)
	}
	if _, ok := r.relays.Get(identity.RelayID); !ok {
		return registryErr(CodeUnknownRelay, fmt.Sprintf("relay %q is not registered", identity.RelayID), ErrUnknownRelay)
	}

	r.identities[identity.ID] = identity
	return nil
}

// Unregister removes a relayed identity by ID and reports whether an entry was removed.
func (r *RelayedIdentityRegistry) Unregister(id string) bool {
	if r == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	r.lock()
	defer r.unlock()
	if _, ok := r.identities[id]; !ok {
		return false
	}
	delete(r.identities, id)
	return true
}

// Resolve returns a relayed identity by ID only if it exists, is not expired,
// and its backing relay is still registered.
func (r *RelayedIdentityRegistry) Resolve(id string) (RelayedIdentity, bool) {
	if r == nil {
		return RelayedIdentity{}, false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return RelayedIdentity{}, false
	}
	now := r.now()
	r.lock()
	defer r.unlock()
	entry, ok := r.identities[id]
	if !ok {
		return RelayedIdentity{}, false
	}
	if isExpiredAt(entry, now) {
		return RelayedIdentity{}, false
	}
	if r.relays == nil {
		return RelayedIdentity{}, false
	}
	if _, relayOK := r.relays.Get(entry.RelayID); !relayOK {
		return RelayedIdentity{}, false
	}
	return entry, true
}

// ResolveByRemoteSubject returns the deterministically lowest-ID active relayed
// identity matching relayID and remoteSubject.
func (r *RelayedIdentityRegistry) ResolveByRemoteSubject(relayID, remoteSubject string) (RelayedIdentity, bool) {
	if r == nil {
		return RelayedIdentity{}, false
	}
	relayID = strings.TrimSpace(relayID)
	remoteSubject = strings.TrimSpace(remoteSubject)
	if relayID == "" || remoteSubject == "" {
		return RelayedIdentity{}, false
	}
	now := r.now()
	r.lock()
	defer r.unlock()
	if r.relays == nil {
		return RelayedIdentity{}, false
	}
	if _, relayOK := r.relays.Get(relayID); !relayOK {
		return RelayedIdentity{}, false
	}
	var (
		found bool
		best  RelayedIdentity
	)
	for _, entry := range r.identities {
		if entry.RelayID != relayID || entry.RemoteSubject != remoteSubject {
			continue
		}
		if isExpiredAt(entry, now) {
			continue
		}
		if !found || entry.ID < best.ID {
			best = entry
			found = true
		}
	}
	return best, found
}

// List returns all non-expired relayed identities whose backing relays remain
// registered, sorted deterministically by ID ascending.
func (r *RelayedIdentityRegistry) List() []RelayedIdentity {
	if r == nil {
		return []RelayedIdentity{}
	}
	now := r.now()
	r.lock()
	out := make([]RelayedIdentity, 0, len(r.identities))
	for _, entry := range r.identities {
		if isExpiredAt(entry, now) {
			continue
		}
		if r.relays == nil {
			continue
		}
		if _, relayOK := r.relays.Get(entry.RelayID); !relayOK {
			continue
		}
		out = append(out, entry)
	}
	r.unlock()
	slices.SortFunc(out, func(a, b RelayedIdentity) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// PruneExpired deletes expired identities and identities whose backing relay
// has been unregistered, returning the number of removed entries.
func (r *RelayedIdentityRegistry) PruneExpired() int {
	if r == nil {
		return 0
	}
	now := r.now()
	r.lock()
	defer r.unlock()
	removed := 0
	for id, entry := range r.identities {
		relayOK := false
		if r.relays != nil {
			_, relayOK = r.relays.Get(entry.RelayID)
		}
		if isExpiredAt(entry, now) || !relayOK {
			delete(r.identities, id)
			removed++
		}
	}
	return removed
}

// Config configures a Registries facade.
type Config struct {
	RelayPolicy RelayPolicy
	NowMs       func() int64
}

// Snapshot is an immutable, deterministically sorted point-in-time view of all
// platform registries.
type Snapshot struct {
	PolicyLocked      bool              `json:"policyLocked"`
	Relays            []Relay           `json:"relays"`
	RolePersons       []RolePerson      `json:"rolePersons"`
	RelayedIdentities []RelayedIdentity `json:"relayedIdentities"`
}

// Summary reports policy-lock status and active entry counts for each registry.
type Summary struct {
	PolicyLocked      bool `json:"policyLocked"`
	Relays            int  `json:"relays"`
	RolePersons       int  `json:"rolePersons"`
	RelayedIdentities int  `json:"relayedIdentities"`
}

// Registries combines the three platform plugin registries (Relays, RolePersons,
// RelayedIdentities) behind a single thread-safe facade.
type Registries struct {
	Relays            *RelayRegistry
	RolePersons       *RolePersonRegistry
	RelayedIdentities *RelayedIdentityRegistry
}

// PlatformRegistries aliases Registries for callers referencing the full facade name.
type PlatformRegistries = Registries

// NewRegistries constructs a Registries facade with linked relay validation.
func NewRegistries(cfg Config) *Registries {
	relays := NewRelayRegistry(cfg.RelayPolicy)
	return &Registries{
		Relays:            relays,
		RolePersons:       NewRolePersonRegistry(),
		RelayedIdentities: NewRelayedIdentityRegistry(relays, cfg.NowMs),
	}
}

// Snapshot returns deterministic, sorted defensive copies of all three registries
// with zero shared mutable slices or maps.
func (p *Registries) Snapshot() Snapshot {
	if p == nil {
		return Snapshot{
			Relays:            []Relay{},
			RolePersons:       []RolePerson{},
			RelayedIdentities: []RelayedIdentity{},
		}
	}
	return Snapshot{
		PolicyLocked:      p.Relays.PolicyLocked(),
		Relays:            p.Relays.List(),
		RolePersons:       p.RolePersons.List(),
		RelayedIdentities: p.RelayedIdentities.List(),
	}
}

// Summary returns the policy-lock state and current entry counts for all registries.
func (p *Registries) Summary() Summary {
	snap := p.Snapshot()
	return Summary{
		PolicyLocked:      snap.PolicyLocked,
		Relays:            len(snap.Relays),
		RolePersons:       len(snap.RolePersons),
		RelayedIdentities: len(snap.RelayedIdentities),
	}
}
