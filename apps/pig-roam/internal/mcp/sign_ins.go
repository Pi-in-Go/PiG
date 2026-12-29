package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Auth plugin contract and registry bindings (`pi.auth.*`) consumed by mcp.
// Reuses canonical definitions from internal/roamauth so host registry contributions match exact types.
// Upstream: apps/p4/plugins/auth/contract.server.ts.
var (
	// AuthOAuthReturnReceiverRegistry is `pi.auth.oauth-returns` v1.
	AuthOAuthReturnReceiverRegistry = roamauth.OAuthReturnReceiver

	// AuthCredentialFlowsRegistry is `pi.auth.credential-flows` v3.
	AuthCredentialFlowsRegistry = roamauth.CredentialFlows

	// AuthCredentialSignIns is `pi.auth.credential-sign-ins` v4.
	AuthCredentialSignIns = roamauth.CredentialSignIns
)

// AuthCredentialInteraction is what a sign-in flow asks and tells the person while running.
// Upstream: apps/p4/plugins/auth/contract.server.ts:52-56.
type AuthCredentialInteraction = roamauth.CredentialInteraction

// AuthCredentialMethod is one sign-in method offered by an AuthCredentialFlow.
type AuthCredentialMethod = roamauth.CredentialMethod

// AuthCredentialFlowOptions carries the options passed into AuthCredentialFlow.Run.
type AuthCredentialFlowOptions = roamauth.CredentialFlowRunOptions

// AuthCredentialFlow is one sign-in flow pointer registered in AuthCredentialFlowsRegistry.
// Upstream: apps/p4/plugins/auth/contract.server.ts:72-86.
type AuthCredentialFlow = *roamauth.CredentialFlow

// SignInDestination names the person, attempt, flow, and destination thing for SaveSignInCredential.
// Upstream: apps/p4/plugins/auth/contract.server.ts:146-152.
type SignInDestination struct {
	Person  roamauth.PersonID
	Attempt roamauth.AttemptID
	Flow    roamauth.FlowName
	Thing   roamauth.ThingID
	Binding string // "unbound" | "thing"
}

// SavedSignInCredential is returned by SaveSignInCredential.
type SavedSignInCredential[Metadata any] struct {
	Token    string
	Metadata Metadata
	Source   *roamauth.LoginSource
}

// SaveSignInCredential adopts a finished sign-in once and stores its prepared JSON
// in Secrets under destination.Thing.
// Upstream: apps/p4/plugins/auth/contract.server.ts:163-187.
func SaveSignInCredential[Metadata any](
	ctx context.Context,
	h host.Ctx,
	dest SignInDestination,
	prepare func(credential delta.JsonValue) (value any, metadata Metadata, err error),
) (SavedSignInCredential[Metadata], error) {
	var zero SavedSignInCredential[Metadata]
	signInsRef, err := h.Get(AuthCredentialSignIns, delta.JsonObjectOf("person", dest.Person), host.GetOptions{})
	if err != nil {
		return zero, err
	}
	defer signInsRef.Release()

	secretsRef, err := h.Get(secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return zero, err
	}
	defer secretsRef.Release()
	secretsClient := secrets.NewSecretsClient(secretsRef)

	var thingTarget any
	if dest.Binding == "thing" {
		thingTarget = dest.Thing
	} else {
		thingTarget = nil
	}
	adoptedRaw, err := signInsRef.Call("adopt", delta.JsonObjectOf(
		"attempt", string(dest.Attempt),
		"flow", string(dest.Flow),
		"thing", thingTarget,
	), ctx)
	if err != nil {
		return zero, err
	}
	adoptedObj, _ := adoptedRaw.(*delta.JsonObject)
	var cred delta.JsonValue
	if adoptedObj != nil {
		cred = adoptedObj.Value("credential")
	}
	value, metadata, err := prepare(cred)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	rawBytes, err := credentialBytes(value)
	if err != nil {
		return zero, err
	}
	defer secrets.ZeroBytes(rawBytes)

	token, _, err := secretsClient.Put(ctx, dest.Thing, rawBytes)
	if err != nil {
		return zero, err
	}
	return SavedSignInCredential[Metadata]{
		Token:    token,
		Metadata: metadata,
	}, nil
}

func credentialBytes(value any) ([]byte, error) {
	raw, err := json.Marshal(deltaToGo(value))
	if err != nil || string(raw) == "undefined" || len(raw) == 0 {
		return nil, invalidArgsError("auth: the credential is not JSON")
	}
	if len(raw) > secrets.MaxSecretValueBytes {
		return nil, invalidArgsError("auth: the credential is too large")
	}
	return raw, nil
}

// McpSignIns is the local contract `pi.mcp.sign-ins` v3.
// Upstream: apps/p4/plugins/mcp/sign-ins.ts:36-61.
var McpSignIns = mustDefineLocalContract(PluginID("sign-ins"), contracts.LocalDeclaration{
	Version: 3,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("setTransport", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("transport", McpTransportSchema),
		))),
		contracts.Mem("makeWithSource", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("transport", McpTransportSchema),
			contracts.Prop("source", contracts.Str(contracts.Min(1), contracts.Max(200))),
			contracts.Prop("by", contracts.Str()),
		))),
		contracts.Mem("followSource", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
		))),
		contracts.Mem("deleted", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
		))),
		contracts.Mem("keep", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("attempt", roamauth.AttemptIDSchema),
		))),
		contracts.Mem("drop", contracts.NewMethod(contracts.Obj(
			contracts.Prop("server", McpServerIDSchema),
		))),
	},
})

// SignInsOptions configures ServeSignIns.
type SignInsOptions struct {
	// KeepOnly overrides the startup secret-sweep helper when provided.
	KeepOnly func(ctx context.Context, server McpServerID, keepToken string) error
	// SaveCredential optionally overrides SaveSignInCredential in unit tests.
	SaveCredential func(ctx context.Context, h host.Ctx, dest SignInDestination) (token string, url string, err error)
	// OnError receives non-fatal cleanup error reports.
	OnError func(label string, err error)
}

// ServeSignIns serves McpSignIns on h.
// Upstream: apps/p4/plugins/mcp/sign-ins.ts:64-153.
func ServeSignIns(h host.FacetHost, opts ...SignInsOptions) error {
	var opt SignInsOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	reportErr := opt.OnError
	if reportErr == nil {
		reportErr = func(string, error) {}
	}

	return h.Serve(
		McpSignIns,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			storeRef := self.Get(McpStore, delta.NewJsonObject(0))
			secretsRef := self.Get(secrets.Secrets, delta.NewJsonObject(0))
			secretsClient := secrets.NewSecretsClient(secretsRef)
			thingSecretsRef := self.Get(secrets.SecretRecords, delta.NewJsonObject(0))
			valuesRef := self.Get(secrets.EncryptedValueStore, delta.NewJsonObject(0))
			sourcesReg := self.Registry(base.EraseRegistry(McpSignInSourcesRegistry))

			self.Open(
				func(ctx context.Context) (any, error) {
					idsRaw, err := storeRef.Call("ids", delta.NewJsonObject(0), ctx)
					if err != nil {
						return nil, err
					}
					idsList, _ := idsRaw.([]any)
					serversKeyed := storeRef.Keyed("servers")
					for _, item := range idsList {
						server, _ := item.(string)
						if server == "" {
							continue
						}
						val, _, err := serversKeyed.Get(ctx, server)
						if err != nil {
							return nil, err
						}
						stored := storedFromJSON(val)
						if err := sweepServerSecrets(ctx, secretsRef, thingSecretsRef, valuesRef, opt.KeepOnly, server, stored.Token); err != nil {
							return nil, err
						}
					}
					return struct{}{}, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					return nil
				},
			)

			cleanUp := func(ctx context.Context, server McpServerID) {
				val, _, err := storeRef.Keyed("servers").Get(ctx, server)
				if err != nil {
					reportErr(fmt.Sprintf("mcp: retired secrets of %s stay for now", server), err)
					return
				}
				retired := storedFromJSON(val).Retired
				if len(retired) == 0 {
					return
				}
				for _, token := range retired {
					if err := secretsClient.Remove(ctx, server, token); err != nil {
						reportErr(fmt.Sprintf("mcp: retired secrets of %s stay for now", server), err)
						return
					}
				}
				retiredArgs := make([]any, len(retired))
				for i, t := range retired {
					retiredArgs[i] = t
				}
				if _, err := storeRef.Call("forget", delta.JsonObjectOf("server", server, "tokens", retiredArgs), ctx); err != nil {
					reportErr(fmt.Sprintf("mcp: retired secrets of %s stay for now", server), err)
				}
			}

			sourcesMap := func() map[string]McpSignInSource {
				m, _ := sourcesReg.Value().(map[string]McpSignInSource)
				return m
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"setTransport": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						if _, err := storeRef.Call("setTransport", obj, ctx); err != nil {
							return nil, err
						}
						cleanUp(ctx, jsonStr(obj, "server"))
						return nil, nil
					},
					"keep": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						person := jsonStr(obj, "person")
						attempt := roamauth.AttemptID(jsonStr(obj, "attempt"))

						var token, signedURL string
						var err error
						if opt.SaveCredential != nil {
							hCtx, _ := ctx.(host.Ctx)
							token, signedURL, err = opt.SaveCredential(ctx, hCtx, SignInDestination{
								Person:  person,
								Attempt: attempt,
								Flow:    MCPFlow,
								Thing:   server,
								Binding: "thing",
							})
						} else {
							hCtx, ok := ctx.(host.Ctx)
							if !ok {
								return nil, fmt.Errorf("mcp: keep requires host.Ctx")
							}
							var saved SavedSignInCredential[string]
							saved, err = SaveSignInCredential(ctx, hCtx, SignInDestination{
								Person:  person,
								Attempt: attempt,
								Flow:    MCPFlow,
								Thing:   server,
								Binding: "thing",
							}, func(credential delta.JsonValue) (any, string, error) {
								credObj, _ := credential.(*delta.JsonObject)
								if credObj == nil {
									return nil, "", invalidArgsError("auth: the credential is not JSON")
								}
								u := jsonStr(credObj, "url")
								stateVal := credObj.Value("state")
								return stateVal, u, nil
							})
							token = saved.Token
							signedURL = saved.Metadata
						}
						if err != nil {
							return nil, err
						}

						selectedRaw, err := storeRef.Call("setToken", delta.JsonObjectOf(
							"server", server,
							"token", token,
							"url", signedURL,
						), ctx)
						if err != nil {
							return nil, err
						}
						if selected, _ := selectedRaw.(bool); !selected {
							_ = secretsClient.Remove(ctx, server, token)
							return nil, invalidArgsError(
								fmt.Sprintf("mcp: %s's address changed during the sign-in", server),
								Message("addressChanged"),
							)
						}
						cleanUp(ctx, server)
						return nil, nil
					},
					"makeWithSource": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						server := jsonStr(obj, "server")
						sourceName := jsonStr(obj, "source")
						by := base.PluginName(jsonStr(obj, "by"))
						transportVal := obj.Value("transport")
						transport, _ := transportFromJSON(transportVal)

						entry, hasEntry := sourcesMap()[sourceName]
						var srcURL string
						var hasURL bool
						if hasEntry && entry.URL != nil {
							srcURL, hasURL = entry.URL()
						}
						if !hasEntry || entry.Maker != by || transport == nil || transport.Kind != "http" || !hasURL || srcURL != transport.URL {
							makerName := "no plugin"
							if hasEntry {
								makerName = string(entry.Maker)
							}
							return nil, forbiddenError(
								fmt.Sprintf("mcp: only %s makes a server signed in through %s", makerName, sourceName),
								Message("sourceFixed"),
							)
						}
						_, err := storeRef.Call("make", delta.JsonObjectOf(
							"server", server,
							"transport", transportVal,
							"source", sourceName,
						), ctx)
						return nil, err
					},
					"followSource": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						server := jsonStr(args.(*delta.JsonObject), "server")
						val, _, err := storeRef.Keyed("servers").Get(ctx, server)
						if err != nil {
							return nil, err
						}
						stored := storedFromJSON(val)
						if stored.Source == "" {
							return nil, nil
						}
						entry, ok := sourcesMap()[stored.Source]
						if !ok || entry.URL == nil {
							return nil, nil
						}
						url, hasURL := entry.URL()
						if !hasURL {
							return nil, nil
						}
						if stored.Transport != nil && stored.Transport.Kind == "http" && stored.Transport.URL == url {
							return nil, nil
						}
						_, err = storeRef.Call("setTransport", delta.JsonObjectOf(
							"server", server,
							"transport", delta.JsonObjectOf("kind", "http", "url", url),
						), ctx)
						return nil, err
					},
					"deleted": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						server := jsonStr(args.(*delta.JsonObject), "server")
						val, _, err := storeRef.Keyed("servers").Get(ctx, server)
						if err != nil {
							return nil, err
						}
						stored := storedFromJSON(val)
						if stored.Source != "" {
							if entry, ok := sourcesMap()[stored.Source]; ok && entry.Gone != nil {
								if err := entry.Gone(ctx, server); err != nil {
									return nil, err
								}
							}
						}
						_, err = storeRef.Call("clear", delta.JsonObjectOf("server", server), ctx)
						return nil, err
					},
					"drop": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						server := jsonStr(args.(*delta.JsonObject), "server")
						if _, err := storeRef.Call("dropToken", delta.JsonObjectOf("server", server), ctx); err != nil {
							return nil, err
						}
						cleanUp(ctx, server)
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func sweepServerSecrets(
	ctx context.Context,
	secretsRef *host.Reference,
	thingSecrets *host.Reference,
	valuesRef *host.Reference,
	custom func(ctx context.Context, server McpServerID, keepToken string) error,
	server McpServerID,
	keepToken string,
) error {
	if custom != nil {
		return custom(ctx, server, keepToken)
	}
	// If the host's Secrets implementation provides keepOnly (v3), invoke it directly.
	keepArgs := delta.JsonObjectOf("thing", server)
	if keepToken != "" {
		keepArgs.Set("token", keepToken)
	}
	if _, err := secretsRef.Call("keepOnly", keepArgs, ctx); err == nil {
		return nil
	}
	// Fallback for PiG Roam Secrets v2: query SecretRecords (`p4.things.secret-records`) and
	// EncryptedValueStore (`p4.secrets.encrypted-value-store`) to drop any orphaned
	// token whose hash differs from secrets.HashToken(keepToken).
	if thingSecrets == nil || valuesRef == nil {
		return nil
	}
	ofThing := thingSecrets.Queries("secrets")["ofThing"]
	if ofThing == nil {
		return nil
	}
	keepHash := ""
	if keepToken != "" {
		keepHash = secrets.HashToken(keepToken)
	}
	for {
		page, err := ofThing.Page(delta.JsonObjectOf("thing", server), 50, ctx, contracts.QueryPageOptions{})
		if err != nil {
			// If ThingSecrets is not mounted on this host, do not fail Open.
			_, isChord := data.IsChordError(err)
			if strings.Contains(err.Error(), "not") || isChord {
				return nil
			}
			return err
		}
		removedAny := false
		for _, item := range page.Items {
			rowObj, _ := item.(*delta.JsonObject)
			if rowObj == nil {
				continue
			}
			tokenHash := jsonStr(rowObj, "tokenHash")
			if keepHash != "" && tokenHash == keepHash {
				continue
			}
			removedAny = true
			if _, err := valuesRef.Call("remove", delta.JsonObjectOf(
				"reference", jsonStr(rowObj, "reference"),
				"tokenHash", tokenHash,
				"thing", jsonStr(rowObj, "thing"),
				"vault", jsonStr(rowObj, "vault"),
			), ctx); err != nil {
				return err
			}
			if _, err := thingSecrets.Call("remove", delta.JsonObjectOf(
				"tokenHash", tokenHash,
				"thing", jsonStr(rowObj, "thing"),
			), ctx); err != nil {
				return err
			}
		}
		if !removedAny || page.Next == nil {
			return nil
		}
	}
}

func deltaToGo(v delta.JsonValue) any {
	switch val := v.(type) {
	case *delta.JsonObject:
		if val == nil {
			return nil
		}
		m := make(map[string]any, len(val.Keys()))
		for _, k := range val.Keys() {
			m[k] = deltaToGo(val.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = deltaToGo(item)
		}
		return out
	default:
		return val
	}
}

func goToDelta(v any) delta.JsonValue {
	switch val := v.(type) {
	case nil:
		return nil
	case map[string]any:
		if val == nil {
			return nil
		}
		obj := delta.NewJsonObject(len(val))
		for k, elem := range val {
			obj.Set(k, goToDelta(elem))
		}
		return obj
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = goToDelta(elem)
		}
		return out
	case []string:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = elem
		}
		return out
	case json.RawMessage:
		if len(val) == 0 {
			return nil
		}
		var parsed any
		if err := json.Unmarshal(val, &parsed); err != nil {
			return nil
		}
		return goToDelta(parsed)
	default:
		return val
	}
}
