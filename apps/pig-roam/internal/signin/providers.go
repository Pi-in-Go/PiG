package signin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"io"
	"iter"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ProviderRegistry tracks registered sign-in providers with first-by-plugin-name
// conflict resolution and dynamic HTTP dispatch under /_pig-roam/sign-in/<name>/*
// (and compat aliases /_pi-roam/* and /_p4/*).
// Upstream: apps/roam/plugins/sign-in/providers.ts.
type ProviderRegistry struct {
	mu        sync.RWMutex
	providers map[string]SignInProvider
	owners    map[string]string
	conflicts []string
}

// NewProviderRegistry constructs an empty ProviderRegistry.
func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{
		providers: make(map[string]SignInProvider),
		owners:    make(map[string]string),
	}
}

// Register adds provider contributed by pluginName. First-by-plugin-name wins
// on duplicate provider name; conflicts are recorded.
func (r *ProviderRegistry) Register(pluginName string, p SignInProvider) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if existingOwner, exists := r.owners[p.Name]; exists {
		r.conflicts = append(r.conflicts, fmt.Sprintf("sign-in: provider %q already contributed by %s (ignored %s)", p.Name, existingOwner, pluginName))
		return false
	}
	r.owners[p.Name] = pluginName
	r.providers[p.Name] = p
	return true
}

// Replace puts p in the place of the provider of its name, in one step: a request in between finds one of them.
func (r *ProviderRegistry) Replace(pluginName string, p SignInProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.owners[p.Name] = pluginName
	r.providers[p.Name] = p
}

// Unregister removes a provider by name (its existing sign-ins remain valid until revoked).
func (r *ProviderRegistry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.providers, name)
	delete(r.owners, name)
}

// Get returns a registered provider by name.
func (r *ProviderRegistry) Get(name string) (SignInProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[name]
	return p, ok
}

// Snapshot returns a shallow copy of the current providers map.
func (r *ProviderRegistry) Snapshot() map[string]SignInProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]SignInProvider, len(r.providers))
	for k, v := range r.providers {
		out[k] = v
	}
	return out
}

// Conflicts returns any duplicate-provider conflict messages recorded.
func (r *ProviderRegistry) Conflicts() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.conflicts))
	copy(out, r.conflicts)
	return out
}

// AsRequestedPath returns canonical (under BasePrefix) rewritten to the prefix
// that reqPath was requested under (/_pi-roam/ or /_p4/), or canonical itself.
// Upstream: apps/roam/plugins/sign-in/base-routes.ts asRequested.
func AsRequestedPath(canonical, reqPath string) string {
	for _, basePrefix := range []string{BasePrefix, PiRoamBasePrefix, LegacyBasePrefix} {
		if !strings.HasPrefix(reqPath, basePrefix) {
			continue
		}
		if canonical == InvitePath {
			legacyInvite := basePrefix + "sign-in/" + InviteProvider + "/"
			if strings.HasPrefix(reqPath, legacyInvite) {
				return legacyInvite
			}
		}
		if basePrefix == BasePrefix {
			return canonical
		}
		return basePrefix + strings.TrimPrefix(canonical, BasePrefix)
	}
	return canonical
}

// IsOwnerPath reports whether reqPath targets the owner sign-in route under
// the canonical /_pig-roam/ prefix or either compatibility alias.
func IsOwnerPath(reqPath string) bool {
	for _, prefix := range []string{SignInPrefix, PiRoamSignInPrefix, LegacySignInPrefix} {
		if strings.HasPrefix(reqPath, prefix+OwnerProvider+"/") {
			return true
		}
	}
	return false
}

func parseSignInRoute(reqPath string) (name, subPath string, ok bool) {
	for _, prefix := range []string{SignInPrefix, PiRoamSignInPrefix, LegacySignInPrefix} {
		if strings.HasPrefix(reqPath, prefix) {
			rest := strings.TrimPrefix(reqPath, prefix)
			name = rest
			subPath = "/"
			if slash := strings.IndexByte(rest, '/'); slash >= 0 {
				name = rest[:slash]
				subPath = "/" + rest[slash+1:]
			}
			return name, subPath, name != ""
		}
	}
	for _, basePrefix := range []string{BasePrefix, PiRoamBasePrefix, LegacyBasePrefix} {
		invitePrefix := basePrefix + InviteProvider + "/"
		if strings.HasPrefix(reqPath, invitePrefix) {
			rest := strings.TrimPrefix(reqPath, invitePrefix)
			return InviteProvider, "/" + rest, true
		}
	}
	return "", "", false
}

// ServeHTTP dispatches public GET/POST requests under /_pig-roam/sign-in/<name>/*,
// /_pig-roam/invite/*, and their /_pi-roam/ and /_p4/ backwards-compatible aliases.
// Upstream: apps/roam/plugins/sign-in/providers.ts.
func (r *ProviderRegistry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name, subPath, ok := parseSignInRoute(req.URL.Path)
	if !ok {
		http.NotFound(w, req)
		return
	}
	prov, ok := r.Get(name)
	if !ok {
		http.NotFound(w, req)
		return
	}
	routeKey := req.Method + " " + subPath
	handler, ok := prov.Routes[routeKey]
	if !ok {
		http.NotFound(w, req)
		return
	}
	chordReq := newHTTPRequestAdapter(req)
	resp, err := handler(req.Context(), chordReq)
	if err != nil {
		writeChordError(w, err)
		return
	}
	writeChordResponse(w, resp, chordReq.Nonce())
}

// ServeProvidersRegistry registers `p4.sign-in.providers` on a Chord FacetHost
// with first-by-plugin-name composition semantics.
func ServeProvidersRegistry(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(SignInProvidersRegistry),
		registries.RegistryProvider[SignInProvider, map[string]SignInProvider]{
			Compose: func(table registries.RegistryTable[SignInProvider], ctx registries.ComposeContext) (map[string]SignInProvider, error) {
				byName := make(map[string]SignInProvider)
				owners := make(map[string]string)
				for _, item := range table {
					prov := item.Value
					if prev, exists := owners[prov.Name]; exists {
						ctx.Report(registries.RegistryConflict{
							Message: fmt.Sprintf("sign-in provider %q already contributed", prov.Name),
							Plugins: []string{prev, item.Plugin},
						})
						continue
					}
					owners[prov.Name] = item.Plugin
					byName[prov.Name] = prov
				}
				return byName, nil
			},
		}.Erase(),
		host.ServeOptions{},
	)
}

// OwnerLink manages a single-use 10-minute hashed owner link token.
// Upstream: apps/p4/plugins/sign-in/owner.ts:73-92.
type OwnerLink struct {
	mu        sync.Mutex
	hash      string
	expiresAt int64
	now       func() int64
}

// NewOwnerLink creates an OwnerLink tracker with optional clock override.
func NewOwnerLink(now func() int64) *OwnerLink {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &OwnerLink{now: now}
}

// Renew mints a fresh 10-minute single-use owner link at origin, invalidating any prior one.
func (o *OwnerLink) Renew(origin string) (string, error) {
	tok, err := base.NewToken(32)
	if err != nil {
		return "", err
	}
	o.mu.Lock()
	o.hash = base.HashToken(tok)
	o.expiresAt = o.now() + OwnerLinkMS
	o.mu.Unlock()
	return fmt.Sprintf("%s%s#%s", strings.TrimRight(origin, "/"), OwnerPath, tok), nil
}

// Consume checks token against the current hash; matching tokens are always consumed
// (single use), returning true only if not yet expired.
func (o *OwnerLink) Consume(token string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.hash == "" || !base.MatchesHash(token, o.hash) {
		return false
	}
	o.hash = ""
	return o.now() < o.expiresAt
}

// MachineOwnerProvider returns the current machine owner's person ID and name.
type MachineOwnerProvider func(ctx context.Context) (personID, name string, err error)

// OwnerServerCommand builds the `owner-link` base.ServerCommand for server.sock.
// Upstream: apps/p4/plugins/sign-in/owner.ts:61-68.
func OwnerServerCommand(ownerLink *OwnerLink, listeningPort func() (int, bool)) base.ServerCommand {
	return OwnerServerCommandWithOrigin(ownerLink, func() (string, bool) {
		port, ok := listeningPort()
		if !ok || port <= 0 {
			return "", false
		}
		return fmt.Sprintf("http://127.0.0.1:%d", port), true
	})
}

// OwnerServerCommandWithOrigin builds the `owner-link` server command using the server's
// resolved listening origin (e.g. http://<lan-ip>:<port> when --allow-remote is set).
func OwnerServerCommandWithOrigin(ownerLink *OwnerLink, listeningOrigin func() (string, bool)) base.ServerCommand {
	return base.ServerCommand{
		Name: "owner-link",
		Run: func(_ context.Context) (any, error) {
			origin, ok := listeningOrigin()
			if !ok || strings.TrimSpace(origin) == "" {
				return nil, errors.New("pig-roam: the server does not listen yet")
			}
			return ownerLink.Renew(origin)
		},
	}
}

const (
	// maxSignInBodyBytes caps JSON/raw request bodies on all sign-in/invite routes.
	maxSignInBodyBytes = 8 * 1024

	// ownerSignInMaxAttempts limits POST sign-in/owner/ attempts per remote host
	// within ownerSignInWindow to bound log noise and CPU/store work.
	ownerSignInMaxAttempts = 10
	ownerSignInWindow      = time.Minute
)

// errSignInBodyTooLarge is returned when a sign-in request body exceeds maxSignInBodyBytes.
var errSignInBodyTooLarge = errors.New("request body too large")

type ownerAttemptLimiter struct {
	mu      sync.Mutex
	windows map[string][]int64
	now     func() int64
}

func newOwnerAttemptLimiter(now func() int64) *ownerAttemptLimiter {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &ownerAttemptLimiter{
		windows: make(map[string][]int64),
		now:     now,
	}
}

func (l *ownerAttemptLimiter) allow(remoteAddr string) bool {
	key := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(key); err == nil {
		key = h
	}
	if key == "" {
		key = "unknown"
	}
	now := l.now()
	cutoff := now - ownerSignInWindow.Milliseconds()
	l.mu.Lock()
	defer l.mu.Unlock()
	// Opportunistically prune stale keys so memory stays bounded under random remote IPs.
	if len(l.windows) > 1024 {
		for k, ts := range l.windows {
			if len(ts) == 0 || ts[len(ts)-1] <= cutoff {
				delete(l.windows, k)
			}
		}
	}
	prev := l.windows[key]
	kept := prev[:0]
	for _, t := range prev {
		if t > cutoff {
			kept = append(kept, t)
		}
	}
	if len(kept) >= ownerSignInMaxAttempts {
		l.windows[key] = kept
		return false
	}
	l.windows[key] = append(kept, now)
	return true
}

var errNoOwner = errors.New("this machine's owner cannot be signed in")

// SignInOwner signs the machine's owner in, as they are now, under label.
func SignInOwner(ctx context.Context, ownerFn MachineOwnerProvider, flow *FlowClient, label string, kind SignInKind) (IssuedSignIn, error) {
	id, name, err := ownerFn(ctx)
	if err != nil || id == "" {
		return IssuedSignIn{}, errNoOwner
	}
	if err := flow.Identify(ctx, OwnerProvider, id, id); err != nil {
		return IssuedSignIn{}, err
	}
	done, err := flow.Complete(ctx, CompleteArgs{Provider: OwnerProvider, Subject: id, Name: name, Makes: "none", Label: label, Kind: kind})
	if err != nil {
		return IssuedSignIn{}, err
	}
	if done.Kind != "signed-in" || done.Issued == nil {
		return IssuedSignIn{}, errNoOwner
	}
	return *done.Issued, nil
}

// NewOwnerProvider constructs the built-in `owner` SignInProvider.
// Upstream: apps/p4/plugins/sign-in/owner.ts:30-59.
func NewOwnerProvider(ownerLink *OwnerLink, ownerFn MachineOwnerProvider, flow *FlowClient, signedIn SignedInName) SignInProvider {
	var nowFn func() int64
	if ownerLink != nil {
		nowFn = ownerLink.now
	}
	limiter := newOwnerAttemptLimiter(nowFn)
	return SignInProvider{
		Name:  OwnerProvider,
		Title: Message(MsgOwner),
		Routes: map[string]SignInRoute{
			"GET /": func(_ context.Context, req chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				return chordhttp.HttpResponse{
					Kind: chordhttp.KindHTML,
					Body: LinkPage(AsRequestedPath(OwnerPath, req.Path()), req.Nonce()),
				}, nil
			},
			"GET /link.css": func(_ context.Context, _ chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				return LinkStylesheetResponse(), nil
			},
			"POST /": func(ctx context.Context, req chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				if !limiter.allow(req.RemoteAddress()) {
					return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusTooManyRequests}, nil
				}
				bodyVal, err := req.JSON(maxSignInBodyBytes)
				if err != nil {
					if errors.Is(err, errSignInBodyTooLarge) {
						return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusRequestEntityTooLarge}, nil
					}
					return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
				}
				body, _ := bodyVal.(map[string]any)
				tok, ok := body["token"].(string)
				if !ok || !ownerLink.Consume(tok) {
					name := ""
					if signedIn != nil {
						name = signedIn(ctx, req)
					}
					return linkRefused(name, ""), nil
				}
				issued, err := SignInOwner(ctx, ownerFn, flow, BrowserLabel(req.Headers().Get("User-Agent")), KindBrowser)
				if errors.Is(err, errNoOwner) {
					return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
				}
				if err != nil {
					return chordhttp.HttpResponse{}, err
				}
				return LinkAnswer("/", issued.Token), nil
			},
		},
	}
}

// InviteWorld is the subset of *things.World used by the invite sign-in provider.
type InviteWorld interface {
	PersonExists(ctx context.Context, personID string) (bool, error)
	RedeemInvite(link, signedInPerson, newcomerName string) (things.RedeemResult, error)
	SpendInvite(link, personID string) (string, error)
	IsMultiUseInvite(link string) bool
}

// WorldInviteAdapter adapts *things.World to InviteWorld.
type WorldInviteAdapter struct {
	World *things.World
}

func (a WorldInviteAdapter) PersonExists(_ context.Context, personID string) (bool, error) {
	if a.World == nil || personID == "" {
		return false, nil
	}
	info, err := a.World.Me(things.PersonCaller(personID))
	return err == nil && info != nil && info.Kind == "person", nil
}

func (a WorldInviteAdapter) RedeemInvite(link, signedInPerson, newcomerName string) (things.RedeemResult, error) {
	return a.World.RedeemInvite(link, signedInPerson, newcomerName)
}

func (a WorldInviteAdapter) SpendInvite(link, personID string) (string, error) {
	return a.World.SpendInvite(link, personID)
}

func (a WorldInviteAdapter) IsMultiUseInvite(link string) bool {
	if a.World == nil {
		return false
	}
	return a.World.IsMultiUseInvite(link)
}

// RequestPrincipalResolver extracts the authenticated person ID (if any) from
// an incoming invite POST request (via Bearer token).
type RequestPrincipalResolver func(ctx context.Context, req chordhttp.HttpRequest) (*base.P4Principal, error)

const inviteNameMax = 200

// NewInviteProvider constructs the built-in `invite` SignInProvider.
// Upstream: apps/p4/plugins/sign-in/invite.ts:36-154.
func NewInviteProvider(world InviteWorld, flow *FlowClient, signIns *SignInsClient, auth RequestPrincipalResolver, signedIn SignedInName) SignInProvider {
	limiter := newOwnerAttemptLimiter(nil)
	return SignInProvider{
		Name:  InviteProvider,
		Title: Message(MsgInvite),
		Routes: map[string]SignInRoute{
			"GET /": func(_ context.Context, req chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				return chordhttp.HttpResponse{
					Kind: chordhttp.KindHTML,
					Body: InviteLinkPage(AsRequestedPath(InvitePath, req.Path()), req.Nonce()),
				}, nil
			},
			"GET /link.css": func(_ context.Context, _ chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				return LinkStylesheetResponse(), nil
			},
			"POST /": func(ctx context.Context, req chordhttp.HttpRequest) (chordhttp.HttpResponse, error) {
				if !limiter.allow(req.RemoteAddress()) {
					return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusTooManyRequests}, nil
				}
				bodyVal, err := req.JSON(maxSignInBodyBytes)
				if err != nil {
					if errors.Is(err, errSignInBodyTooLarge) {
						return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusRequestEntityTooLarge}, nil
					}
					return inviteRefused("invalid"), nil
				}
				body, _ := bodyVal.(map[string]any)
				link, ok := body["token"].(string)
				if !ok {
					return inviteRefused("invalid"), nil
				}
				nameKind, trimmedName := parsePostedName(body["name"])
				if nameKind == "bad" {
					return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusBadRequest}, nil
				}

				// Check if request carries a valid signed-in person who still exists.
				var signedInPerson string
				if auth != nil {
					if p, err := auth(ctx, req); err == nil && p != nil && p.Kind == "person" {
						if exists, err := world.PersonExists(ctx, string(p.Person)); err == nil && exists {
							signedInPerson = string(p.Person)
						}
					}
				}

				if signedInPerson != "" {
					joined, err := world.RedeemInvite(link, signedInPerson, "")
					if err != nil {
						return chordhttp.HttpResponse{}, err
					}
					if joined.Kind == "joined" {
						return LinkAnswer(workspaceOpenPath(joined.Path), ""), nil
					}
					name := ""
					if signedIn != nil {
						name = signedIn(ctx, req)
					}
					return linkRefused(name, cmp.Or(joined.Reason, "invalid")), nil
				}

				newcomerName := ""
				if nameKind == "named" {
					newcomerName = trimmedName
				}
				made, err := world.RedeemInvite(link, "", newcomerName)
				if err != nil {
					return chordhttp.HttpResponse{}, err
				}
				switch made.Kind {
				case "asks":
					return chordhttp.HttpResponse{
						Kind:  chordhttp.KindJSON,
						Value: map[string]any{"ask": map[string]any{"note": made.Note}},
					}, nil
				case "refused":
					return inviteRefused(made.Reason), nil
				case "made":
					// Continue below to issue sign-in and spend one-use link.
				default:
					return inviteRefused("invalid"), nil
				}

				if err := flow.Identify(ctx, InviteProvider, made.Person, made.Person); err != nil {
					return chordhttp.HttpResponse{}, err
				}
				done, err := flow.Complete(ctx, CompleteArgs{
					Provider: InviteProvider,
					Subject:  made.Person,
					Name:     made.Name,
					Makes:    "none",
					Label:    BrowserLabel(req.Headers().Get("User-Agent")),
					Kind:     KindBrowser,
				})
				if err != nil {
					return chordhttp.HttpResponse{}, err
				}
				if done.Kind != "signed-in" || done.Issued == nil {
					return inviteRefused("invalid"), nil
				}
				if !world.IsMultiUseInvite(link) {
					won, err := spendOneUseInvite(ctx, world, signIns, link, made.Person, done.Issued.SignIn)
					if err != nil {
						return chordhttp.HttpResponse{}, err
					}
					if !won {
						return inviteRefused("invalid"), nil
					}
				}
				return LinkAnswer(workspaceOpenPath(made.Path), done.Issued.Token), nil
			},
		},
	}
}

// WorldSignedInName reads the name from the world: a rename since the sign-in shows, and a removed person has none.
func WorldSignedInName(world *things.World, auth RequestPrincipalResolver) SignedInName {
	return func(ctx context.Context, req chordhttp.HttpRequest) string {
		p, err := auth(ctx, req)
		if err != nil || p == nil || p.Kind != "person" {
			return ""
		}
		person := string(p.Person)
		if exists, err := (WorldInviteAdapter{World: world}).PersonExists(ctx, person); err != nil || !exists {
			return ""
		}
		info, err := world.Me(things.PersonCaller(person))
		if err != nil || info == nil {
			return ""
		}
		return info.Name
	}
}

func inviteRefused(reason string) chordhttp.HttpResponse { return linkRefused("", reason) }

func parsePostedName(v any) (kind string, name string) {
	if v == nil {
		return "none", ""
	}
	s, ok := v.(string)
	if !ok {
		return "bad", ""
	}
	trimmed := strings.TrimSpace(s)
	if len(trimmed) == 0 || len(trimmed) > inviteNameMax {
		return "bad", ""
	}
	return "named", trimmed
}

func spendOneUseInvite(
	ctx context.Context,
	world InviteWorld,
	signIns *SignInsClient,
	link, personID string,
	signInID base.SignInId,
) (bool, error) {
	ans, err := world.SpendInvite(link, personID)
	if err != nil {
		_, _ = signIns.Revoke(ctx, personID, signInID)
		return false, err
	}
	if ans == "lost" {
		_, _ = signIns.Revoke(ctx, personID, signInID)
		return false, nil
	}
	return ans == "spent", nil
}

func workspaceOpenPath(path []string) string {
	parts := make([]string, len(path))
	for i, seg := range path {
		parts[i] = url.PathEscape(seg)
	}
	return "/w/" + strings.Join(parts, "/")
}

// MySignInsPageSize is the page size for MySignIns.list (apps/p4/plugins/sign-in/mine.ts:31).
const MySignInsPageSize = 50

// MySignInsService implements the `p4.sign-in.mine` remote contract logic:
// person-only paginated list of own sign-ins with live provider title lookup
// and self-revocation.
// Upstream: apps/p4/plugins/sign-in/mine.ts.
type MySignInsService struct {
	signIns   *SignInsClient
	providers *ProviderRegistry
}

// NewMySignInsService constructs a MySignInsService.
func NewMySignInsService(signIns *SignInsClient, providers *ProviderRegistry) *MySignInsService {
	return &MySignInsService{signIns: signIns, providers: providers}
}

// MySignInsListValue is the paginated list state for MySignIns.
type MySignInsListValue struct {
	Rows      []MySignIn `json:"rows"`
	MoreAfter bool       `json:"moreAfter"`
}

// MySignInsSession is a per-person handle to MySignIns (holding current page count).
type MySignInsSession struct {
	mu     sync.Mutex
	svc    *MySignInsService
	person string
	pages  int
}

// Open opens a MySignInsSession for principal. Non-person principals are refused with Forbidden.
func (s *MySignInsService) Open(principal base.P4Principal) (*MySignInsSession, error) {
	if principal.Kind != "person" || principal.Person == "" {
		return nil, data.Forbidden("sign-in: `MySignIns` is a person's own")
	}
	return &MySignInsSession{
		svc:    s,
		person: string(principal.Person),
		pages:  1,
	}, nil
}

// List returns the currently loaded pages of the person's sign-ins with live `via` titles.
func (m *MySignInsSession) List(ctx context.Context) (MySignInsListValue, error) {
	m.mu.Lock()
	limit := m.pages * MySignInsPageSize
	m.mu.Unlock()

	rows, next, err := m.svc.signIns.RowsOfPersonByLastUse(ctx, m.person, limit, "")
	if err != nil {
		return MySignInsListValue{}, err
	}
	provs := m.svc.providers.Snapshot()
	out := make([]MySignIn, len(rows))
	for i, r := range rows {
		var via *contracts.MessageData
		if p, ok := provs[r.Provider]; ok {
			t := p.Title
			via = &t
		}
		out[i] = MySignIn{
			SignIn:     r.SignIn,
			Provider:   r.Provider,
			Via:        via,
			Label:      r.Label,
			Kind:       r.Kind,
			CreatedAt:  r.CreatedAt,
			LastUsedAt: r.LastUsedAt,
		}
	}
	return MySignInsListValue{
		Rows:      out,
		MoreAfter: next != "",
	}, nil
}

// More advances the page count by one page.
func (m *MySignInsSession) More() {
	m.mu.Lock()
	m.pages++
	m.mu.Unlock()
}

// Revoke revokes one of the caller's own sign-ins.
func (m *MySignInsSession) Revoke(ctx context.Context, signIn base.SignInId) (bool, error) {
	return m.svc.signIns.Revoke(ctx, m.person, signIn)
}

// HandleSignOut implements authenticated POST /_pig-roam/sign-out (and compat aliases).
// Requires an authenticated principal marked with IssuedHere (403 otherwise;
// 401 when unauthenticated), revokes the sign-in via SignIns.Revoke, and returns 204.
// Upstream: apps/p4/plugins/sign-in/sign-out.ts:16-42.
func HandleSignOut(
	ctx context.Context,
	authPrincipal any,
	p *base.P4Principal,
	signIns *SignInsClient,
) (status int, errMsg string) {
	if p == nil {
		return http.StatusUnauthorized, "not signed in"
	}
	if p.Kind != "person" || p.SignIn == "" {
		return http.StatusForbidden, "sign-in: only a signed-in person signs out"
	}
	if !IssuedHere(authPrincipal) {
		return http.StatusForbidden, "sign-in: another authenticator's sign-in does not end here"
	}
	if _, err := signIns.Revoke(ctx, string(p.Person), p.SignIn); err != nil {
		return http.StatusInternalServerError, err.Error()
	}
	return http.StatusNoContent, ""
}

// SignOutHTTPHandler returns an http.Handler for POST /_pig-roam/sign-out (and compat aliases) using ctrl and optional signIns.
func SignOutHTTPHandler(ctrl *SignInsController, signIns *SignInsClient) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		marked, p, err := ctrl.AuthenticateHTTP(r.Context(), r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if signIns != nil {
			status, msg := HandleSignOut(r.Context(), marked, p, signIns)
			if status == http.StatusNoContent {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.Error(w, msg, status)
			return
		}
		if p == nil {
			http.Error(w, "not signed in", http.StatusUnauthorized)
			return
		}
		if p.Kind != "person" || p.SignIn == "" {
			http.Error(w, "sign-in: only a signed-in person signs out", http.StatusForbidden)
			return
		}
		if !IssuedHere(marked) {
			http.Error(w, "sign-in: another authenticator's sign-in does not end here", http.StatusForbidden)
			return
		}
		if _, err := ctrl.Revoke(r.Context(), string(p.Person), p.SignIn); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// httpRequestAdapter adapts *http.Request to chordhttp.HttpRequest.
type httpRequestAdapter struct {
	req   *http.Request
	nonce string
	body  []byte
	read  bool
}

func newHTTPRequestAdapter(r *http.Request) chordhttp.HttpRequest {
	nonce, _ := base.NewToken(16)
	return &httpRequestAdapter{req: r, nonce: nonce}
}

func (a *httpRequestAdapter) Method() string            { return a.req.Method }
func (a *httpRequestAdapter) Path() string              { return a.req.URL.Path }
func (a *httpRequestAdapter) Params() map[string]string { return map[string]string{} }
func (a *httpRequestAdapter) Query() *chordhttp.URLSearchParams {
	return chordhttp.ParseURLSearchParams(a.req.URL.RawQuery)
}
func (a *httpRequestAdapter) Headers() http.Header { return a.req.Header }
func (a *httpRequestAdapter) Origin() string       { return "http://" + a.req.Host }
func (a *httpRequestAdapter) Provenance() chordhttp.Provenance {
	return chordhttp.Provenance{Kind: "loopback"}
}
func (a *httpRequestAdapter) Nonce() string         { return a.nonce }
func (a *httpRequestAdapter) Framer() string        { return "" }
func (a *httpRequestAdapter) RemoteAddress() string { return a.req.RemoteAddr }

func (a *httpRequestAdapter) readAllBytes(limit int) ([]byte, error) {
	if limit <= 0 || limit > maxSignInBodyBytes {
		limit = maxSignInBodyBytes
	}
	if !a.read {
		a.read = true
		if a.req.Body != nil {
			b, err := io.ReadAll(io.LimitReader(a.req.Body, int64(limit)+1))
			if err != nil {
				return nil, err
			}
			if len(b) > limit {
				return nil, errSignInBodyTooLarge
			}
			a.body = b
		}
	} else if len(a.body) > limit {
		return nil, errSignInBodyTooLarge
	}
	return a.body, nil
}

func (a *httpRequestAdapter) JSON(limit ...int) (any, error) {
	maxBytes := maxSignInBodyBytes
	if len(limit) > 0 && limit[0] > 0 && limit[0] < maxBytes {
		maxBytes = limit[0]
	}
	b, err := a.readAllBytes(maxBytes)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, nil
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *httpRequestAdapter) Body(limit ...int) iter.Seq2[[]byte, error] {
	maxBytes := maxSignInBodyBytes
	if len(limit) > 0 && limit[0] > 0 && limit[0] < maxBytes {
		maxBytes = limit[0]
	}
	return func(yield func([]byte, error) bool) {
		b, err := a.readAllBytes(maxBytes)
		if err != nil {
			yield(nil, err)
			return
		}
		if len(b) > 0 {
			yield(b, nil)
		}
	}
}

func writeChordResponse(w http.ResponseWriter, resp chordhttp.HttpResponse, nonce string) {
	for _, h := range resp.Headers {
		for _, v := range h.Values {
			w.Header().Add(h.Name, v)
		}
	}
	switch resp.Kind {
	case chordhttp.KindHTML:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if nonce != "" {
			w.Header().Set("Content-Security-Policy",
				"default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, resp.Body)
	case chordhttp.KindJSON:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		if status != http.StatusNoContent {
			_ = json.NewEncoder(w).Encode(resp.Value)
		}
	case chordhttp.KindBytes:
		if resp.Mime != "" {
			w.Header().Set("Content-Type", resp.Mime)
		}
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		if resp.Read != nil {
			length := 1 << 20
			if resp.Size != nil {
				length = int(*resp.Size)
			}
			b, err := resp.Read(0, length, nil)
			if err == nil {
				_, _ = w.Write(b)
			}
		}
	case chordhttp.KindError:
		status := resp.Status
		if status == 0 {
			status = http.StatusInternalServerError
		}
		http.Error(w, http.StatusText(status), status)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func writeChordError(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), http.StatusInternalServerError)
}
