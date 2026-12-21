package environments

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

func TestPluginIdentity(t *testing.T) {
	if PluginName != "pi.environments" {
		t.Fatalf("PluginName = %q, want pi.environments", PluginName)
	}
	if got := PluginID("machine"); got != "pi.environments.machine" {
		t.Fatalf("PluginID(machine) = %q, want pi.environments.machine", got)
	}
	if string(PluginNamespace.Name) != PluginName {
		t.Fatalf("PluginNamespace.Name = %q, want %q", PluginNamespace.Name, PluginName)
	}
}

type tickSummary struct {
	name  string
	label string
	aud   things.TickFor
	gives []string
}

func summarizeKindTicks(t *testing.T, kind *things.ThingKind) []tickSummary {
	t.Helper()
	raw, err := contracts.TicksOf(kind.Contract)
	if err != nil {
		t.Fatalf("TicksOf(%s): %v", kind.Name, err)
	}
	out := make([]tickSummary, 0, len(raw))
	for _, tk := range raw {
		labelKey := ""
		if tk.Label != nil {
			labelKey = tk.Label.Key
		}
		gives := slices.Clone(tk.Gives)
		slices.Sort(gives)
		out = append(out, tickSummary{
			name:  tk.Name,
			label: labelKey,
			aud:   kind.Info.For[tk.Name],
			gives: gives,
		})
	}
	return out
}

func TestMachineInterfaceAndThisDevice(t *testing.T) {
	if MachineV1.Name != "pi.environments.machine" {
		t.Fatalf("MachineV1.Name = %q, want pi.environments.machine", MachineV1.Name)
	}

	gotTicks := summarizeKindTicks(t, ThisDevice)
	wantTicks := []tickSummary{
		{name: "read", label: "tickRead", aud: things.TickForPeople, gives: nil},
		{name: "use", label: "tickUse", aud: things.TickForPeople, gives: []string{"read"}},
		{name: "work", label: "tickWork", aud: things.TickForAgents, gives: nil},
	}
	if len(gotTicks) != len(wantTicks) {
		t.Fatalf("ThisDevice ticks = %+v, want %+v", gotTicks, wantTicks)
	}
	for i := range wantTicks {
		if gotTicks[i].name != wantTicks[i].name ||
			gotTicks[i].label != wantTicks[i].label ||
			gotTicks[i].aud != wantTicks[i].aud ||
			!slices.Equal(gotTicks[i].gives, wantTicks[i].gives) {
			t.Errorf("tick[%d] = %+v, want %+v", i, gotTicks[i], wantTicks[i])
		}
	}

	members, err := contracts.MemberNamesOf(ThisDevice.Contract)
	if err != nil {
		t.Fatalf("MemberNamesOf(ThisDevice): %v", err)
	}
	stateNames := slices.Clone(members.State)
	slices.Sort(stateNames)
	if !slices.Equal(stateNames, []string{"name", "status"}) {
		t.Fatalf("ThisDevice state members = %v, want [name status]", stateNames)
	}
	if len(members.Methods) != 0 {
		t.Fatalf("ThisDevice methods = %v, want empty", members.Methods)
	}

	// Rung thresholds (ERNDL-1534).
	wantRungs := map[string]TickRung{
		"read": {People: "viewer", Agents: "viewer"},
		"use":  {People: "participant", Agents: "participant"},
		"work": {People: "viewer", Agents: "viewer"},
	}
	if !reflect.DeepEqual(MachineV1TickRungs, wantRungs) {
		t.Fatalf("MachineV1TickRungs = %+v, want %+v", MachineV1TickRungs, wantRungs)
	}

	// ThisDevice metadata: implements MachineV1, plugin-only maker, seeded in Pi.
	if ThisDevice.Info.Interface != MachineV1 {
		t.Fatal("ThisDevice.Info.Interface != MachineV1")
	}
	if ThisDevice.Info.Makers != things.MakersPlugin {
		t.Fatalf("ThisDevice.Info.Makers = %q, want %q", ThisDevice.Info.Makers, things.MakersPlugin)
	}
	if ThisDevice.Info.One == nil || ThisDevice.Info.One.Name != "This device" {
		t.Fatalf("ThisDevice.Info.One = %+v, want Name='This device'", ThisDevice.Info.One)
	}

	// Another plugin's machine kind adds its own ticks beside the interface's.
	emptyObj := contracts.Obj()
	editLabel := &contracts.MessageData{Namespace: "test.box", Key: "edit", Params: []any{}}
	testBox, err := things.DefineThing("test.box", things.ThingDeclaration{
		Implements: MachineV1,
		Version:    1,
		State: map[string]contracts.Schema{
			"label": contracts.Str(),
		},
		Input: &emptyObj,
		Ticks: map[string]things.TickDeclaration{
			"edit": {Label: editLabel, For: things.TickForPeople, Gives: []string{"label"}},
		},
	})
	if err != nil {
		t.Fatalf("DefineThing(test.box): %v", err)
	}
	boxTicks := summarizeKindTicks(t, testBox)
	wantBox := []tickSummary{
		{name: "edit", label: "edit", aud: things.TickForPeople, gives: []string{"label"}},
		{name: "read", label: "tickRead", aud: things.TickForPeople, gives: nil},
		{name: "use", label: "tickUse", aud: things.TickForPeople, gives: []string{"read"}},
		{name: "work", label: "tickWork", aud: things.TickForAgents, gives: nil},
	}
	if len(boxTicks) != len(wantBox) {
		t.Fatalf("test.box ticks = %+v, want %+v", boxTicks, wantBox)
	}
	for i := range wantBox {
		if boxTicks[i].name != wantBox[i].name ||
			boxTicks[i].label != wantBox[i].label ||
			boxTicks[i].aud != wantBox[i].aud ||
			!slices.Equal(boxTicks[i].gives, wantBox[i].gives) {
			t.Errorf("box tick[%d] = %+v, want %+v", i, boxTicks[i], wantBox[i])
		}
	}
}

func TestMachinesAndKeeperVersionsAndFingerprints(t *testing.T) {
	if Machines.Name != "pi.environments.machines" || Machines.Version != 3 {
		t.Fatalf("Machines = (%q, v%d), want (pi.environments.machines, v3)", Machines.Name, Machines.Version)
	}
	if Machines.Fingerprint != "c684f2b4b414b031" {
		t.Fatalf("Machines.Fingerprint = %q, want c684f2b4b414b031", Machines.Fingerprint)
	}
	if MachineKeeper.Name != "pi.environments.keeper" || MachineKeeper.Version != 3 {
		t.Fatalf("MachineKeeper = (%q, v%d), want (pi.environments.keeper, v3)", MachineKeeper.Name, MachineKeeper.Version)
	}
	if MachineKeeper.Fingerprint != "3fddf8e80f2d552b" {
		t.Fatalf("MachineKeeper.Fingerprint = %q, want 3fddf8e80f2d552b", MachineKeeper.Fingerprint)
	}
}

func TestMachineRule(t *testing.T) {
	leo := things.PersonCaller("leo")
	agent := things.AgentCaller("s1")
	server := things.ServerCaller()
	m1 := MachineId("m1")

	if MachineTick(leo) != "use" || MachineTick(agent) != "work" || MachineTick(server) != "" {
		t.Fatalf("MachineTick = (%q, %q, %q), want (use, work, '')",
			MachineTick(leo), MachineTick(agent), MachineTick(server))
	}

	// Person needs Use.
	if !MachineAvailable(leo, &MachineAnswer{Ticks: []string{"use"}}) {
		t.Error("person with use should be available")
	}
	if !MachineAvailable(leo, &MachineAnswer{Ticks: []string{"edit", "use"}}) {
		t.Error("person with edit+use should be available")
	}
	if MachineAvailable(leo, &MachineAnswer{Ticks: []string{"edit"}}) {
		t.Error("person with only edit should NOT be available")
	}
	if MachineAvailable(leo, nil) {
		t.Error("person with nil answer should NOT be available")
	}

	// Agent needs Work.
	if !MachineAvailable(agent, &MachineAnswer{Ticks: []string{"work"}}) {
		t.Error("agent with work should be available")
	}
	if MachineAvailable(agent, &MachineAnswer{Ticks: []string{"use"}}) {
		t.Error("agent with only use should NOT be available")
	}
	if MachineAvailable(agent, nil) {
		t.Error("agent with nil answer should NOT be available")
	}

	// Server always may.
	if !MachineAvailable(server, nil) {
		t.Error("server with nil answer should always be available")
	}

	// CheckMachine passes allowed callers and refuses with exact message key.
	if err := CheckMachine(m1, leo, &MachineAnswer{Ticks: []string{"use"}}); err != nil {
		t.Fatalf("CheckMachine allowed person: %v", err)
	}
	if err := CheckMachine(m1, server, nil); err != nil {
		t.Fatalf("CheckMachine server: %v", err)
	}

	assertRefused := func(caller things.Caller, ans *MachineAnswer, wantKey string) {
		t.Helper()
		err := CheckMachine(m1, caller, ans)
		if err == nil {
			t.Fatalf("expected forbidden error with key %q, got nil", wantKey)
		}
		var ce *data.ChordError
		if !errors.As(err, &ce) {
			t.Fatalf("expected *data.ChordError, got %T (%v)", err, err)
		}
		if ce.Code != data.CodeForbidden {
			t.Fatalf("ChordError.Code = %q, want %q", ce.Code, data.CodeForbidden)
		}
		detailsObj, _ := ce.Details.(*delta.JsonObject)
		if detailsObj == nil {
			t.Fatalf("expected *delta.JsonObject in Details, got %#v", ce.Details)
		}
		msgObj, ok := detailsObj.Value("message").(*delta.JsonObject)
		if !ok || msgObj == nil {
			t.Fatalf("expected message object in Details, got %#v", ce.Details)
		}
		if key, _ := msgObj.Value("key").(string); key != wantKey {
			t.Fatalf("message key = %q, want %q", key, wantKey)
		}
		if ns, _ := msgObj.Value("namespace").(string); ns != PluginName {
			t.Fatalf("message namespace = %q, want %q", ns, PluginName)
		}
	}

	assertRefused(leo, nil, "notHere")
	assertRefused(leo, &MachineAnswer{Ticks: []string{"edit"}}, "noUse")
	assertRefused(agent, &MachineAnswer{Ticks: []string{"use"}}, "noWork")
	assertRefused(agent, nil, "notHere")
}

func TestRegistryVersionsIsolation(t *testing.T) {
	ctx := context.Background()

	t.Run("v1 MachineHosts contributor is refused and excluded from v2", func(t *testing.T) {
		var reported []host.HostError
		h, err := host.CreateHost(host.HostOptions{
			OnError: func(e host.HostError) { reported = append(reported, e) },
		})
		if err != nil {
			t.Fatalf("CreateHost: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		oldHosts, err := registries.DefineRegistry[any, any](PluginID("hosts"), registries.DefineRegistryOptions{Version: 1})
		if err != nil {
			t.Fatalf("DefineRegistry v1: %v", err)
		}

		kind := base.KindName("test.old-box")
		oldFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(oldHosts, map[string]any{"kind": string(kind)})
		})
		hostsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return ServeHosts(fh)
		})

		if _, err := h.Load([]host.HostFacet{
			{Name: PluginName, Facet: hostsFacet},
			{Name: "test-old-box", Facet: oldFacet},
		}, ctx); err != nil {
			t.Fatalf("Load: %v", err)
		}

		reg, err := h.Registry(ctx, base.EraseRegistry(MachineHosts), host.GetOptions{})
		if err != nil {
			t.Fatalf("Registry(MachineHosts): %v", err)
		}
		m := asConnectorsMap(reg.Value())
		if m[kind] != nil {
			t.Fatalf("expected no v1 connector in v2 MachineHosts, got %+v", m[kind])
		}
		foundRefused := false
		for _, e := range reported {
			if e.Kind == host.HostErrorKind(registries.ErrorContributionRefused) {
				foundRefused = true
				break
			}
		}
		if !foundRefused {
			t.Fatalf("expected contribution_refused host error, got %+v", reported)
		}
	})

	t.Run("v2 MachineConnections reader waits on v1 provider without binding", func(t *testing.T) {
		h, err := host.CreateHost(host.HostOptions{})
		if err != nil {
			t.Fatalf("CreateHost: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		oldConns, err := registries.DefineRegistry[any, any](PluginID("connections"), registries.DefineRegistryOptions{Version: 1})
		if err != nil {
			t.Fatalf("DefineRegistry v1: %v", err)
		}
		probeContract, err := contracts.Local("test.keeper-reader.probe", contracts.LocalDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			Members: []contracts.LocalEntry{},
		})
		if err != nil {
			t.Fatalf("contracts.Local: %v", err)
		}

		oldProvider := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return fh.Serve(oldConns, registries.RegistryProvider[any, any]{
				Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
					return NoKeeper, nil
				},
			}, host.ServeOptions{})
		})
		readerFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return fh.Serve(probeContract, func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
				self.Registry(base.EraseRegistry(MachineConnections))
				return contracts.MembersImplementation{}, nil
			}, host.ServeOptions{})
		})

		if _, err := h.Load([]host.HostFacet{
			{Name: PluginName, Facet: oldProvider},
			{Name: "test-keeper-reader", Facet: readerFacet},
		}, ctx); err != nil {
			t.Fatalf("Load: %v", err)
		}

		waitCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		readyTimeout := 50 * time.Millisecond
		_, err = h.Registry(waitCtx, base.EraseRegistry(MachineConnections), host.GetOptions{
			ReadyTimeout: &readyTimeout,
		})
		if err == nil {
			t.Fatal("expected v2 MachineConnections reader not to bind to v1 provider")
		}
	})
}

func TestSortMachinesByName(t *testing.T) {
	if got := SortMachinesByName(nil); got != nil {
		t.Fatalf("SortMachinesByName(nil) = %v, want nil", got)
	}
	if got := SortMachinesByName([]MachineRow{}); len(got) != 0 {
		t.Fatalf("SortMachinesByName([]) = %v, want empty", got)
	}

	input := []MachineRow{
		{Machine: "m5", Name: "zulu box", Usable: true, AgentsWork: true, Status: MachineStatusReady},
		{Machine: "m4", Name: "This device", Usable: true, AgentsWork: true, Status: MachineStatusReady},
		{Machine: "m3", Name: "mango box", Usable: true, AgentsWork: false, Status: MachineStatusUnavailable},
		{Machine: "m2", Name: "Ärger box", Usable: true, AgentsWork: true, Status: MachineStatusReady},
		{Machine: "m1", Name: "Alpha box", Usable: false, AgentsWork: false, Status: MachineStatusReady},
	}
	origFirst := input[0].Machine
	sorted := SortMachinesByName(input)
	if input[0].Machine != origFirst {
		t.Fatal("SortMachinesByName mutated input slice")
	}

	gotNames := make([]string, len(sorted))
	for i, r := range sorted {
		gotNames[i] = r.Name
	}
	wantNames := []string{"Alpha box", "Ärger box", "mango box", "This device", "zulu box"}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("sorted names = %v, want %v", gotNames, wantNames)
	}

	// Ties in folded name are broken by machine id.
	ties := SortMachinesByName([]MachineRow{
		{Machine: "m-b", Name: "Box"},
		{Machine: "m-a", Name: "box"},
	})
	if ties[0].Machine != "m-a" || ties[1].Machine != "m-b" {
		t.Fatalf("tie order = [%s, %s], want [m-a, m-b]", ties[0].Machine, ties[1].Machine)
	}
}

func TestMachineSettingsPartsAndExtras(t *testing.T) {
	var conflicts []registries.RegistryConflict
	ctx := registries.ComposeContext{
		Report: func(c registries.RegistryConflict) { conflicts = append(conflicts, c) },
	}

	table := registries.RegistryTable[MachineSettingsPart]{
		{Plugin: "pi.terminals", Value: MachineSettingsPart{Part: "pi.terminals.kept", Settings: "term-comp"}},
		{Plugin: "pi.ssh", Value: MachineSettingsPart{Part: "pi.ssh.keys", Settings: "ssh-comp"}},
		{Plugin: "pi.duplicate", Value: MachineSettingsPart{Part: "pi.terminals.kept", Settings: "dup-comp"}},
	}

	parts, err := ComposeMachineSettingsParts(table, ctx)
	if err != nil {
		t.Fatalf("ComposeMachineSettingsParts: %v", err)
	}
	if len(parts) != 2 {
		t.Fatalf("len(parts) = %d, want 2", len(parts))
	}
	if parts[0].Part != "pi.terminals.kept" || parts[0].Settings != "term-comp" {
		t.Fatalf("parts[0] = %+v, want pi.terminals.kept / term-comp", parts[0])
	}
	if parts[1].Part != "pi.ssh.keys" || parts[1].Settings != "ssh-comp" {
		t.Fatalf("parts[1] = %+v, want pi.ssh.keys / ssh-comp", parts[1])
	}
	if len(conflicts) != 1 {
		t.Fatalf("len(conflicts) = %d, want 1", len(conflicts))
	}
	if conflicts[0].Message != `machine settings part "pi.terminals.kept" is contributed twice` {
		t.Fatalf("conflict message = %q", conflicts[0].Message)
	}
	if !slices.Equal(conflicts[0].Plugins, []string{"pi.terminals", "pi.duplicate"}) {
		t.Fatalf("conflict plugins = %v, want [pi.terminals pi.duplicate]", conflicts[0].Plugins)
	}

	props := MachineSettingsPartProps{
		Workspace: base.WorkspaceId("ws-1"),
		Machine:   MachineId("m-1"),
		ReadOnly:  true,
	}
	extras := MachineSettingsExtras(parts, props)
	if len(extras) != 2 {
		t.Fatalf("len(extras) = %d, want 2", len(extras))
	}
	if extras[0].Part != "pi.terminals.kept" || extras[0].Props != props || extras[0].Settings != "term-comp" {
		t.Fatalf("extras[0] = %+v", extras[0])
	}
	if extras[1].Part != "pi.ssh.keys" || extras[1].Props != props || extras[1].Settings != "ssh-comp" {
		t.Fatalf("extras[1] = %+v", extras[1])
	}
	if empty := MachineSettingsExtras(nil, props); len(empty) != 0 {
		t.Fatalf("MachineSettingsExtras(nil) = %v, want empty", empty)
	}
}
