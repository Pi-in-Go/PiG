package signin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// SignInsTable is the Chord SQLite table `p4.sign-in.sign-ins` v1
// (key: [signIn]; indexes: by_person_last_used, by_identity, by_last_used).
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:64-84.
var SignInsTable = mustDefineTable(PluginID("sign-ins"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("signIn", store.Str()),
		store.Col("hash", store.Str()),
		store.Col("provider", store.Str()),
		store.Col("subject", store.Str()),
		store.Col("label", store.Str()),
		store.Col("kind", store.Json(SignInKindSchema, store.JsonColumnOptions{Version: 1})),
		store.Col("principal", store.Json(P4PrincipalSchema, store.JsonColumnOptions{Version: 1})),
		store.Col("person", store.Str()),
		store.Col("createdAt", store.Int()),
		store.Col("lastUsedAt", store.Int()),
	},
	Key: []string{"signIn"},
	Indexes: store.IndexRecords{
		{Name: "by_person_last_used", Columns: []string{"person", "lastUsedAt", "signIn"}},
		{Name: "by_identity", Columns: []string{"provider", "subject", "signIn"}},
		{Name: "by_last_used", Columns: []string{"lastUsedAt", "signIn"}},
	},
})

// IdentitiesTable is the Chord SQLite table `p4.sign-in.identities` v1
// (key: [provider, subject]; columns: provider, subject, person).
// Upstream: apps/p4/plugins/sign-in/flow.ts:17-21.
var IdentitiesTable = mustDefineTable(PluginID("identities"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("provider", store.Str()),
		store.Col("subject", store.Str()),
		store.Col("person", store.Str()),
	},
	Key: []string{"provider", "subject"},
})

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("signin: define table %s: %v", name, err))
	}
	return def
}

// issuedPrincipal is the unexported wrapper carrying the ISSUED marker so
// POST /_p4/sign-out can verify the principal was authenticated by this plugin.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:303-316.
type issuedPrincipal struct {
	base.P4Principal
	issuedHere bool
}

// IssuedHere reports whether p was authenticated by this plugin's authenticator.
func IssuedHere(p any) bool {
	if ip, ok := p.(issuedPrincipal); ok {
		return ip.issuedHere
	}
	if ip, ok := p.(*issuedPrincipal); ok && ip != nil {
		return ip.issuedHere
	}
	return false
}

type urlTokenEntry struct {
	hash      string
	signIn    base.SignInId
	path      string
	expiresAt int64
}

type urlTokenStore struct {
	mu        sync.Mutex
	entries   map[string]urlTokenEntry
	order     []string
	byRequest map[*http.Request]base.SignInId
}

func newURLTokenStore() *urlTokenStore {
	return &urlTokenStore{
		entries:   make(map[string]urlTokenEntry),
		byRequest: make(map[*http.Request]base.SignInId),
	}
}

func (u *urlTokenStore) sweepLocked(now int64) {
	kept := u.order[:0]
	for _, h := range u.order {
		e, ok := u.entries[h]
		if !ok {
			continue
		}
		if e.expiresAt <= now {
			delete(u.entries, h)
			continue
		}
		kept = append(kept, h)
	}
	u.order = kept
}

func (u *urlTokenStore) issue(signIn base.SignInId, path string, now int64) (string, error) {
	tok, err := base.NewToken(32)
	if err != nil {
		return "", err
	}
	h := base.HashToken(tok)
	u.mu.Lock()
	u.sweepLocked(now)
	u.entries[h] = urlTokenEntry{
		hash:      h,
		signIn:    signIn,
		path:      path,
		expiresAt: now + URLTokenMS,
	}
	u.order = append(u.order, h)
	u.mu.Unlock()
	return fmt.Sprintf("%s?%s=%s", path, URLTokenParam, tok), nil
}

func (u *urlTokenStore) consume(tok, reqPath string, now int64) (base.SignInId, bool) {
	if tok == "" {
		return "", false
	}
	h := base.HashToken(tok)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sweepLocked(now)
	e, ok := u.entries[h]
	if !ok || e.path != reqPath {
		return "", false
	}
	delete(u.entries, h)
	return e.signIn, true
}

func (u *urlTokenStore) markRequest(r *http.Request, signIn base.SignInId) {
	if r == nil {
		return
	}
	u.mu.Lock()
	u.byRequest[r] = signIn
	u.mu.Unlock()
}

func (u *urlTokenStore) takeRequest(r *http.Request) (base.SignInId, bool) {
	if r == nil {
		return "", false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	id, ok := u.byRequest[r]
	delete(u.byRequest, r)
	return id, ok
}

var bearerRe = regexp.MustCompile(`(?i)^Bearer\s+(\S+)$`)

// ExtractRequestToken extracts a sign-in token from an HTTP Authorization Bearer
// header or a WebSocket Sec-WebSocket-Protocol `p4.token.<token>` subprotocol.
// Cookies are never accepted.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:343-354.
func ExtractRequestToken(h http.Header) string {
	if auth := h.Get("Authorization"); auth != "" {
		if m := bearerRe.FindStringSubmatch(strings.TrimSpace(auth)); len(m) == 2 {
			return m[1]
		}
	}
	if offered := h.Get("Sec-WebSocket-Protocol"); offered != "" {
		for _, proto := range strings.Split(offered, ",") {
			trimmed := strings.TrimSpace(proto)
			if strings.HasPrefix(trimmed, base.TokenProtocol) {
				return strings.TrimPrefix(trimmed, base.TokenProtocol)
			}
		}
	}
	return ""
}

// SignInsOptions configures ServeSignIns.
type SignInsOptions struct {
	Now             func() int64
	CloseLinks      func(base.SignInId)
	Links           *base.SignInLinks
	DisableIdleLoop bool
}

// ServeSignIns serves the `p4.sign-in.sign-ins` local contract on host and
// starts the background 400-day idle retirement loop unless disabled.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:90-289.
func ServeSignIns(h host.FacetHost, opts SignInsOptions) (*SignInsController, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	closeLinksFn := opts.CloseLinks
	if closeLinksFn == nil && opts.Links != nil {
		closeLinksFn = opts.Links.Close
	}
	if closeLinksFn == nil {
		closeLinksFn = func(base.SignInId) {}
	}

	ctrl := &SignInsController{
		now:        nowFn,
		closeLinks: closeLinksFn,
		urlTokens:  newURLTokenStore(),
	}

	err := h.Serve(
		SignIns,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			table := self.Table(SignInsTable)
			ctrl.mu.Lock()
			ctrl.self = self
			ctrl.table = table
			ctrl.mu.Unlock()

			if !opts.DisableIdleLoop {
				self.OnLive(func(ctx host.Ctx) *host.Handled {
					go ctrl.runIdleRetirement(ctx)
					return nil
				})
			}
			authenticate := func(ctx context.Context, token string) (*base.P4Principal, error) {
				return ctrl.authenticateToken(ctx, token)
			}

			revokeOf := func(ctx context.Context, persons []string) error {
				if len(persons) == 0 {
					return nil
				}
				personVals := make([]any, len(persons))
				for i, p := range persons {
					personVals[i] = p
				}
				res, err := self.Tx(func(tx documents.Tx) (any, error) {
					q := store.NewQuery(SignInsTable).
						Where(func(r, _ store.ColumnRefs) store.Condition {
							return store.InArray(r["person"], personVals)
						}).
						OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["person"] }, "desc").
						OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["lastUsedAt"] }, "desc").
						OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["signIn"] }, "desc")
					var gone []base.SignInId
					var after *string
					for {
						var pageOpts []store.PageOptions
						if after != nil {
							pageOpts = append(pageOpts, store.PageOptions{After: after})
						}
						page, err := tx.Page(table, q, 200, pageOpts...)
						if err != nil {
							return nil, err
						}
						for _, item := range page.Items {
							gone = append(gone, base.SignInId(rowString(item, "signIn")))
						}
						if page.Next == nil || *page.Next == "" {
							break
						}
						after = page.Next
					}
					if err := tx.DeleteWhere(table, func(r store.ColumnRefs) store.Condition {
						return store.InArray(r["person"], personVals)
					}); err != nil {
						return nil, err
					}
					return gone, nil
				}, ctx)
				if err != nil {
					return err
				}
				for _, id := range res.([]base.SignInId) {
					closeLinksFn(id)
				}
				return nil
			}

			rowsQueries := self.Queries(
				table,
				host.QueriesOptions{
					Reads: []string{"signIn", "provider", "subject", "label", "kind", "principal", "createdAt", "lastUsedAt"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"signIn", rowString(r, "signIn"),
							"provider", rowString(r, "provider"),
							"subject", rowString(r, "subject"),
							"label", rowString(r, "label"),
							"kind", r["kind"],
							"principal", r["principal"],
							"createdAt", rowInt64(r, "createdAt"),
							"lastUsedAt", rowInt64(r, "lastUsedAt"),
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"ofPersonByLastUse": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							person := jsonString(a, "person")
							return store.NewQuery(SignInsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["person"], person) }).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["lastUsedAt"] }, "desc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["signIn"] }, "desc")
						},
					},
					"ofIdentity": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							provider := jsonString(a, "provider")
							subject := jsonString(a, "subject")
							return store.NewQuery(SignInsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.And(store.Eq(r["provider"], provider), store.Eq(r["subject"], subject))
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["signIn"] }, "asc")
						},
					},
					"all": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(SignInsTable)
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"rows": rowsQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"issue": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: issue requires object arguments")
						}
						person := jsonString(obj, "person")
						name := jsonString(obj, "name")
						provider := jsonString(obj, "provider")
						subject := jsonString(obj, "subject")
						label := jsonString(obj, "label")
						kind := SignInKind(jsonString(obj, "kind"))
						if person == "" || !kind.Valid() {
							return nil, data.Invalid("args", "sign-in: invalid issue arguments")
						}
						idTok, err := base.NewToken(12)
						if err != nil {
							return nil, err
						}
						secret, err := base.NewToken(32)
						if err != nil {
							return nil, err
						}
						signInID := base.SignInId(idTok)
						now := nowFn()
						hash := base.HashToken(secret)
						principalVal := base.PersonPrincipal(base.PersonId(person), name, signInID)
						_, err = self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(table, map[string]any{
								"signIn":     string(signInID),
								"hash":       hash,
								"provider":   provider,
								"subject":    subject,
								"label":      label,
								"kind":       string(kind),
								"principal":  principalVal,
								"person":     person,
								"createdAt":  now,
								"lastUsedAt": now,
							})
						}, ctx)
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf(
							"signIn", string(signInID),
							"token", fmt.Sprintf("%s.%s", signInID, secret),
						), nil
					},
					"verify": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						tok, ok := args.(string)
						if !ok {
							return nil, nil
						}
						p, err := authenticate(ctx, tok)
						if err != nil || p == nil {
							return nil, err
						}
						return base.PersonPrincipal(p.Person, p.Name, p.SignIn), nil
					},
					"revoke": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return false, data.Invalid("args", "sign-in: revoke requires object arguments")
						}
						person := jsonString(obj, "person")
						signInID := base.SignInId(jsonString(obj, "signIn"))
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(table, map[string]any{"signIn": string(signInID)})
							if err != nil {
								return false, err
							}
							if row == nil || rowString(row, "person") != person {
								return false, nil
							}
							if err := tx.Delete(table, map[string]any{"signIn": string(signInID)}); err != nil {
								return false, err
							}
							return true, nil
						}, ctx)
						if err != nil {
							return false, err
						}
						ended := res.(bool)
						if ended {
							closeLinksFn(signInID)
						}
						return ended, nil
					},
					"revokeOf": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: revokeOf requires object arguments")
						}
						persons := extractStringSlice(obj.Value("persons"))
						return nil, revokeOf(ctx, persons)
					},
					"urlToken": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: urlToken requires object arguments")
						}
						signInID := base.SignInId(jsonString(obj, "signIn"))
						path := jsonString(obj, "path")
						if path == "" {
							return nil, data.Invalid("args", "sign-in: urlToken path is empty")
						}
						u, err := ctrl.urlTokens.issue(signInID, path, nowFn())
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("url", u), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
	if err != nil {
		return nil, err
	}
	return ctrl, nil
}

// SignInsController exposes authenticator, LinkOpened hook, and idle-retirement
// methods for the served SignIns contract.
type SignInsController struct {
	mu         sync.RWMutex
	self       host.StoreSelf
	table      store.Table
	now        func() int64
	closeLinks func(base.SignInId)
	urlTokens  *urlTokenStore
}

// AuthenticateHTTP authenticates an *http.Request via ?p4-token=, Authorization
// Bearer, or Sec-WebSocket-Protocol p4.token.<token>. Returns the principal
// marked as issuedHere (wrapped in issuedPrincipal) or nil if unauthenticated.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:187-198.
func (c *SignInsController) AuthenticateHTTP(ctx context.Context, r *http.Request) (any, *base.P4Principal, error) {
	if r == nil {
		return nil, nil, nil
	}
	if tok := r.URL.Query().Get(URLTokenParam); tok != "" {
		signInID, ok := c.urlTokens.consume(tok, r.URL.Path, c.now())
		if !ok {
			return nil, nil, nil
		}
		p, err := c.principalBySignInID(ctx, signInID)
		if err != nil || p == nil {
			return nil, nil, err
		}
		c.urlTokens.markRequest(r, signInID)
		return issuedPrincipal{P4Principal: *p, issuedHere: true}, p, nil
	}
	tok := ExtractRequestToken(r.Header)
	if tok == "" {
		return nil, nil, nil
	}
	p, err := c.authenticateToken(ctx, tok)
	if err != nil || p == nil {
		return nil, nil, err
	}
	return issuedPrincipal{P4Principal: *p, issuedHere: true}, p, nil
}

// OnLinkOpened implements the LinkOpened hook: after the base records a WS link
// under its signIn, verifies that the sign-in row still exists and closes the
// link immediately if it was revoked or carried a stale/foreign URL token.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:205-218.
func (c *SignInsController) OnLinkOpened(ctx context.Context, r *http.Request, closeLink func()) {
	if r == nil || closeLink == nil {
		return
	}
	var signInID base.SignInId
	if r.URL.Query().Has(URLTokenParam) {
		id, ok := c.urlTokens.takeRequest(r)
		if !ok {
			closeLink()
			return
		}
		signInID = id
	} else {
		signInID = SignInOf(ExtractRequestToken(r.Header))
		if signInID == "" {
			// Another authenticator's token shape: leave alone.
			return
		}
	}
	p, err := c.principalBySignInID(ctx, signInID)
	if err == nil && p == nil {
		closeLink()
	}
}

// Revoke deletes signIn owned by person directly via the served table and closes its open links.
func (c *SignInsController) Revoke(ctx context.Context, person string, signIn base.SignInId) (bool, error) {
	c.mu.RLock()
	self := c.self
	table := c.table
	c.mu.RUnlock()
	if self == nil || table == nil {
		return false, nil
	}
	res, err := self.Tx(func(tx documents.Tx) (any, error) {
		row, err := tx.Get(table, map[string]any{"signIn": string(signIn)})
		if err != nil {
			return false, err
		}
		if row == nil || rowString(row, "person") != person {
			return false, nil
		}
		if err := tx.Delete(table, map[string]any{"signIn": string(signIn)}); err != nil {
			return false, err
		}
		return true, nil
	}, ctx)
	if err != nil {
		return false, err
	}
	ended, _ := res.(bool)
	if ended && c.closeLinks != nil {
		c.closeLinks(signIn)
	}
	return ended, nil
}

// RetireIdleOnce deletes all sign-ins whose lastUsedAt < now - SignInIdleMS
// and closes their open links. Returns the list of retired SignInIds.
// Upstream: apps/p4/plugins/sign-in/sign-ins.ts:125-148.
func (c *SignInsController) RetireIdleOnce(ctx context.Context) ([]base.SignInId, error) {
	c.mu.RLock()
	self := c.self
	table := c.table
	c.mu.RUnlock()
	if self == nil || table == nil {
		return nil, nil
	}
	cutoff := c.now() - SignInIdleMS
	res, err := self.Tx(func(tx documents.Tx) (any, error) {
		q := store.NewQuery(SignInsTable).
			Where(func(r, _ store.ColumnRefs) store.Condition { return store.Lt(r["lastUsedAt"], cutoff) }).
			OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["lastUsedAt"] }, "asc").
			OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["signIn"] }, "asc")
		var gone []base.SignInId
		var after *string
		for {
			var pageOpts []store.PageOptions
			if after != nil {
				pageOpts = append(pageOpts, store.PageOptions{After: after})
			}
			page, err := tx.Page(table, q, 200, pageOpts...)
			if err != nil {
				return nil, err
			}
			for _, item := range page.Items {
				gone = append(gone, base.SignInId(rowString(item, "signIn")))
			}
			if page.Next == nil || *page.Next == "" {
				break
			}
			after = page.Next
		}
		for _, id := range gone {
			if err := tx.Delete(table, map[string]any{"signIn": string(id)}); err != nil {
				return nil, err
			}
		}
		return gone, nil
	}, ctx)
	if err != nil {
		return nil, err
	}
	gone := res.([]base.SignInId)
	for _, id := range gone {
		c.closeLinks(id)
	}
	return gone, nil
}

func (c *SignInsController) runIdleRetirement(ctx context.Context) {
	_, _ = c.RetireIdleOnce(ctx)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = c.RetireIdleOnce(ctx)
		}
	}
}

// IsSignInActive reports whether signInID still exists in the sign-ins table
// (not revoked and not retired).
func (c *SignInsController) IsSignInActive(ctx context.Context, signInID base.SignInId) bool {
	if signInID == "" {
		return false
	}
	p, err := c.principalBySignInID(ctx, signInID)
	return err == nil && p != nil
}

func (c *SignInsController) principalBySignInID(ctx context.Context, signInID base.SignInId) (*base.P4Principal, error) {
	c.mu.RLock()
	self := c.self
	table := c.table
	c.mu.RUnlock()
	if self == nil || table == nil {
		return nil, nil
	}
	res, err := self.Tx(func(tx documents.Tx) (any, error) {
		return tx.Get(table, map[string]any{"signIn": string(signInID)})
	}, ctx)
	if err != nil {
		return nil, err
	}
	row, _ := res.(store.Row)
	if row == nil {
		return nil, nil
	}
	p, ok := parsePrincipalValue(row["principal"])
	if !ok {
		return nil, nil
	}
	return &p, nil
}

func (c *SignInsController) authenticateToken(ctx context.Context, token string) (*base.P4Principal, error) {
	signIn := SignInOf(token)
	if signIn == "" {
		return nil, nil
	}
	c.mu.RLock()
	self := c.self
	table := c.table
	c.mu.RUnlock()
	if self == nil || table == nil {
		return nil, nil
	}
	type useOutcome struct {
		kind      string
		principal base.P4Principal
	}
	res, err := self.Tx(func(tx documents.Tx) (any, error) {
		now := c.now()
		row, err := tx.Get(table, map[string]any{"signIn": string(signIn)})
		if err != nil {
			return nil, err
		}
		if row == nil {
			return useOutcome{kind: "none"}, nil
		}
		secret := token[len(signIn)+1:]
		if !base.MatchesHash(secret, rowString(row, "hash")) {
			return useOutcome{kind: "none"}, nil
		}
		lastUsed := rowInt64(row, "lastUsedAt")
		if now-lastUsed > SignInIdleMS {
			if err := tx.Delete(table, map[string]any{"signIn": string(signIn)}); err != nil {
				return nil, err
			}
			return useOutcome{kind: "idle"}, nil
		}
		if now-lastUsed > TouchMS {
			if err := tx.Update(table,
				map[string]any{"signIn": string(signIn)},
				map[string]any{"lastUsedAt": now},
			); err != nil {
				return nil, err
			}
		}
		p, ok := parsePrincipalValue(row["principal"])
		if !ok {
			return useOutcome{kind: "none"}, nil
		}
		return useOutcome{kind: "signed-in", principal: p}, nil
	}, ctx)
	if err != nil {
		return nil, err
	}
	out := res.(useOutcome)
	if out.kind == "idle" {
		c.closeLinks(signIn)
		return nil, nil
	}
	if out.kind == "signed-in" {
		return &out.principal, nil
	}
	return nil, nil
}

// SignInsClient wraps a *host.Reference to SignIns with typed Go helpers.
type SignInsClient struct {
	ref *host.Reference
}

// NewSignInsClient wraps a *host.Reference obtained from host.Get(ctx, SignIns, ...).
func NewSignInsClient(ref *host.Reference) *SignInsClient {
	return &SignInsClient{ref: ref}
}

func (c *SignInsClient) Ref() *host.Reference { return c.ref }

func (c *SignInsClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Issue issues a new sign-in token `<12B-id>.<32B-secret>` for person.
func (c *SignInsClient) Issue(ctx context.Context, person, name, provider, subject, label string, kind SignInKind) (IssuedSignIn, error) {
	res, err := c.ref.Call("issue", delta.JsonObjectOf(
		"person", person,
		"name", name,
		"provider", provider,
		"subject", subject,
		"label", label,
		"kind", string(kind),
	), ctx)
	if err != nil {
		return IssuedSignIn{}, err
	}
	obj, _ := res.(*delta.JsonObject)
	return IssuedSignIn{
		SignIn: base.SignInId(jsonString(obj, "signIn")),
		Token:  jsonString(obj, "token"),
	}, nil
}

// Verify verifies token and returns its P4Principal or nil.
func (c *SignInsClient) Verify(ctx context.Context, token string) (*base.P4Principal, error) {
	res, err := c.ref.Call("verify", token, ctx)
	if err != nil || res == nil {
		return nil, err
	}
	p, ok := parsePrincipalValue(res)
	if !ok {
		return nil, nil
	}
	return &p, nil
}

// Revoke ends signIn of person. Returns true if a sign-in was revoked.
func (c *SignInsClient) Revoke(ctx context.Context, person string, signIn base.SignInId) (bool, error) {
	res, err := c.ref.Call("revoke", delta.JsonObjectOf("person", person, "signIn", string(signIn)), ctx)
	if err != nil {
		return false, err
	}
	b, _ := res.(bool)
	return b, nil
}

// RevokeOf ends every sign-in of persons.
func (c *SignInsClient) RevokeOf(ctx context.Context, persons []string) error {
	arr := make([]any, len(persons))
	for i, p := range persons {
		arr[i] = p
	}
	_, err := c.ref.Call("revokeOf", delta.JsonObjectOf("persons", arr), ctx)
	return err
}

// URLToken mints a single-use 60s URL token for path authenticated as signIn.
func (c *SignInsClient) URLToken(ctx context.Context, signIn base.SignInId, path string) (string, error) {
	res, err := c.ref.Call("urlToken", delta.JsonObjectOf("signIn", string(signIn), "path", path), ctx)
	if err != nil {
		return "", err
	}
	obj, _ := res.(*delta.JsonObject)
	return jsonString(obj, "url"), nil
}

// RowsOfPersonByLastUse pages a person's sign-ins ordered by lastUsedAt DESC, signIn DESC.
func (c *SignInsClient) RowsOfPersonByLastUse(ctx context.Context, person string, limit int, after string) ([]SignInRow, string, error) {
	q := c.ref.Queries("rows")["ofPersonByLastUse"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.JsonObjectOf("person", person), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return decodeSignInRows(page.Items), next, nil
}

// RowsOfIdentity pages an identity's sign-ins ordered by signIn ASC.
func (c *SignInsClient) RowsOfIdentity(ctx context.Context, provider, subject string, limit int, after string) ([]SignInRow, string, error) {
	q := c.ref.Queries("rows")["ofIdentity"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.JsonObjectOf("provider", provider, "subject", subject), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return decodeSignInRows(page.Items), next, nil
}

// AllRows pages all sign-ins.
func (c *SignInsClient) AllRows(ctx context.Context, limit int, after string) ([]SignInRow, string, error) {
	q := c.ref.Queries("rows")["all"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.NewJsonObject(0), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return decodeSignInRows(page.Items), next, nil
}

func decodeSignInRows(items []delta.JsonValue) []SignInRow {
	out := make([]SignInRow, 0, len(items))
	for _, item := range items {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		p, _ := parsePrincipalValue(obj.Value("principal"))
		out = append(out, SignInRow{
			SignIn:     base.SignInId(jsonString(obj, "signIn")),
			Provider:   jsonString(obj, "provider"),
			Subject:    jsonString(obj, "subject"),
			Label:      jsonString(obj, "label"),
			Kind:       SignInKind(jsonString(obj, "kind")),
			Principal:  p,
			CreatedAt:  jsonInt64(obj, "createdAt"),
			LastUsedAt: jsonInt64(obj, "lastUsedAt"),
		})
	}
	return out
}

func parsePrincipalValue(v any) (base.P4Principal, bool) {
	if p, ok := v.(data.Principal); ok {
		return base.ParsePrincipal(p)
	}
	if obj, ok := v.(*delta.JsonObject); ok && obj != nil {
		return base.ParsePrincipal(data.Principal(obj))
	}
	if m, ok := v.(map[string]any); ok {
		kind, _ := m["kind"].(string)
		switch kind {
		case "server":
			return base.P4Principal{Kind: "server"}, true
		case "worker":
			s, _ := m["session"].(string)
			return base.P4Principal{Kind: "worker", Session: base.SessionId(s)}, true
		case "person":
			pid, _ := m["person"].(string)
			name, _ := m["name"].(string)
			si, _ := m["signIn"].(string)
			return base.P4Principal{Kind: "person", Person: base.PersonId(pid), Name: name, SignIn: base.SignInId(si)}, true
		}
	}
	return base.P4Principal{}, false
}

func rowString(r store.Row, key string) string {
	v, _ := r[key].(string)
	return v
}

func rowInt64(r store.Row, key string) int64 {
	switch n := r[key].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		v, _ := n.Int64()
		return v
	default:
		return 0
	}
}

func jsonString(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	v, _ := obj.Value(key).(string)
	return v
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	switch n := obj.Value(key).(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		v, _ := n.Int64()
		return v
	default:
		return 0
	}
}

func extractStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}
