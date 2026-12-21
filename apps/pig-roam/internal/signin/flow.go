package signin

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// FlowPeopleStore is the subset of ThingsStore needed by SignInFlow.
type FlowPeopleStore interface {
	PersonExists(ctx context.Context, personID string) (name string, exists bool, err error)
	CreatePerson(ctx context.Context, name string, provider string) (personID string, err error)
	SetProviderGroups(ctx context.Context, provider, personID string, groups []string) error
}

// WorldFlowStore adapts *things.World to FlowPeopleStore.
type WorldFlowStore struct {
	World *things.World
}

func (w WorldFlowStore) PersonExists(_ context.Context, personID string) (string, bool, error) {
	if w.World == nil || personID == "" {
		return "", false, nil
	}
	info, err := w.World.Me(things.PersonCaller(personID))
	if err != nil || info == nil || info.Kind != "person" {
		return "", false, nil
	}
	return info.Name, true, nil
}

func (w WorldFlowStore) CreatePerson(_ context.Context, name, provider string) (string, error) {
	if w.World == nil {
		return "", fmt.Errorf("signin: world not configured")
	}
	return w.World.CreatePerson(name, things.ProviderSource(provider), false)
}

// SetProviderGroups reconciles provider-managed group memberships for personID.
func (w WorldFlowStore) SetProviderGroups(_ context.Context, provider, personID string, groups []string) error {
	if w.World == nil {
		return fmt.Errorf("signin: world not configured")
	}
	desired := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		desired[g] = struct{}{}
	}
	src := things.ProviderSource(provider)
	managedBy := things.ManagedByProvider(provider)
	mbKey := things.ManagedByKey(managedBy)
	srcKey := things.SourceKey(src)

	rows, err := w.World.DB().All(
		`SELECT "group","name" FROM "p4.things.groups" WHERE "managedByKey" = ?`, mbKey,
	)
	if err != nil {
		return err
	}
	byName := make(map[string]string, len(rows))
	for _, r := range rows {
		gid, _ := r["group"].(string)
		name, _ := r["name"].(string)
		if gid != "" && name != "" {
			byName[name] = gid
		}
	}
	for _, name := range groups {
		gid, ok := byName[name]
		if !ok {
			made, err := w.World.MakeGroupDirect(name, managedBy, false)
			if err != nil {
				return err
			}
			gid = made
			byName[name] = gid
		}
		if err := w.World.AddGroupMember(things.ServerCaller(), gid, personID, src); err != nil {
			return err
		}
	}
	for name, gid := range byName {
		if _, want := desired[name]; !want {
			_ = w.World.DB().Run(
				`DELETE FROM "p4.things.group-members" WHERE "group" = ? AND "person" = ? AND "sourceKey" = ?`,
				gid, personID, srcKey,
			)
		}
	}
	return nil
}

// ServeFlow serves `SignInFlow` (`p4.sign-in.flow`) on host.
// Upstream: apps/p4/plugins/sign-in/flow.ts:27-104.
func ServeFlow(h host.FacetHost, people FlowPeopleStore) error {
	return h.Serve(
		SignInFlow,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			identities := self.Table(IdentitiesTable)
			signInsRef := self.Get(SignIns, delta.NewJsonObject(0))
			signIns := NewSignInsClient(signInsRef)

			var queueMu sync.Mutex
			tails := make(map[string]chan struct{})
			claimTurn := func(key string) (prev chan struct{}, done func()) {
				queueMu.Lock()
				prev = tails[key]
				cur := make(chan struct{})
				tails[key] = cur
				queueMu.Unlock()
				return prev, func() {
					close(cur)
					queueMu.Lock()
					if tails[key] == cur {
						delete(tails, key)
					}
					queueMu.Unlock()
				}
			}

			personOf := func(ctx context.Context, provider, subject string) (string, error) {
				res, err := self.Tx(func(tx documents.Tx) (any, error) {
					row, err := tx.Get(identities, map[string]any{"provider": provider, "subject": subject})
					if err != nil || row == nil {
						return "", err
					}
					return rowString(row, "person"), nil
				}, ctx)
				if err != nil {
					return "", err
				}
				return res.(string), nil
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"complete": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: complete requires object arguments")
						}
						provider := jsonString(obj, "provider")
						subject := jsonString(obj, "subject")
						name := jsonString(obj, "name")
						makes := jsonString(obj, "makes")
						label := jsonString(obj, "label")
						kind := SignInKind(jsonString(obj, "kind"))
						groupsRaw := obj.Value("groups")
						hasGroups := groupsRaw != nil
						groups := extractStringSlice(groupsRaw)

						prev, done := claimTurn(provider + "\n" + subject)
						defer done()
						if prev != nil {
							if _, err := chordctx.Receive(ctx, prev); err != nil && ctx.Err() != nil {
								return nil, ctx.Err()
							}
						}

						mapped, err := personOf(ctx, provider, subject)
						if err != nil {
							return nil, err
						}
						var personID, personName string
						var exists bool
						if mapped != "" {
							personName, exists, err = people.PersonExists(ctx, mapped)
							if err != nil {
								return nil, err
							}
							if exists {
								personID = mapped
							}
						}
						if !exists {
							if makes == "none" {
								return delta.JsonObjectOf("kind", "refused", "reason", "unknown"), nil
							}
							made, err := people.CreatePerson(ctx, name, provider)
							if err != nil {
								return nil, err
							}
							if _, err := self.Tx(func(tx documents.Tx) (any, error) {
								return nil, tx.Put(identities, map[string]any{"provider": provider, "subject": subject, "person": made})
							}, ctx); err != nil {
								return nil, err
							}
							personID = made
							personName = name
						}
						if hasGroups {
							if err := people.SetProviderGroups(ctx, provider, personID, groups); err != nil {
								return nil, err
							}
						}
						issued, err := signIns.Issue(ctx, personID, personName, provider, subject, label, kind)
						if err != nil {
							return nil, err
						}
						_, stillExists, err := people.PersonExists(ctx, personID)
						if err != nil {
							return nil, err
						}
						if !stillExists {
							_, _ = signIns.Revoke(ctx, personID, issued.SignIn)
							return delta.JsonObjectOf("kind", "refused", "reason", "removed"), nil
						}
						return delta.JsonObjectOf(
							"kind", "signed-in",
							"person", personID,
							"issued", delta.JsonObjectOf("signIn", string(issued.SignIn), "token", issued.Token),
						), nil
					},
					"identify": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: identify requires object arguments")
						}
						provider := jsonString(obj, "provider")
						subject := jsonString(obj, "subject")
						person := jsonString(obj, "person")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(identities, map[string]any{"provider": provider, "subject": subject, "person": person})
						}, ctx)
						return nil, err
					},
					"revokeIdentity": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "sign-in: revokeIdentity requires object arguments")
						}
						provider := jsonString(obj, "provider")
						subject := jsonString(obj, "subject")
						type pair struct {
							signIn base.SignInId
							person string
						}
						var theirs []pair
						var after string
						for {
							rows, next, err := signIns.RowsOfIdentity(ctx, provider, subject, 100, after)
							if err != nil {
								return nil, err
							}
							for _, r := range rows {
								if r.Principal.Kind == "person" {
									theirs = append(theirs, pair{signIn: r.SignIn, person: string(r.Principal.Person)})
								}
							}
							if next == "" {
								break
							}
							after = next
						}
						for _, p := range theirs {
							if _, err := signIns.Revoke(ctx, p.person, p.signIn); err != nil {
								return nil, err
							}
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// FlowClient wraps a *host.Reference to SignInFlow with typed Go helpers.
type FlowClient struct {
	ref *host.Reference
}

// NewFlowClient wraps a *host.Reference obtained from host.Get(ctx, SignInFlow, ...).
func NewFlowClient(ref *host.Reference) *FlowClient {
	return &FlowClient{ref: ref}
}

func (c *FlowClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// CompleteArgs are the inputs to SignInFlow.complete.
type CompleteArgs struct {
	Provider  string
	Subject   string
	Name      string
	Makes     string // "person" or "none"
	Groups    []string
	HasGroups bool
	Label     string
	Kind      SignInKind
}

// Complete maps (provider, subject) to a person, syncs provider groups if given,
// and issues a sign-in token.
func (c *FlowClient) Complete(ctx context.Context, args CompleteArgs) (Completed, error) {
	kv := []any{
		"provider", args.Provider,
		"subject", args.Subject,
		"name", args.Name,
		"makes", args.Makes,
		"label", args.Label,
		"kind", string(args.Kind),
	}
	if args.HasGroups {
		g := make([]any, len(args.Groups))
		for i, name := range args.Groups {
			g[i] = name
		}
		kv = append(kv, "groups", g)
	}
	res, err := c.ref.Call("complete", delta.JsonObjectOf(kv...), ctx)
	if err != nil {
		return Completed{}, err
	}
	obj, _ := res.(*delta.JsonObject)
	kind := jsonString(obj, "kind")
	if kind == "refused" {
		return Completed{Kind: "refused", Reason: jsonString(obj, "reason")}, nil
	}
	issuedObj, _ := obj.Value("issued").(*delta.JsonObject)
	return Completed{
		Kind:   "signed-in",
		Person: jsonString(obj, "person"),
		Issued: &IssuedSignIn{
			SignIn: base.SignInId(jsonString(issuedObj, "signIn")),
			Token:  jsonString(issuedObj, "token"),
		},
	}, nil
}

// Identify maps (provider, subject) to an existing person ID.
func (c *FlowClient) Identify(ctx context.Context, provider, subject, person string) error {
	_, err := c.ref.Call("identify", delta.JsonObjectOf(
		"provider", provider,
		"subject", subject,
		"person", person,
	), ctx)
	return err
}

// RevokeIdentity ends every sign-in of (provider, subject).
func (c *FlowClient) RevokeIdentity(ctx context.Context, provider, subject string) error {
	_, err := c.ref.Call("revokeIdentity", delta.JsonObjectOf(
		"provider", provider,
		"subject", subject,
	), ctx)
	return err
}
