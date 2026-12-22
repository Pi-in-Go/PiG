package loginimport

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/shellenv"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	// World is used for owner-only admission when IsOwner is nil.
	World *things.World
	// IsOwner overrides owner verification (defaults to World.IsOwner).
	IsOwner func(person string) bool
	// SourcesConfig overrides process env and home directory (primarily for tests).
	SourcesConfig *SourcesConfig
	// HoldSignIn optionally overrides holding a credential in CredentialSignIns.
	HoldSignIn func(ctx context.Context, person, flow string, credential any, source *FoundSource) (string, error)
	// Log receives non-secret diagnostic lines (e.g., variable unset notices).
	Log func(line string)
}

var builtInProviderTypes = func() []providers.ProviderTypeID {
	out := make([]providers.ProviderTypeID, len(providers.BuiltInProviders))
	for i, p := range providers.BuiltInProviders {
		out[i] = providers.ProviderTypeOf(p)
	}
	return out
}()

// ServerFacet returns a host.Facet serving login-import with opts.
func ServerFacet(opts ...ServerFacetOptions) host.Facet {
	var cfg ServerFacetOptions
	if len(opts) > 0 {
		cfg = opts[0]
	}
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(h, self, cfg)
	})
}

// ServeServerFacet serves EnvFollow, contributes to ShellVariableFollowers, and
// serves the owner-only LoginImport remote contract on h.
// Upstream: apps/p4/plugins/login-import/server.ts:30-92.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf, opts ServerFacetOptions) error {
	bridge := newEnvFollowBridge()
	if err := serveEnvFollow(h, opts.Log, bridge); err != nil {
		return err
	}

	if err := self.Contribute(base.EraseRegistry(shellenv.ShellVariableFollowers), []shellenv.ShellVariableFollower{
		{
			Follower: EnvFollower,
			Changed: func(ctx context.Context, variable string, value *string) error {
				return bridge.callChanged(ctx, variable, value)
			},
			NotFollowed: func(ctx context.Context, variables []string) error {
				return bridge.callNotFollowed(ctx, variables)
			},
		},
	}); err != nil {
		return err
	}

	isOwner := opts.IsOwner
	if isOwner == nil {
		isOwner = func(person string) bool {
			return opts.World != nil && opts.World.IsOwner(person)
		}
	}

	admitOwner := func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		parsed, ok := base.ParsePrincipal(principal)
		if ok && parsed.Kind == "person" && parsed.Person != "" && isOwner(string(parsed.Person)) {
			return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
		}
		return host.Expose(state.NewConstant(host.Deny("login-import: owner only"))), nil
	}

	return h.Serve(
		LoginImport,
		host.AdmittedFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			parsed, _ := base.ParsePrincipal(principal)
			person := string(parsed.Person)
			envFollowRef := self.Get(EnvFollow, delta.NewJsonObject(0))
			shellRef := self.Get(shellenv.ShellEnv, delta.NewJsonObject(0))
			var signInsRef *host.Reference
			if opts.HoldSignIn == nil {
				signInsRef = self.Get(providers.CredentialSignIns, delta.JsonObjectOf("person", person))
			}

			var mu sync.Mutex
			var kept *Deduped

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"made": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, err := envFollowRef.Call("refresh", delta.NewJsonObject(0), ctx)
						return nil, err
					},
					"find": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						readShell := func(c context.Context, names []string) (map[string]string, error) {
							arr := make([]any, len(names))
							for i, n := range names {
								arr[i] = n
							}
							res, err := shellRef.Call("read", delta.JsonObjectOf("names", arr), c)
							if err != nil {
								return nil, err
							}
							obj, _ := res.(*delta.JsonObject)
							out := make(map[string]string)
							for _, n := range names {
								if obj != nil {
									if v, ok := obj.Value(n).(string); ok {
										out[n] = v
									}
								}
							}
							return out, nil
						}

						var cfgs []SourcesConfig
						if opts.SourcesConfig != nil {
							cfgs = append(cfgs, *opts.SourcesConfig)
						}
						candidates := ReadLogins(ctx, builtInProviderTypes, readShell, cfgs...)
						deduped := Dedupe(candidates)

						mu.Lock()
						kept = &deduped
						mu.Unlock()

						return foundRowsToJSON(deduped.Rows), nil
					},
					"hold": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rawRows, _ := obj.Value("rows").([]any)
						pickedRowIDs := make([]string, 0, len(rawRows))
						for _, r := range rawRows {
							if s, ok := r.(string); ok {
								pickedRowIDs = append(pickedRowIDs, s)
							}
						}

						// Used once: drop kept credentials immediately.
						mu.Lock()
						found := kept
						kept = nil
						mu.Unlock()

						held := make([]any, 0, len(pickedRowIDs))
						for _, rowID := range pickedRowIDs {
							picked, cred, ok := lookupFoundRow(found, rowID)
							if !ok {
								held = append(held, delta.JsonObjectOf("kind", string(HeldKindRefused), "row", rowID, "reason", "gone"))
								continue
							}
							flow := string(providers.FlowOf(kindOfProviderType(picked.ProviderType).Name))
							var sourcePtr *FoundSource
							if len(picked.Sources) > 0 && picked.Sources[0].Kind == FoundSourceEnv {
								s := picked.Sources[0]
								sourcePtr = &s
							}

							var attempt string
							if opts.HoldSignIn != nil {
								var err error
								attempt, err = opts.HoldSignIn(ctx, person, flow, cred, sourcePtr)
								if err != nil {
									return nil, err
								}
							} else {
								holdArgs := delta.JsonObjectOf("flow", flow, "credential", cred)
								res, err := signInsRef.Call("hold", holdArgs, ctx)
								if err != nil {
									return nil, err
								}
								attempt, _ = res.(string)
							}
							held = append(held, delta.JsonObjectOf("kind", string(HeldKindHeld), "row", rowID, "attempt", attempt))
						}
						return held, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitOwner},
	)
}

func lookupFoundRow(d *Deduped, rowID string) (FoundRow, any, bool) {
	if d == nil {
		return FoundRow{}, nil, false
	}
	cred, hasCred := d.Credentials[rowID]
	if !hasCred || cred == nil {
		return FoundRow{}, nil, false
	}
	for _, r := range d.Rows {
		if r.Row == rowID {
			return r, cred, true
		}
	}
	return FoundRow{}, nil, false
}

func kindOfProviderType(pt providers.ProviderTypeID) *things.ThingKind {
	for i, bp := range providers.BuiltInProviders {
		if providers.ProviderTypeOf(bp) == pt {
			return providers.BuiltInModelProviders[i]
		}
	}
	return nil
}

func foundRowsToJSON(rows []FoundRow) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		srcs := make([]any, len(r.Sources))
		for j, s := range r.Sources {
			if s.Kind == FoundSourceEnv {
				srcs[j] = delta.JsonObjectOf("kind", string(s.Kind), "variable", s.Variable)
			} else {
				srcs[j] = delta.JsonObjectOf("kind", string(s.Kind))
			}
		}
		out[i] = delta.JsonObjectOf(
			"row", r.Row,
			"providerType", string(r.ProviderType),
			"last4", r.Last4,
			"sources", srcs,
		)
	}
	return out
}
