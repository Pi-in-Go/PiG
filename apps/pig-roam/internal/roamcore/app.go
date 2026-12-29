// Package roamcore ports the core non-UI modules of upstream apps/p4/src/ (root
// and web/) plus the remaining plugin gaps (runner/plugin.ts, notes/{messages,
// plugin}.ts, tools/{agent-tools,messages,plugin}.ts).
//
// This file ports upstream apps/p4/src/app.ts: p4's API descriptor, facet kinds
// and host packages, identity-only principals, caller keys, and sign-in storage
// and wire protocol constants.
package roamcore

import (
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// PrincipalKind identifies the variant of a P4Principal.
type PrincipalKind string

const (
	PrincipalKindPerson PrincipalKind = "person"
	PrincipalKindWorker PrincipalKind = "worker"
	PrincipalKindServer PrincipalKind = "server"
)

// P4Principal represents who someone is in p4 (upstream apps/p4/src/app.ts:14):
// a person (carrying an optional SignIn id when signed in), a session's worker,
// or the server. Identity only, never permissions.
type P4Principal struct {
	Kind    PrincipalKind  `json:"kind"`
	Person  base.PersonId  `json:"person,omitempty"`
	Name    string         `json:"name,omitempty"`
	SignIn  base.SignInId  `json:"signIn,omitempty"`
	Session base.SessionId `json:"session,omitempty"`
}

// ServerPrincipal is the server's principal (upstream SERVER).
var ServerPrincipal = P4Principal{Kind: PrincipalKindServer}

// WorkerPrincipal returns the principal of session's worker (upstream workerPrincipal).
func WorkerPrincipal(session base.SessionId) P4Principal {
	return P4Principal{Kind: PrincipalKindWorker, Session: session}
}

// PersonPrincipal returns a person's principal, with optional signIn id.
func PersonPrincipal(person base.PersonId, name string, signIn base.SignInId) P4Principal {
	return P4Principal{
		Kind:   PrincipalKindPerson,
		Person: person,
		Name:   name,
		SignIn: signIn,
	}
}

// ValidatePrincipal checks that p conforms to one of the three P4Principal variants.
func ValidatePrincipal(p P4Principal) error {
	switch p.Kind {
	case PrincipalKindServer:
		return nil
	case PrincipalKindWorker:
		if p.Session == "" {
			return fmt.Errorf("pig-roam: worker principal requires session")
		}
		return nil
	case PrincipalKindPerson:
		if p.Person == "" {
			return fmt.Errorf("pig-roam: person principal requires person id")
		}
		return nil
	default:
		return fmt.Errorf("pig-roam: unknown principal kind %q", p.Kind)
	}
}

// CallerKey returns the flat string representation of a principal used in params
// and as every host's principal key (upstream callerKey):
// "server", "person:<id>", or "worker:<session>".
// One person maps to one caller across all devices and sign-ins.
func CallerKey(p P4Principal) (base.CallerKey, error) {
	switch p.Kind {
	case PrincipalKindServer:
		return base.CallerKey("server"), nil
	case PrincipalKindPerson:
		if p.Person == "" {
			return "", fmt.Errorf("pig-roam: person principal requires person id")
		}
		return base.CallerKey("person:" + string(p.Person)), nil
	case PrincipalKindWorker:
		if p.Session == "" {
			return "", fmt.Errorf("pig-roam: worker principal requires session")
		}
		return base.CallerKey("worker:" + string(p.Session)), nil
	default:
		return "", fmt.Errorf("pig-roam: unknown principal kind %q", p.Kind)
	}
}

// APIDescriptor names p4's API package and its supported versions (newest first).
type APIDescriptor struct {
	Name     string
	Versions []string
}

// API is p4's API descriptor (upstream apps/p4/src/app.ts:24).
var API = APIDescriptor{
	Name:     "@earendil-works/p4",
	Versions: []string{"v1"},
}

// FacetKindSpec describes a plugin facet kind's runtime platform and host packages.
type FacetKindSpec struct {
	Platform     string
	HostPackages []string
}

// Kinds returns a fresh copy of p4's facet kinds map (upstream KINDS,
// apps/p4/src/app.ts:39-63): server, worker, and web with their exact host packages.
func Kinds() map[string]FacetKindSpec {
	return map[string]FacetKindSpec{
		"server": {
			Platform: "node",
			HostPackages: []string{
				"@earendil-works/p4/v1",
				"@earendil-works/p4/v1/server",
			},
		},
		"worker": {
			Platform: "node",
			HostPackages: []string{
				"@earendil-works/p4/v1",
				"@earendil-works/p4/v1/worker",
			},
		},
		"web": {
			Platform: "browser",
			HostPackages: []string{
				"@earendil-works/p4/v1",
				"@earendil-works/p4/v1/web",
				"react",
				"react/jsx-runtime",
				"react-dom",
				"react-dom/client",
				"@earendil-works/elanor-react",
				"marked",
				"@earendil-works/elanor-markdown/core",
				"@earendil-works/elanor-markdown/react",
				"@base-ui/react/accordion",
				"@base-ui/react/button",
				"@base-ui/react/collapsible",
				"@base-ui/react/context-menu",
				"@base-ui/react/popover",
				"@base-ui/react/tooltip",
			},
		},
	}
}

// CloneVersions returns a copy of API.Versions so callers cannot mutate the package slice.
func (a APIDescriptor) CloneVersions() []string {
	return slices.Clone(a.Versions)
}

// Sign-in storage keys, HTML attributes, link subprotocols, and HTTP paths
// (upstream apps/p4/src/app.ts:95-138).
const (
	// SignInStorage is the origin-scoped localStorage key for a page's sign-in token.
	SignInStorage = "pi.sign-in"
	// HeadSignedOut is the attribute set on <html> when the head read no sign-in.
	HeadSignedOut = "data-p4-signed-out"
	// PageSignInStorage is the tab-scoped sessionStorage key for the token a page started with.
	PageSignInStorage = "p4.page-sign-in"
	// LinkProtocol is the first WebSocket subprotocol a page offers and the server echoes.
	LinkProtocol = "p4"
	// TokenProtocol is the prefix of the subprotocol carrying a page's sign-in token.
	TokenProtocol = "pi.token."
	// InvitePath is the base URL prefix for invite links.
	InvitePath = "/_p4/invite/"
	// SignedInPath is the route a page queries before reconnecting (401 once revoked).
	SignedInPath = "/_p4/signed-in"
	// SignOutPath is the sign-in plugin's route that ends the authenticated sign-in (204).
	SignOutPath = "/_p4/sign-out"
)

// KeyValueStorage models browser localStorage/sessionStorage for ForgetSignIn.
type KeyValueStorage interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string)
	RemoveItem(key string)
}

// MemoryStorage is an in-memory KeyValueStorage implementation.
type MemoryStorage struct {
	mu    sync.RWMutex
	items map[string]string
}

// NewMemoryStorage constructs an empty MemoryStorage.
func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{items: make(map[string]string)}
}

// GetItem retrieves the value for key if present.
func (m *MemoryStorage) GetItem(key string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.items[key]
	return v, ok
}

// SetItem stores value under key.
func (m *MemoryStorage) SetItem(key, value string) {
	m.mu.Lock()
	m.items[key] = value
	m.mu.Unlock()
}

// RemoveItem deletes key if present.
func (m *MemoryStorage) RemoveItem(key string) {
	m.mu.Lock()
	delete(m.items, key)
	m.mu.Unlock()
}

// ForgetSignIn removes SignInStorage from storage only if it still holds token
// (upstream apps/p4/src/app.ts:115): another tab may have stored a newer token
// meanwhile, which must stay untouched.
func ForgetSignIn(storage KeyValueStorage, token string) {
	if storage == nil {
		return
	}
	if cur, ok := storage.GetItem(SignInStorage); ok && cur == token {
		storage.RemoveItem(SignInStorage)
	}
}
