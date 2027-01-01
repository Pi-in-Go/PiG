// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

func TestServerOpsRegistryTokensMatchUpstream(t *testing.T) {
	want := []struct {
		name    string
		version int
		got     struct {
			Name    string
			Version int
		}
	}{
		{ServerCommandsRegistryName, 1, struct {
			Name    string
			Version int
		}{ServerCommands.Name, ServerCommands.Version}},
		{PageHeadScriptsRegistryName, 1, struct {
			Name    string
			Version int
		}{PageHeadScripts.Name, PageHeadScripts.Version}},
		{AuthenticatorsRegistryName, 1, struct {
			Name    string
			Version int
		}{Authenticators.Name, Authenticators.Version}},
		{LinkOpenedRegistryName, 1, struct {
			Name    string
			Version int
		}{LinkOpened.Name, LinkOpened.Version}},
		{PiRelaysRegistryName, 1, struct {
			Name    string
			Version int
		}{PiRelays.Name, PiRelays.Version}},
		{RelayedIdentitiesRegistryName, 1, struct {
			Name    string
			Version int
		}{RelayedIdentities.Name, RelayedIdentities.Version}},
		{EnvironmentsConnectionsRegistryName, 1, struct {
			Name    string
			Version int
		}{EnvironmentsConnections.Name, EnvironmentsConnections.Version}},
	}
	for _, tc := range want {
		if tc.got.Name != tc.name || tc.got.Version != tc.version {
			t.Errorf("registry = %+v, want %s v%d", tc.got, tc.name, tc.version)
		}
	}
}

func TestServerOpsContributionEncodingAndValidation(t *testing.T) {
	cmd := ServerCommandContribution{Name: "stop"}
	obj, err := cmd.JSONValue()
	if err != nil || obj.Value("name") != "stop" {
		t.Fatalf("ServerCommand JSONValue = (%v, %v)", obj, err)
	}
	if _, err := (ServerCommandContribution{Name: "  "}).JSONValue(); err == nil {
		t.Fatal("empty server command name accepted")
	}

	script := PageHeadScriptContribution{Source: "window.__always = true;", When: "always"}
	obj, err = script.JSONValue()
	if err != nil || obj.Value("when") != "always" || obj.Value("source") != "window.__always = true;" {
		t.Fatalf("PageHeadScript JSONValue = (%v, %v)", obj, err)
	}
	if _, err := (PageHeadScriptContribution{Source: "x", When: "sometimes"}).JSONValue(); err == nil {
		t.Fatal("invalid page head script when accepted")
	}

	src, err := (RelayedIdentitySourceContribution{Relay: " radius.relay ", Route: " probe ", Leave: "/leave"}).JSONValue()
	if err != nil {
		t.Fatalf("RelayedIdentitySource JSONValue: %v", err)
	}
	if src.Value("relay") != "radius.relay" || src.Value("route") != "probe" || src.Value("leave") != "/leave" {
		t.Fatalf("relayed source = %v", src)
	}
	if _, err := (RelayedIdentitySourceContribution{Relay: " "}).JSONValue(); err == nil {
		t.Fatal("empty relay accepted")
	}

	// PiLookUp round-trips each shape and rejects notClaimed/malformed answers.
	named := PiLookUp{Kind: PiLookUpPi, Relay: "radius.relay", Pi: map[string]string{"server": "pi-1"}}
	parsed, ok := ParsePiLookUp(named.JSONValue())
	if !ok || parsed.Kind != PiLookUpPi || parsed.Relay != "radius.relay" || parsed.Pi["server"] != "pi-1" {
		t.Fatalf("ParsePiLookUp(pi) = (%+v, %v)", parsed, ok)
	}
	for _, look := range []PiLookUp{
		{Kind: PiLookUpSignedOut, Relay: "radius.relay"},
		{Kind: PiLookUpUnreachable, Relay: "radius.relay"},
	} {
		parsed, ok := ParsePiLookUp(look.JSONValue())
		if !ok || parsed.Kind != look.Kind || parsed.Relay != look.Relay {
			t.Fatalf("ParsePiLookUp(%+v) = (%+v, %v)", look, parsed, ok)
		}
	}
	if _, ok := ParsePiLookUp(PiLookUp{Kind: PiLookUpNotClaimed}.JSONValue()); ok {
		t.Fatal("notClaimed answer accepted as a relay answer")
	}
	if _, ok := ParsePiLookUp(delta.JsonObjectOf("kind", "pi", "relay", "r")); ok {
		t.Fatal("pi answer without pi object accepted")
	}
	if _, ok := ParsePiLookUp(delta.JsonObjectOf("kind", "bogus")); ok {
		t.Fatal("bogus lookup kind accepted")
	}

	// RelayedIdentity validates person-bearing kinds only.
	for _, kind := range []string{"owner", "identity", "admission", "joining"} {
		id := RelayedIdentity{Kind: kind, Provider: "radius", Subject: "sub-1"}
		if !id.Valid() {
			t.Fatalf("%q identity should be valid", kind)
		}
		parsed, ok := ParseRelayedIdentity(id.JSONValue())
		if !ok || parsed != id {
			t.Fatalf("ParseRelayedIdentity(%s) = (%+v, %v)", kind, parsed, ok)
		}
	}
	for _, bad := range []RelayedIdentity{
		{Kind: "server", Provider: "p", Subject: "s"},
		{Kind: "anonymous", Provider: "p", Subject: "s"},
		{Kind: "identity", Provider: "", Subject: "s"},
		{Kind: "identity", Provider: "p", Subject: " "},
	} {
		if bad.Valid() {
			t.Fatalf("invalid identity %+v accepted", bad)
		}
		if _, ok := ParseRelayedIdentity(bad.JSONValue()); ok {
			t.Fatalf("ParseRelayedIdentity accepted %+v", bad)
		}
	}

	// Relayed source descriptors parse from the host's entries answer.
	descs := ParseRelayedIdentitySources([]any{
		delta.JsonObjectOf("plugin", "relayed-probe", "relay", "probe-relay", "route", "probe", "leave", "/leave"),
		delta.JsonObjectOf("plugin", "no-relay"),
		"junk",
	})
	if len(descs) != 1 || descs[0].Plugin != "relayed-probe" || descs[0].Relay != "probe-relay" || descs[0].Route != "probe" || descs[0].Leave != "/leave" {
		t.Fatalf("descriptors = %+v", descs)
	}
}

func TestServerOpsGoPluginContributionsThroughHooksBridge(t *testing.T) {
	ctx := context.Background()
	addr := GoPluginAddress("acme.ops")
	h, err := host.CreateHost(host.HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	report, err := h.Load([]host.HostFacet{
		{Name: "pi.hooks.plugin", Facet: HooksBridgeFacet()},
		{
			Name: "acme.ops",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				if err := self.Contribute(ServerCommands, ServerCommandContribution{
					Name: "ping",
					Run: func(context.Context, delta.JsonValue) (delta.JsonValue, error) {
						return delta.JsonObjectOf("ran", true), nil
					},
				}); err != nil {
					return err
				}
				if err := self.Contribute(PageHeadScripts, PageHeadScriptContribution{Source: "window.__ops = 1;", When: "always"}); err != nil {
					return err
				}
				if err := self.Contribute(Authenticators, AuthenticatorContribution{
					Authenticate: func(context.Context, HTTPRequest) (data.Principal, error) {
						return delta.JsonObjectOf("kind", "person", "person", "p1", "name", "Ada"), nil
					},
				}); err != nil {
					return err
				}
				if err := self.Contribute(LinkOpened, LinkOpenedContribution{
					Opened: func(context.Context, HTTPRequest) (bool, error) { return true, nil },
					Closed: func(context.Context, uint64) error { return nil },
				}); err != nil {
					return err
				}
				if err := self.Contribute(PiRelays, PiRelayContribution{
					LookUp: func(_ context.Context, pi, _ string) (PiLookUp, error) {
						return PiLookUp{Kind: PiLookUpPi, Relay: "test.relay", Pi: map[string]string{"server": pi}}, nil
					},
				}); err != nil {
					return err
				}
				return self.Contribute(RelayedIdentities, RelayedIdentitySourceContribution{
					Relay: "test.relay",
					Route: "test",
					Leave: "/leave",
					IdentityOf: func(context.Context, HTTPRequest) (*RelayedIdentity, error) {
						return &RelayedIdentity{Kind: "owner", Provider: "test.owner", Subject: "owner-1"}, nil
					},
					Joined: func(context.Context, RelayedIdentity) error { return nil },
				})
			}),
		},
	}, ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(report.Failed) > 0 {
		t.Fatalf("Load failed: %+v", report.Failed)
	}
	ref, err := h.Get(ctx, HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "acme.ops"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(pi.hooks.plugin): %v", err)
	}
	defer ref.Release()
	rawEntries, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries value: %v", err)
	}
	entries, ok := rawEntries.(*delta.JsonObject)
	if !ok || entries == nil {
		t.Fatalf("entries = %T, want object", rawEntries)
	}
	hookNames := []string{
		ServerCommandsRegistryName,
		PageHeadScriptsRegistryName,
		AuthenticatorsRegistryName,
		LinkOpenedRegistryName,
		PiRelaysRegistryName,
		RelayedIdentitiesRegistryName,
	}
	contribID := map[string]string{}
	for _, name := range hookNames {
		list, _ := entries.Value(name).([]any)
		if len(list) != 1 {
			t.Fatalf("%s entries = %v, want 1", name, entries.Value(name))
		}
		first, _ := list[0].(*delta.JsonObject)
		id, _ := first.Value("contribId").(string)
		if id == "" {
			t.Fatalf("%s entry has no contribId", name)
		}
		contribID[name] = id
	}
	invoke := func(hook, slot string, args delta.JsonValue) (delta.JsonValue, error) {
		return ref.Call("invoke", delta.JsonObjectOf(
			"hook", hook,
			"plugin", "acme.ops",
			"contribId", contribID[hook],
			"slot", slot,
			"args", args,
		), ctx)
	}

	ran, err := invoke(ServerCommandsRegistryName, "run", delta.JsonObjectOf("x", float64(1)))
	if err != nil {
		t.Fatalf("ServerCommands run: %v", err)
	}
	if obj, _ := ran.(*delta.JsonObject); obj == nil || obj.Value("ran") != true {
		t.Fatalf("ServerCommands result = %v, want ran=true", ran)
	}
	scriptVal, _ := entries.Value(PageHeadScriptsRegistryName).([]any)[0].(*delta.JsonObject).Value("value").(*delta.JsonObject)
	if scriptVal == nil || scriptVal.Value("source") != "window.__ops = 1;" || scriptVal.Value("when") != "always" {
		t.Fatalf("PageHeadScripts value = %v", scriptVal)
	}
	req := delta.JsonObjectOf("method", "GET", "path", "/x")
	authVal, err := invoke(AuthenticatorsRegistryName, "authenticate", req)
	if err != nil {
		t.Fatalf("Authenticators authenticate: %v", err)
	}
	if obj, _ := authVal.(*delta.JsonObject); obj == nil || obj.Value("kind") != "person" || obj.Value("person") != "p1" {
		t.Fatalf("Authenticators result = %v, want person p1", authVal)
	}
	openVal, err := invoke(LinkOpenedRegistryName, "opened", delta.JsonObjectOf("request", req, "link", float64(7)))
	if err != nil {
		t.Fatalf("LinkOpened opened: %v", err)
	}
	if obj, _ := openVal.(*delta.JsonObject); obj == nil || obj.Value("close") != true {
		t.Fatalf("LinkOpened opened result = %v, want close=true", openVal)
	}
	if _, err := invoke(LinkOpenedRegistryName, "closed", delta.JsonObjectOf("link", float64(7))); err != nil {
		t.Fatalf("LinkOpened closed: %v", err)
	}
	lookVal, err := invoke(PiRelaysRegistryName, "lookUp", delta.JsonObjectOf("pi", "pi-1", "route", "/w/a"))
	if err != nil {
		t.Fatalf("PiRelays lookUp: %v", err)
	}
	if obj, _ := lookVal.(*delta.JsonObject); obj == nil || obj.Value("kind") != PiLookUpPi || obj.Value("relay") != "test.relay" {
		t.Fatalf("PiRelays result = %v, want pi/test.relay", lookVal)
	}
	idVal, err := invoke(RelayedIdentitiesRegistryName, "identityOf", req)
	if err != nil {
		t.Fatalf("RelayedIdentities identityOf: %v", err)
	}
	if obj, _ := idVal.(*delta.JsonObject); obj == nil || obj.Value("kind") != "owner" || obj.Value("subject") != "owner-1" {
		t.Fatalf("RelayedIdentities identityOf = %v, want owner/owner-1", idVal)
	}
}
