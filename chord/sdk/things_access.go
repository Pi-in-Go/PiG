// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

// Batch A local contract names (upstream @earendil-works/pi-roam/v1/server & /v1/server/sign-in).
const (
	GivesContractName              = "pi.things.gives"
	OneThingContractName           = "pi.things.one"
	OwnerAccessContractName        = "pi.things.owner-access"
	WorkspaceKindOfContractName    = "pi.things.workspace-kind"
	PeopleContractName             = "pi.things.people"
	RolePersonsContractName        = "pi.things.role-persons"
	SignInsContractName            = "pi.sign-in.sign-ins"
	PiWorkspaceContractName        = "pi.things.pi-workspace"
	HasWorkspaceOfKindContractName = "pi.things.has-workspace-of-kind"
	OnPathContractName             = "pi.things.on-path"
	ThingsListContractName         = "pi.things.things-list"
)

// PersonName is what People.named / People.owner answer (upstream PersonName).
type PersonName struct {
	Person string `json:"person"`
	Name   string `json:"name"`
}

// SignInRecord is one sign-in row as SignIns exposes it (never its token or hash).
type SignInRecord struct {
	SignIn     string          `json:"signIn"`
	Provider   string          `json:"provider"`
	Subject    string          `json:"subject"`
	Label      string          `json:"label"`
	Kind       string          `json:"kind"`
	Principal  SignInPrincipal `json:"principal"`
	CreatedAt  int64           `json:"createdAt"`
	LastUsedAt int64           `json:"lastUsedAt"`
}

// SignInPrincipal is the person principal a sign-in authenticates as.
type SignInPrincipal struct {
	Kind   string `json:"kind"`
	Person string `json:"person"`
	Name   string `json:"name"`
	SignIn string `json:"signIn,omitempty"`
}

// IssuedSignIn is SignIns.issue's answer.
type IssuedSignIn struct {
	SignIn string `json:"signIn"`
	Token  string `json:"token"`
}

// PersonSignIns is one row of SignIns.people.
type PersonSignIns struct {
	Person     string `json:"person"`
	Count      int    `json:"count"`
	LastUsedAt int64  `json:"lastUsedAt"`
}

// CallHook executes a live hook call passing contract parameters in `params` and method
// arguments in `args` (settled bridge contract: parameters are never flattened into args).
func (c *HostBridgeClient) CallHook(ctx context.Context, hook, method string, params, args *delta.JsonObject) (delta.JsonValue, error) {
	if c == nil || c.ref == nil {
		return nil, errors.New("chord/sdk: host bridge client is nil")
	}
	if params == nil {
		params = delta.JsonObjectOf()
	}
	if args == nil {
		args = delta.JsonObjectOf()
	}
	return c.ref.Call("call", delta.JsonObjectOf(
		"hook", hook,
		"params", params,
		"method", method,
		"args", args,
	), ctx)
}

// Gives calls Gives.get live for one caller key in workspace.
func (c *HostBridgeClient) Gives(ctx context.Context, workspace, callerKey string) (map[string]any, error) {
	v, err := c.CallHook(ctx, GivesContractName, "get", delta.JsonObjectOf(
		"workspace", workspace,
		"callerKey", callerKey,
	), nil)
	if err != nil {
		return nil, err
	}
	return decodeGivesValue(v), nil
}

// GivesSnapshot returns the answers and their live version atomically.
func (c *HostBridgeClient) GivesSnapshot(ctx context.Context, workspace, callerKey string) (map[string]any, string, error) {
	v, err := c.CallHook(ctx, GivesContractName, "snapshot", delta.JsonObjectOf(
		"workspace", workspace,
		"callerKey", callerKey,
	), nil)
	if err != nil {
		return nil, "", err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return nil, "", nil
	}
	return decodeGivesValue(obj.Value("value")), jsonString(obj, "version"), nil
}

// GivesWatch opens a live watch with the version from GivesSnapshot: if the World
// already differs, Go answers immediately instead of missing the change.
func (c *HostBridgeClient) GivesWatch(ctx context.Context, workspace, callerKey, version string) (map[string]any, error) {
	params := delta.JsonObjectOf("workspace", workspace, "callerKey", callerKey)
	if version != "" {
		params.Set("version", version)
	}
	v, err := c.CallHook(ctx, GivesContractName, "watch", params, nil)
	if err != nil {
		return nil, err
	}
	return decodeGivesValue(v), nil
}

func decodeGivesValue(v delta.JsonValue) map[string]any {
	if v == nil {
		return nil
	}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	out := make(map[string]any, len(obj.Keys()))
	for _, k := range obj.Keys() {
		out[k] = accessJSONValueToAny(obj.Value(k))
	}
	return out
}

// OneThing calls OneThing.get live for kind.
func (c *HostBridgeClient) OneThing(ctx context.Context, kind string) (string, error) {
	v, err := c.CallHook(ctx, OneThingContractName, "get", delta.JsonObjectOf("kind", kind), nil)
	if err != nil || v == nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// OwnerAccess calls OwnerAccess.get live for callerKey.
func (c *HostBridgeClient) OwnerAccess(ctx context.Context, callerKey string) (bool, error) {
	v, err := c.CallHook(ctx, OwnerAccessContractName, "get", delta.JsonObjectOf("callerKey", callerKey), nil)
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// WorkspaceKindOf calls WorkspaceKindOf.get live; ok is false while the workspace has no live line.
func (c *HostBridgeClient) WorkspaceKindOf(ctx context.Context, workspace string) (kind string, ok bool, err error) {
	v, err := c.CallHook(ctx, WorkspaceKindOfContractName, "get", delta.JsonObjectOf("workspace", workspace), nil)
	if err != nil {
		return "", false, err
	}
	kind, ok = decodeWorkspaceKind(v)
	return kind, ok, nil
}

// WorkspaceKindOfSnapshot returns the live kind and its version atomically.
func (c *HostBridgeClient) WorkspaceKindOfSnapshot(ctx context.Context, workspace string) (kind string, ok bool, version string, err error) {
	v, err := c.CallHook(ctx, WorkspaceKindOfContractName, "snapshot", delta.JsonObjectOf("workspace", workspace), nil)
	if err != nil {
		return "", false, "", err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return "", false, "", nil
	}
	kind, ok = decodeWorkspaceKind(obj.Value("value"))
	return kind, ok, jsonString(obj, "version"), nil
}

// WorkspaceKindOfWatch opens a live watch with the version from WorkspaceKindOfSnapshot.
func (c *HostBridgeClient) WorkspaceKindOfWatch(ctx context.Context, workspace, version string) (kind string, ok bool, err error) {
	params := delta.JsonObjectOf("workspace", workspace)
	if version != "" {
		params.Set("version", version)
	}
	v, err := c.CallHook(ctx, WorkspaceKindOfContractName, "watch", params, nil)
	if err != nil {
		return "", false, err
	}
	kind, ok = decodeWorkspaceKind(v)
	return kind, ok, nil
}

func decodeWorkspaceKind(v delta.JsonValue) (string, bool) {
	s, _ := v.(string)
	if s == "" {
		return "", false
	}
	return s, true
}

// RolePersons calls RolePersons.get live for workspace.
func (c *HostBridgeClient) RolePersons(ctx context.Context, workspace string) ([]string, error) {
	v, err := c.CallHook(ctx, RolePersonsContractName, "get", delta.JsonObjectOf("workspace", workspace), nil)
	if err != nil {
		return nil, err
	}
	return jsonStringSlice(v), nil
}

// HasWorkspaceOfKind calls HasWorkspaceOfKind.get live for kind.
func (c *HostBridgeClient) HasWorkspaceOfKind(ctx context.Context, kind string) (bool, error) {
	v, err := c.CallHook(ctx, HasWorkspaceOfKindContractName, "get", delta.JsonObjectOf("kind", kind), nil)
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// PiWorkspace calls PiWorkspace.get live for the Pi workspace id.
func (c *HostBridgeClient) PiWorkspace(ctx context.Context) (string, error) {
	v, err := c.CallHook(ctx, PiWorkspaceContractName, "get", nil, nil)
	if err != nil || v == nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// OnPath calls OnPath.get live for workspace and callerKey.
func (c *HostBridgeClient) OnPath(ctx context.Context, workspace, callerKey string) (bool, error) {
	v, err := c.CallHook(ctx, OnPathContractName, "get", delta.JsonObjectOf(
		"workspace", workspace,
		"callerKey", callerKey,
	), nil)
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// ThingsListRows calls ThingsList.get live as server code.
func (c *HostBridgeClient) ThingsListRows(ctx context.Context, workspace, kind, from string) ([]map[string]any, error) {
	v, err := c.CallHook(ctx, ThingsListContractName, "get", delta.JsonObjectOf(
		"workspace", workspace,
		"kind", kind,
		"from", from,
	), nil)
	if err != nil {
		return nil, err
	}
	items, _ := v.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if obj, ok := item.(*delta.JsonObject); ok && obj != nil {
			m, _ := accessJSONValueToAny(obj).(map[string]any)
			if m != nil {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// PeopleNamed calls People.named; nil when the person is gone.
func (c *HostBridgeClient) PeopleNamed(ctx context.Context, person string) (*PersonName, error) {
	v, err := c.CallHook(ctx, PeopleContractName, "named", nil, delta.JsonObjectOf("person", person))
	if err != nil || v == nil {
		return nil, err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return nil, nil
	}
	return decodePersonName(obj), nil
}

// PeopleOwner calls People.owner.
func (c *HostBridgeClient) PeopleOwner(ctx context.Context) (PersonName, error) {
	v, err := c.CallHook(ctx, PeopleContractName, "owner", nil, nil)
	if err != nil {
		return PersonName{}, err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return PersonName{}, errors.New("chord/sdk: invalid People.owner response")
	}
	return *decodePersonName(obj), nil
}

// PeopleCreate calls People.createPerson with a madeBy source object.
func (c *HostBridgeClient) PeopleCreate(ctx context.Context, name string, madeBy *delta.JsonObject) (string, error) {
	if madeBy == nil {
		madeBy = delta.JsonObjectOf("kind", "manual")
	}
	v, err := c.CallHook(ctx, PeopleContractName, "createPerson", nil, delta.JsonObjectOf(
		"name", name,
		"madeBy", madeBy,
	))
	if err != nil || v == nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

// PeopleSetSourceGroups calls People.setSourceGroups for a named plugin source.
func (c *HostBridgeClient) PeopleSetSourceGroups(ctx context.Context, plugin, sourceName, person string, groups []string) error {
	arr := make([]any, len(groups))
	for i, g := range groups {
		arr[i] = g
	}
	_, err := c.CallHook(ctx, PeopleContractName, "setSourceGroups", nil, delta.JsonObjectOf(
		"source", delta.JsonObjectOf("kind", "plugin", "plugin", plugin, "name", sourceName),
		"person", person,
		"groups", arr,
	))
	return err
}

// SignInsIssue calls SignIns.issue.
func (c *HostBridgeClient) SignInsIssue(ctx context.Context, person, name, provider, subject, label, kind string) (IssuedSignIn, error) {
	v, err := c.CallHook(ctx, SignInsContractName, "issue", nil, delta.JsonObjectOf(
		"person", person,
		"name", name,
		"provider", provider,
		"subject", subject,
		"label", label,
		"kind", kind,
	))
	if err != nil {
		return IssuedSignIn{}, err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return IssuedSignIn{}, errors.New("chord/sdk: invalid SignIns.issue response")
	}
	return IssuedSignIn{SignIn: jsonString(obj, "signIn"), Token: jsonString(obj, "token")}, nil
}

// SignInsVerify calls SignIns.verify; nil when the token authenticates nothing.
func (c *HostBridgeClient) SignInsVerify(ctx context.Context, token string) (*SignInPrincipal, error) {
	v, err := c.CallHook(ctx, SignInsContractName, "verify", nil, delta.JsonObjectOf("token", token))
	if err != nil || v == nil {
		return nil, err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return nil, nil
	}
	return &SignInPrincipal{
		Kind:   jsonString(obj, "kind"),
		Person: jsonString(obj, "person"),
		Name:   jsonString(obj, "name"),
		SignIn: jsonString(obj, "signIn"),
	}, nil
}

// SignInsRevoke calls SignIns.revoke.
func (c *HostBridgeClient) SignInsRevoke(ctx context.Context, person, signIn string) (bool, error) {
	v, err := c.CallHook(ctx, SignInsContractName, "revoke", nil, delta.JsonObjectOf("person", person, "signIn", signIn))
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// SignInsRevokeOf calls SignIns.revokeOf.
func (c *HostBridgeClient) SignInsRevokeOf(ctx context.Context, persons []string) error {
	arr := make([]any, len(persons))
	for i, p := range persons {
		arr[i] = p
	}
	_, err := c.CallHook(ctx, SignInsContractName, "revokeOf", nil, delta.JsonObjectOf("persons", arr))
	return err
}

// SignInsURLToken calls SignIns.urlToken (once-lasting token).
func (c *HostBridgeClient) SignInsURLToken(ctx context.Context, signIn, path string) (string, error) {
	v, err := c.CallHook(ctx, SignInsContractName, "urlToken", nil, delta.JsonObjectOf(
		"signIn", signIn,
		"path", path,
	))
	if err != nil {
		return "", err
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return "", nil
	}
	return jsonString(obj, "url"), nil
}

// SignInsRowsOfProvider calls SignIns rows.ofProvider.
func (c *HostBridgeClient) SignInsRowsOfProvider(ctx context.Context, provider string) ([]SignInRecord, error) {
	return c.signInsRows(ctx, "rows.ofProvider", delta.JsonObjectOf("provider", provider))
}

// SignInsRowsOfPersonByLastUse calls SignIns rows.ofPersonByLastUse.
func (c *HostBridgeClient) SignInsRowsOfPersonByLastUse(ctx context.Context, person string) ([]SignInRecord, error) {
	return c.signInsRows(ctx, "rows.ofPersonByLastUse", delta.JsonObjectOf("person", person))
}

// SignInsRowsOfIdentity calls SignIns rows.ofIdentity.
func (c *HostBridgeClient) SignInsRowsOfIdentity(ctx context.Context, provider, subject string) ([]SignInRecord, error) {
	return c.signInsRows(ctx, "rows.ofIdentity", delta.JsonObjectOf("provider", provider, "subject", subject))
}

// SignInsAllRows calls SignIns rows.all.
func (c *HostBridgeClient) SignInsAllRows(ctx context.Context) ([]SignInRecord, error) {
	return c.signInsRows(ctx, "rows.all", nil)
}

func (c *HostBridgeClient) signInsRows(ctx context.Context, method string, args *delta.JsonObject) ([]SignInRecord, error) {
	v, err := c.CallHook(ctx, SignInsContractName, method, nil, args)
	if err != nil {
		return nil, err
	}
	items, _ := v.([]any)
	out := make([]SignInRecord, 0, len(items))
	for _, item := range items {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		rec := SignInRecord{
			SignIn:     jsonString(obj, "signIn"),
			Provider:   jsonString(obj, "provider"),
			Subject:    jsonString(obj, "subject"),
			Label:      jsonString(obj, "label"),
			Kind:       jsonString(obj, "kind"),
			CreatedAt:  jsonInt64(obj, "createdAt"),
			LastUsedAt: jsonInt64(obj, "lastUsedAt"),
		}
		if pobj, ok := obj.Value("principal").(*delta.JsonObject); ok && pobj != nil {
			rec.Principal = SignInPrincipal{
				Kind:   jsonString(pobj, "kind"),
				Person: jsonString(pobj, "person"),
				Name:   jsonString(pobj, "name"),
				SignIn: jsonString(pobj, "signIn"),
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

// SignInsPeople calls SignIns.people.
func (c *HostBridgeClient) SignInsPeople(ctx context.Context) ([]PersonSignIns, error) {
	v, err := c.CallHook(ctx, SignInsContractName, "people", nil, nil)
	if err != nil {
		return nil, err
	}
	items, _ := v.([]any)
	out := make([]PersonSignIns, 0, len(items))
	for _, item := range items {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		count := jsonInt64(obj, "count")
		out = append(out, PersonSignIns{
			Person:     jsonString(obj, "person"),
			Count:      int(count),
			LastUsedAt: jsonInt64(obj, "lastUsedAt"),
		})
	}
	return out, nil
}

func decodePersonName(obj *delta.JsonObject) *PersonName {
	if obj == nil {
		return nil
	}
	return &PersonName{Person: jsonString(obj, "person"), Name: jsonString(obj, "name")}
}

func jsonString(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	switch v := obj.Value(key).(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

func accessJSONValueToAny(v delta.JsonValue) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		m := make(map[string]any, len(x.Keys()))
		for _, k := range x.Keys() {
			m[k] = accessJSONValueToAny(x.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = accessJSONValueToAny(item)
		}
		return out
	default:
		return v
	}
}

func jsonStringSlice(v delta.JsonValue) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
