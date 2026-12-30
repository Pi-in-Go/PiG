package testingkit

import (
	"context"
	"errors"
	"regexp"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
)

// Test identities and sign-in authenticator facet (apps/p4/src/api/v1/testing/identities.ts).

// PagePerson identifies a person principal in tests.
type PagePerson struct {
	Kind   string         `json:"kind"`
	Person roamapi.PersonID `json:"person"`
	Name   string         `json:"name"`
}

// ToPrincipal converts PagePerson to a roamapi.P4Principal.
func (p PagePerson) ToPrincipal() roamapi.P4Principal {
	return roamapi.P4Principal{
		Kind:   "person",
		Person: base.PersonId(p.Person),
		Name:   p.Name,
	}
}

// ManualSource is the manual source attribution for test people and roles.
var ManualSource = things.ManualSource()

// TestSource is the plugin attribution ("pi.testing") for test role writes.
var TestSource = things.PluginSource("pi.testing")

// Owner looks up the machine's owner in store.
func Owner(store *TestThings, ctx context.Context) (PagePerson, error) {
	if store == nil {
		return PagePerson{}, errors.New("testingkit.Owner: nil TestThings")
	}
	ownerRow, err := store.MachineOwner(ctx)
	if err != nil {
		return PagePerson{}, err
	}
	return PagePerson{
		Kind:   "person",
		Person: roamapi.PersonID(ownerRow.Person),
		Name:   ownerRow.Name,
	}, nil
}

// PersonOptions configures creating a test person via Person.
type PersonOptions struct {
	Name string
	In   []roamapi.WorkspaceID
	Role string // default "editor"
}

// Person creates a person stored as made by hand and assigns Role (default "editor")
// in every workspace listed in opts.In.
func Person(store *TestThings, opts PersonOptions, ctx context.Context) (PagePerson, error) {
	if store == nil {
		return PagePerson{}, errors.New("testingkit.Person: nil TestThings")
	}
	role := opts.Role
	if role == "" {
		role = "editor"
	}
	pid, err := store.CreatePerson(opts.Name, ManualSource, ctx)
	if err != nil {
		return PagePerson{}, err
	}
	party := things.PersonParty(string(pid))
	for _, ws := range opts.In {
		if err := store.SetRole(ws, "", party, role, ManualSource, TestSource, ctx); err != nil {
			return PagePerson{}, err
		}
	}
	return PagePerson{
		Kind:   "person",
		Person: pid,
		Name:   opts.Name,
	}, nil
}

var bearerRegex = regexp.MustCompile(`(?i)^Bearer\s+(\S+)$`)

// TestSignIns provides an in-memory bearer-token authenticator facet for test servers.
type TestSignIns struct {
	mu     sync.RWMutex
	issued map[string]roamapi.P4Principal
	closed bool
	Facet  host.Facet
}

// NewTestSignIns creates a TestSignIns whose tokens authenticate HTTP/Chord requests
// until Close is called.
func NewTestSignIns() *TestSignIns {
	s := &TestSignIns{
		issued: make(map[string]roamapi.P4Principal),
	}
	authenticator := chordhttp.Authenticator(func(_ context.Context, req chordhttp.HttpRequest) (data.Principal, error) {
		authHeader := req.Headers().Get("authorization")
		if authHeader == "" {
			return nil, nil
		}
		matches := bearerRegex.FindStringSubmatch(authHeader)
		if len(matches) < 2 {
			return nil, nil
		}
		p, ok := s.Lookup(matches[1])
		if !ok {
			return nil, nil
		}
		return principalToChord(p), nil
	})
	s.Facet = roamapi.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(registries.Registry[any, any](chordhttp.Authenticators), authenticator)
	})
	return s
}

// Issue mints a fresh bearer token authenticating as principal for the server's lifetime.
func (s *TestSignIns) Issue(principal roamapi.P4Principal) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("testServer: the server stopped, it signs nobody in")
	}
	token, err := roamapi.NewToken()
	if err != nil {
		return "", err
	}
	signIn, err := roamapi.NewToken(12)
	if err != nil {
		return "", err
	}
	stored := principal
	if stored.Kind == "person" {
		stored.SignIn = base.SignInId(signIn)
	}
	s.issued[token] = stored
	return token, nil
}

// Lookup returns the principal issued for token, if any and not closed.
func (s *TestSignIns) Lookup(token string) (roamapi.P4Principal, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return roamapi.P4Principal{}, false
	}
	p, ok := s.issued[token]
	return p, ok
}

// Close forgets all issued tokens and prevents future Issue calls.
func (s *TestSignIns) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	clear(s.issued)
}

func principalToChord(p roamapi.P4Principal) data.Principal {
	switch p.Kind {
	case "server":
		return base.ServerPrincipalValue
	case "worker":
		return base.WorkerPrincipal(p.Session)
	case "person":
		return base.PersonPrincipal(p.Person, p.Name, p.SignIn)
	default:
		return nil
	}
}
