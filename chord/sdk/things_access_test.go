// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestHostBridgeClientThingsAccessHelpers(t *testing.T) {
	ctx := context.Background()
	addr := GoPluginParentHostKind().Address(nil)
	h, err := host.CreateHost(host.HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	type callSeen struct {
		hook, method string
		params, args *delta.JsonObject
	}
	var seen []callSeen
	bridgeContract, err := HooksHostBridgeContract(nil)
	if err != nil {
		t.Fatalf("HooksHostBridgeContract: %v", err)
	}
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(bridgeContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"snapshots": host.Expose(state.NewConstant(delta.JsonObjectOf())),
				},
				Methods: map[string]contracts.MethodFunction{
					"call": func(raw delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, ok := raw.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, errors.New("expected call object")
						}
						hook, _ := obj.Value("hook").(string)
						method, _ := obj.Value("method").(string)
						params, _ := obj.Value("params").(*delta.JsonObject)
						callArgs, _ := obj.Value("args").(*delta.JsonObject)
						seen = append(seen, callSeen{hook: hook, method: method, params: params, args: callArgs})
						switch hook {
						case GivesContractName:
							if method == "snapshot" {
								return delta.JsonObjectOf(
									"value", delta.JsonObjectOf("thing-1", delta.JsonObjectOf("ticks", []any{"read"})),
									"version", "gv1",
								), nil
							}
							return delta.JsonObjectOf("thing-1", delta.JsonObjectOf("ticks", []any{"read"})), nil
						case OneThingContractName:
							return "thing-1", nil
						case OwnerAccessContractName:
							return true, nil
						case WorkspaceKindOfContractName:
							if method == "snapshot" {
								return delta.JsonObjectOf("value", "acme.kind", "version", "kv1"), nil
							}
							return "acme.kind", nil
						case RolePersonsContractName:
							return []any{"p-1", "p-2"}, nil
						case HasWorkspaceOfKindContractName:
							return true, nil
						case PiWorkspaceContractName:
							return "ws-pi", nil
						case OnPathContractName:
							return true, nil
						case ThingsListContractName:
							return []any{delta.JsonObjectOf("thing", "thing-1", "name", "Item")}, nil
						case PeopleContractName:
							switch method {
							case "named":
								if p, _ := callArgs.Value("person").(string); p == "missing" {
									return nil, nil
								}
								return delta.JsonObjectOf("person", "p-1", "name", "Ada"), nil
							case "owner":
								return delta.JsonObjectOf("person", "owner-1", "name", "Owner"), nil
							case "createPerson":
								return "p-new", nil
							case "setSourceGroups":
								return nil, nil
							}
						case SignInsContractName:
							switch method {
							case "issue":
								return delta.JsonObjectOf("signIn", "si-1", "token", "si-1.secret"), nil
							case "verify":
								if tok, _ := callArgs.Value("token").(string); tok != "si-1.secret" {
									return nil, nil
								}
								return delta.JsonObjectOf("kind", "person", "person", "p-1", "name", "Ada", "signIn", "si-1"), nil
							case "revoke":
								return true, nil
							case "revokeOf":
								return nil, nil
							case "urlToken":
								return delta.JsonObjectOf("url", "/attach?t=1"), nil
							case "rows.ofProvider", "rows.ofPersonByLastUse", "rows.ofIdentity", "rows.all":
								return []any{delta.JsonObjectOf(
									"signIn", "si-1",
									"provider", "test",
									"subject", "sub-1",
									"label", "browser",
									"kind", "browser",
									"principal", delta.JsonObjectOf("kind", "person", "person", "p-1", "name", "Ada", "signIn", "si-1"),
									"createdAt", int64(100),
									"lastUsedAt", int64(200),
								)}, nil
							case "people":
								return []any{delta.JsonObjectOf("person", "p-1", "count", int64(2), "lastUsedAt", int64(200))}, nil
							}
						case "pi.fail":
							return nil, data.NewChordError(data.ChordErrorInit{Code: data.CodeForbidden, Message: "denied"}, nil)
						}
						return nil, errors.New("unexpected hook " + hook + "/" + method)
					},
				},
			}, nil
		}), host.ServeOptions{Admit: func(_ *delta.JsonObject, _ data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf()))), nil
		}})
	})
	if report, err := h.Load([]host.HostFacet{{Name: "pi.hooks.host", Facet: facet}}, ctx); err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	ref, err := h.Get(ctx, bridgeContract, delta.JsonObjectOf(), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get pi.hooks.host: %v", err)
	}
	defer ref.Release()
	client := &HostBridgeClient{ref: ref}

	answers, err := client.Gives(ctx, "ws-1", "person:p-1")
	if err != nil || answers["thing-1"] == nil {
		t.Fatalf("Gives = (%v, %v)", answers, err)
	}
	if got := seen[len(seen)-1]; got.hook != GivesContractName || got.method != "get" ||
		got.params.Value("workspace") != "ws-1" || got.params.Value("callerKey") != "person:p-1" || len(got.args.Keys()) != 0 {
		t.Fatalf("Gives wire params: %+v", got)
	}
	if thing, err := client.OneThing(ctx, "acme.kind"); err != nil || thing != "thing-1" {
		t.Fatalf("OneThing = (%q,%v)", thing, err)
	}
	if ok, err := client.OwnerAccess(ctx, "person:p-1"); err != nil || !ok {
		t.Fatalf("OwnerAccess = (%v,%v)", ok, err)
	}
	if kind, ok, err := client.WorkspaceKindOf(ctx, "ws-1"); err != nil || !ok || kind != "acme.kind" {
		t.Fatalf("WorkspaceKindOf = (%q,%v,%v)", kind, ok, err)
	}
	givesSnap, givesVersion, err := client.GivesSnapshot(ctx, "ws-1", "person:p-1")
	if err != nil || givesSnap["thing-1"] == nil || givesVersion != "gv1" {
		t.Fatalf("GivesSnapshot = (%v,%q,%v)", givesSnap, givesVersion, err)
	}
	if _, err := client.GivesWatch(ctx, "ws-1", "person:p-1", givesVersion); err != nil {
		t.Fatalf("GivesWatch: %v", err)
	}
	if got := seen[len(seen)-1]; got.hook != GivesContractName || got.method != "watch" || got.params.Value("version") != "gv1" {
		t.Fatalf("GivesWatch wire params: %+v", got)
	}
	kindSnap, kindOK, kindVersion, err := client.WorkspaceKindOfSnapshot(ctx, "ws-1")
	if err != nil || !kindOK || kindSnap != "acme.kind" || kindVersion != "kv1" {
		t.Fatalf("WorkspaceKindOfSnapshot = (%q,%v,%q,%v)", kindSnap, kindOK, kindVersion, err)
	}
	if kind, ok, err := client.WorkspaceKindOfWatch(ctx, "ws-1", kindVersion); err != nil || !ok || kind != "acme.kind" {
		t.Fatalf("WorkspaceKindOfWatch = (%q,%v,%v)", kind, ok, err)
	}
	if got := seen[len(seen)-1]; got.hook != WorkspaceKindOfContractName || got.method != "watch" || got.params.Value("version") != "kv1" {
		t.Fatalf("WorkspaceKindOfWatch wire params: %+v", got)
	}
	if roles, err := client.RolePersons(ctx, "ws-1"); err != nil || len(roles) != 2 || roles[0] != "p-1" {
		t.Fatalf("RolePersons = (%v,%v)", roles, err)
	}
	if ok, err := client.HasWorkspaceOfKind(ctx, "acme.kind"); err != nil || !ok {
		t.Fatalf("HasWorkspaceOfKind = (%v,%v)", ok, err)
	}
	if pi, err := client.PiWorkspace(ctx); err != nil || pi != "ws-pi" {
		t.Fatalf("PiWorkspace = (%q,%v)", pi, err)
	}
	if on, err := client.OnPath(ctx, "ws-1", "person:p-1"); err != nil || !on {
		t.Fatalf("OnPath = (%v,%v)", on, err)
	}
	if rows, err := client.ThingsListRows(ctx, "ws-1", "acme.kind", "here"); err != nil || len(rows) != 1 || rows[0]["thing"] != "thing-1" {
		t.Fatalf("ThingsListRows = (%v,%v)", rows, err)
	}

	named, err := client.PeopleNamed(ctx, "p-1")
	if err != nil || named == nil || named.Name != "Ada" {
		t.Fatalf("PeopleNamed = (%v,%v)", named, err)
	}
	if got := seen[len(seen)-1]; got.hook != PeopleContractName || got.method != "named" || got.args.Value("person") != "p-1" || len(got.params.Keys()) != 0 {
		t.Fatalf("PeopleNamed wire: %+v", got)
	}
	if named, err = client.PeopleNamed(ctx, "missing"); err != nil || named != nil {
		t.Fatalf("PeopleNamed(missing) = (%v,%v)", named, err)
	}
	if owner, err := client.PeopleOwner(ctx); err != nil || owner.Person != "owner-1" || owner.Name != "Owner" {
		t.Fatalf("PeopleOwner = (%v,%v)", owner, err)
	}
	if id, err := client.PeopleCreate(ctx, "New", delta.JsonObjectOf("kind", "plugin", "plugin", "acme.a")); err != nil || id != "p-new" {
		t.Fatalf("PeopleCreate = (%q,%v)", id, err)
	}
	if err := client.PeopleSetSourceGroups(ctx, "acme.a", "team", "p-1", []string{"Editors"}); err != nil {
		t.Fatalf("PeopleSetSourceGroups: %v", err)
	}

	issued, err := client.SignInsIssue(ctx, "p-1", "Ada", "test", "sub-1", "browser", "browser")
	if err != nil || issued.SignIn != "si-1" || issued.Token != "si-1.secret" {
		t.Fatalf("SignInsIssue = (%v,%v)", issued, err)
	}
	principal, err := client.SignInsVerify(ctx, "si-1.secret")
	if err != nil || principal == nil || principal.Person != "p-1" || principal.SignIn != "si-1" {
		t.Fatalf("SignInsVerify = (%v,%v)", principal, err)
	}
	if principal, err = client.SignInsVerify(ctx, "wrong"); err != nil || principal != nil {
		t.Fatalf("SignInsVerify(wrong) = (%v,%v)", principal, err)
	}
	if ended, err := client.SignInsRevoke(ctx, "p-1", "si-1"); err != nil || !ended {
		t.Fatalf("SignInsRevoke = (%v,%v)", ended, err)
	}
	if err := client.SignInsRevokeOf(ctx, []string{"p-1"}); err != nil {
		t.Fatalf("SignInsRevokeOf: %v", err)
	}
	if url, err := client.SignInsURLToken(ctx, "si-1", "/attach"); err != nil || url != "/attach?t=1" {
		t.Fatalf("SignInsURLToken = (%q,%v)", url, err)
	}
	rows, err := client.SignInsRowsOfProvider(ctx, "test")
	if err != nil || len(rows) != 1 || rows[0].SignIn != "si-1" || rows[0].Principal.Person != "p-1" || rows[0].LastUsedAt != 200 {
		t.Fatalf("SignInsRowsOfProvider = (%v,%v)", rows, err)
	}
	if got := seen[len(seen)-1]; got.hook != SignInsContractName || got.method != "rows.ofProvider" || got.args.Value("provider") != "test" {
		t.Fatalf("SignIns rows wire: %+v", got)
	}
	if rows, err = client.SignInsRowsOfPersonByLastUse(ctx, "p-1"); err != nil || len(rows) != 1 {
		t.Fatalf("SignInsRowsOfPersonByLastUse = (%v,%v)", rows, err)
	}
	if rows, err = client.SignInsRowsOfIdentity(ctx, "test", "sub-1"); err != nil || len(rows) != 1 {
		t.Fatalf("SignInsRowsOfIdentity = (%v,%v)", rows, err)
	}
	if rows, err = client.SignInsAllRows(ctx); err != nil || len(rows) != 1 {
		t.Fatalf("SignInsAllRows = (%v,%v)", rows, err)
	}
	people, err := client.SignInsPeople(ctx)
	if err != nil || len(people) != 1 || people[0].Person != "p-1" || people[0].Count != 2 || people[0].LastUsedAt != 200 {
		t.Fatalf("SignInsPeople = (%v,%v)", people, err)
	}

	// Errors propagate as Chord errors.
	_, err = client.CallHook(ctx, "pi.fail", "get", nil, nil)
	var ce *data.ChordError
	if !errors.As(err, &ce) || ce.Code != data.CodeForbidden || !strings.Contains(ce.Message, "denied") {
		t.Fatalf("error propagation: %v", err)
	}
}
