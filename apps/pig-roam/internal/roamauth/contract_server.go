package roamauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// OAuthReturnReceiver is Auth's pending browser returns registry (`pi.auth.oauth-returns` v1),
// shared by the server's consumers and their callback adapters.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`OAuthReturnReceiver`).
var OAuthReturnReceiver = mustRegistry[OAuthReturnHandler, OAuthReturnHandler](PluginID("oauth-returns"), 1)

// CredentialInteraction is what a flow asks and tells the person while it runs.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`CredentialInteraction`).
type CredentialInteraction struct {
	Prompt func(ctx context.Context, prompt ai.AuthPrompt) (string, error)
	Notify func(event ai.AuthEvent)
}

// CredentialMethod is one way a flow signs in: its id ("oauth", "api_key", ...) and its label.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`CredentialMethod`).
type CredentialMethod struct {
	Method string                `json:"method"`
	Label  contracts.MessageData `json:"label"`
}

// CredentialFailurePolicy selects whose words a flow's failure messages belong to.
// FailuresPiAI (default) runs texts through PublicText; FailuresOwn forwards the flow's message verbatim.
type CredentialFailurePolicy string

const (
	FailuresPiAI CredentialFailurePolicy = "pi-ai"
	FailuresOwn  CredentialFailurePolicy = "own"
)

// CredentialFlowRunOptions are passed to CredentialFlow.Run.
type CredentialFlowRunOptions struct {
	Method        string
	Thing         *ThingID
	BrowserOrigin string
}

// CredentialFlow is a sign-in flow contributed to CredentialFlows.
// Flow pointers are compared by identity on registry reloads to interrupt/withdraw replaced flows.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`CredentialFlow`).
type CredentialFlow struct {
	Flow     FlowName
	Methods  []CredentialMethod
	Failures CredentialFailurePolicy
	Run      func(ctx context.Context, interaction CredentialInteraction, options CredentialFlowRunOptions) (delta.JsonValue, error)
}

// TableItem is one entry kept in an OrderedMap, paired with its contributing plugin name.
type TableItem[T any] struct {
	Value  T
	Plugin string
}

// OrderedMap preserves insertion order alongside key lookup (matching JS ReadonlyMap iteration order).
type OrderedMap[K comparable, V any] struct {
	keys   []K
	values map[K]V
}

// NewOrderedMap creates an empty OrderedMap.
func NewOrderedMap[K comparable, V any]() *OrderedMap[K, V] {
	return &OrderedMap[K, V]{values: make(map[K]V)}
}

// Get looks up key.
func (m *OrderedMap[K, V]) Get(key K) (V, bool) {
	if m == nil {
		var zero V
		return zero, false
	}
	v, ok := m.values[key]
	return v, ok
}

// Has reports whether key is present.
func (m *OrderedMap[K, V]) Has(key K) bool {
	if m == nil {
		return false
	}
	_, ok := m.values[key]
	return ok
}

// Len returns the number of entries.
func (m *OrderedMap[K, V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// Keys returns the keys in insertion order.
func (m *OrderedMap[K, V]) Keys() []K {
	if m == nil {
		return nil
	}
	out := make([]K, len(m.keys))
	copy(out, m.keys)
	return out
}

// Values returns the values in insertion order.
func (m *OrderedMap[K, V]) Values() []V {
	if m == nil {
		return nil
	}
	out := make([]V, len(m.keys))
	for i, k := range m.keys {
		out[i] = m.values[k]
	}
	return out
}

// All iterates entries in insertion order.
func (m *OrderedMap[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		for _, k := range m.keys {
			if !yield(k, m.values[k]) {
				return
			}
		}
	}
}

func (m *OrderedMap[K, V]) set(key K, val V) {
	if _, exists := m.values[key]; !exists {
		m.keys = append(m.keys, key)
	}
	m.values[key] = val
}

// CredentialFlows is the registry `pi.auth.credential-flows` v3 of sign-in flows by flow name.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`CredentialFlows`).
var CredentialFlows = mustRegistry[[]*CredentialFlow, *OrderedMap[FlowName, TableItem[*CredentialFlow]]](
	PluginID("credential-flows"),
	3,
)

// Adopted is the result of adopting a finished sign-in once.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`Adopted`).
type Adopted struct {
	Flow       FlowName        `json:"flow"`
	Thing      *ThingID        `json:"thing"`
	Credential delta.JsonValue `json:"credential"`
	Source     *LoginSource    `json:"source,omitempty"`
}

// AdoptedSchema is the Chord schema for Adopted.
var AdoptedSchema = contracts.Obj(
	contracts.Prop("flow", FlowNameSchema),
	contracts.Prop("thing", NullableThingSchema),
	contracts.Prop("credential", contracts.Unknown()),
	contracts.Prop("source", contracts.Opt(LoginSourceSchema)),
)

// CredentialSignIns is the server-only local contract `pi.auth.credential-sign-ins` v4 (params: {person},
// untraced, 15m linger).
// Upstream: apps/p4/plugins/auth/contract.server.ts (`CredentialSignIns`).
var CredentialSignIns = mustLocalContract(PluginID("credential-sign-ins"), contracts.LocalDeclaration{
	Version: 4,
	Params:  contracts.Params{contracts.Prop("person", contracts.Str())},
	Members: []contracts.LocalEntry{
		contracts.Mem("attempt", contracts.Union([]contracts.Schema{AttemptSchema, contracts.Nul()})),
		contracts.Mem("start", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("flow", FlowNameSchema),
				contracts.Prop("method", contracts.Str()),
				contracts.Prop("thing", contracts.Opt(contracts.Str())),
				contracts.Prop("browserOrigin", contracts.Opt(contracts.Str())),
			),
			AttemptIDSchema,
		)),
		contracts.Mem("answer", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("prompt", PromptIDSchema),
				contracts.Prop("value", contracts.Str(contracts.Max(100_000))),
			),
		)),
		contracts.Mem("cancel", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("attempt", AttemptIDSchema),
			),
		)),
		contracts.Mem("adopt", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("attempt", AttemptIDSchema),
				contracts.Prop("flow", contracts.Opt(FlowNameSchema)),
				contracts.Prop("thing", contracts.Opt(NullableThingSchema)),
			),
			AdoptedSchema,
		)),
		contracts.Mem("hold", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("flow", FlowNameSchema),
				contracts.Prop("credential", contracts.Unknown()),
				contracts.Prop("source", contracts.Opt(LoginSourceSchema)),
			),
			AttemptIDSchema,
		)),
	},
})

// SignInBinding specifies whether an adopted sign-in must be unbound or bound to Destination.Thing.
type SignInBinding string

const (
	BindingUnbound SignInBinding = "unbound"
	BindingThing   SignInBinding = "thing"
)

// SignInDestination names the person, attempt, flow, authorized Thing, and binding mode for SaveSignInCredential.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`SignInDestination`).
type SignInDestination struct {
	Person  PersonID
	Attempt AttemptID
	Flow    FlowName
	Thing   ThingID
	Binding SignInBinding
}

// PreparedCredential is returned by the prepare callback of SaveSignInCredential.
type PreparedCredential[Metadata any] struct {
	Value    any
	Metadata Metadata
}

// SavedCredential is returned by SaveSignInCredential.
type SavedCredential[Metadata any] struct {
	Token    string
	Metadata Metadata
	Source   *LoginSource
}

// SaveSignInCredential takes the finished sign-in once and stores its JSON in Secrets under dest.Thing.
// Trusted server code only, after the consumer's Make or edit permission check.
// Once taken, the attempt is spent even if preparation or the vault write fails.
// Upstream: apps/p4/plugins/auth/contract.server.ts (`saveSignInCredential`).
func SaveSignInCredential[Metadata any](
	ctx host.Ctx,
	dest SignInDestination,
	prepare func(credential delta.JsonValue) (PreparedCredential[Metadata], error),
) (SavedCredential[Metadata], error) {
	var zero SavedCredential[Metadata]
	if ctx == nil {
		return zero, errors.New("auth: missing host context")
	}
	signIns, err := ctx.Get(CredentialSignIns, delta.JsonObjectOf("person", dest.Person), host.GetOptions{})
	if err != nil {
		return zero, err
	}
	secRef, err := ctx.Get(secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return zero, err
	}

	var thingArg any
	if dest.Binding == BindingThing {
		thingArg = dest.Thing
	} else {
		thingArg = nil
	}
	adoptedVal, err := signIns.Call("adopt", delta.JsonObjectOf(
		"attempt", string(dest.Attempt),
		"flow", string(dest.Flow),
		"thing", thingArg,
	), ctx)
	if err != nil {
		return zero, err
	}
	adoptedObj, _ := adoptedVal.(*delta.JsonObject)
	var cred delta.JsonValue
	var source *LoginSource
	if adoptedObj != nil {
		cred = adoptedObj.Value("credential")
		if srcObj, _ := adoptedObj.Value("source").(*delta.JsonObject); srcObj != nil {
			source = parseLoginSource(srcObj)
		}
	}

	prepared, err := prepare(cred)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	rawBytes, err := credentialBytes(prepared.Value)
	if err != nil {
		return zero, err
	}
	defer secrets.ZeroBytes(rawBytes)

	token, _, err := secrets.NewSecretsClient(secRef).Put(ctx, dest.Thing, rawBytes)
	if err != nil {
		return zero, err
	}
	return SavedCredential[Metadata]{
		Token:    token,
		Metadata: prepared.Metadata,
		Source:   source,
	}, nil
}

// credentialBytes encodes bounded JSON without leaking credential content in errors.
func credentialBytes(value any) ([]byte, error) {
	if value == nil {
		// Upstream JSON.stringify(undefined) returns undefined -> invalid("args", "auth: the credential is not JSON").
		// JSON null is valid; handle untyped nil safely if callers pass explicit nil? Wait: in Go, JSON.stringify(null) is "null".
		// Encode nil as JSON null; functions/channels fail json.Marshal and become "not JSON".
	}
	plain := deltaToGo(value)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(plain); err != nil {
		return nil, invalidArgsError("auth: the credential is not JSON")
	}
	out := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	if len(out) > secrets.MaxSecretValueBytes {
		secrets.ZeroBytes(out)
		return nil, invalidArgsError("auth: the credential is too large")
	}
	return out, nil
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	reg, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roamauth: define registry %s: %v", name, err))
	}
	return reg
}

func invalidArgsError(msg string, personMsg ...contracts.MessageData) *data.ChordError {
	details := delta.JsonObjectOf("kind", "args")
	if len(personMsg) > 0 {
		details.Set("message", messageDataToJSON(personMsg[0]))
	}
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeInvalid,
		Message: msg,
		Details: details,
	}, nil)
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	for i, p := range msg.Params {
		params[i] = p
	}
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

func parseLoginSource(obj *delta.JsonObject) *LoginSource {
	if obj == nil {
		return nil
	}
	kind, _ := obj.Value("kind").(string)
	if kind == "" {
		return nil
	}
	src := &LoginSource{Kind: kind}
	if v, ok := obj.Value("variable").(string); ok {
		src.Variable = v
	}
	return src
}

func loginSourceToJSON(src *LoginSource) *delta.JsonObject {
	if src == nil {
		return nil
	}
	obj := delta.JsonObjectOf("kind", src.Kind)
	if src.Kind == "env" || src.Variable != "" {
		obj.Set("variable", src.Variable)
	}
	return obj
}

func deltaToGo(v any) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		m := make(map[string]any, x.Len())
		for _, k := range x.Keys() {
			m[k] = deltaToGo(x.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deltaToGo(item)
		}
		return out
	default:
		return v
	}
}
