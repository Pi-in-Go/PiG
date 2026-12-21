package environments

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
)

type fakeMachineRef struct {
	state   *harness.Writable[harness.RefState]
	granted map[string]bool
	name    string
}

func (f *fakeMachineRef) State() harness.NativeWatchable[harness.RefState] { return f.state }
func (f *fakeMachineRef) Granted() map[string]bool                         { return f.granted }
func (f *fakeMachineRef) Name() string                                     { return f.name }
func (f *fakeMachineRef) Release()                                         {}

// Ports apps/p4/plugins/environments/test/contract.test.ts, contract.server.test.ts, hosts.test.ts, worker.test.ts
func TestEnvironmentsContractsRulesHostsAndWorkerPart(t *testing.T) {
	if MachineV1.Name != "p4.environments.machine" {
		t.Fatalf("MachineV1.Name = %q", MachineV1.Name)
	}
	if ThisDevice.Name != "p4.environments.this-device" || ThisDevice.Info.One == nil || ThisDevice.Info.One.Name != "This device" {
		t.Fatalf("unexpected ThisDevice: %+v", ThisDevice.Info)
	}

	// Machine rule helpers: person needs use, agent needs work, server always allowed.
	person := things.PersonCaller("p1")
	agent := things.AgentCaller("s1")
	server := things.ServerCaller()

	if MachineTick(person) != "use" || MachineTick(agent) != "work" || MachineTick(server) != "" {
		t.Fatalf("unexpected MachineTick values")
	}
	if !MachineAvailable(server, nil) {
		t.Fatal("server must always be allowed")
	}
	if MachineAvailable(person, &MachineAnswer{Ticks: []string{"work"}}) {
		t.Fatal("person without use must be refused")
	}
	if !MachineAvailable(person, &MachineAnswer{Ticks: []string{"use"}}) {
		t.Fatal("person with use must be allowed")
	}
	if err := CheckMachine("m1", person, nil); err == nil || !strings.Contains(err.Error(), "notHere") {
		t.Fatalf("expected notHere error, got %v", err)
	}
	if err := CheckMachine("m1", person, &MachineAnswer{Ticks: []string{}}); err == nil || !strings.Contains(err.Error(), "noUse") {
		t.Fatalf("expected noUse error, got %v", err)
	}
	if err := CheckMachine("m1", agent, &MachineAnswer{Ticks: []string{"use"}}); err == nil || !strings.Contains(err.Error(), "noWork") {
		t.Fatalf("expected noWork error, got %v", err)
	}

	// MachineHosts composition: first-by-plugin-name wins.
	c1 := ThisDeviceHostConnector(func() string { return "/var/lib/p4" })
	c2 := MachineConnector{Kind: base.KindName(ThisDevice.Name)}
	hosts, err := ComposeMachineHosts(registries.RegistryTable[MachineConnector]{
		{Plugin: "a", Value: c1},
		{Plugin: "b", Value: c2},
	}, registries.ComposeContext{})
	if err != nil {
		t.Fatal(err)
	}
	mh, err := hosts[base.KindName(ThisDevice.Name)].Connect(context.Background(), "m1")
	if err != nil || mh == nil || len(mh.Hidden) != 1 || mh.Hidden[0] != "/var/lib/p4" {
		t.Fatalf("unexpected ThisDevice host: (%+v, %v)", mh, err)
	}

	// MachineEnvs composition: duplicate kind reported.
	var conflicts []registries.RegistryConflict
	envs, err := ComposeMachineEnvs(registries.RegistryTable[[]MachineEnvironment]{
		{Plugin: "p1", Value: []MachineEnvironment{ThisDeviceWorkerEnv()}},
		{Plugin: "p2", Value: []MachineEnvironment{ThisDeviceWorkerEnv()}},
	}, registries.ComposeContext{Report: func(c registries.RegistryConflict) { conflicts = append(conflicts, c) }})
	if err != nil || len(envs) != 1 || len(conflicts) != 1 {
		t.Fatalf("ComposeMachineEnvs = (%+v, %v, conflicts=%+v)", envs, err, conflicts)
	}

	// MachinePart: provides env for held machine with live Work tick and renders "machine" prompt section.
	ref := &fakeMachineRef{
		state:   harness.NewWritable(harness.RefState{Kind: harness.RefStateLive}),
		granted: map[string]bool{"work": true},
		name:    "This device",
	}
	ih := MachinePart(func() map[base.KindName]MachineEnvironment { return envs })
	hp := ih.Part([]harness.HeldThing{{
		Thing:      "m1",
		Kind:       base.KindName(ThisDevice.Name),
		Implements: base.KindName(MachineV1.Name),
		Ref:        ref,
		Granted:    map[string]bool{"work": true},
	}}, nil)

	execEnv, err := hp.Env(context.Background(), harness.Location{Machine: "m1", Folder: "/tmp"})
	if err != nil || execEnv == nil || execEnv.Cwd() != "/tmp" {
		t.Fatalf("MachinePart.Env = (%v, %v)", execEnv, err)
	}

	// Prompt section renders "Tools run on This device, in /tmp." for our env, and NoMachineText for nil env.
	rendered, err := hp.Prompt[0].Render(context.Background(), durable.PromptInput{Env: execEnv})
	if err != nil || rendered == nil || *rendered != "Tools run on This device, in /tmp." {
		t.Fatalf("rendered prompt = (%v, %v)", rendered, err)
	}
	noEnv, err := hp.Prompt[0].Render(context.Background(), durable.PromptInput{Env: nil})
	if err != nil || noEnv == nil || *noEnv != NoMachineText {
		t.Fatalf("rendered nil env prompt = (%v, %v)", noEnv, err)
	}

	// Revoking work tick on live ref causes Env to return nil.
	ref.granted = map[string]bool{}
	execEnv2, err := hp.Env(context.Background(), harness.Location{Machine: "m1", Folder: "/tmp"})
	if err != nil || execEnv2 != nil {
		t.Fatalf("expected nil env after work tick revoked, got (%v, %v)", execEnv2, err)
	}

	// AdmitPresent denies nil world.
	if err := AdmitPresent(nil, "w1", person); err == nil {
		t.Fatal("expected forbidden from AdmitPresent(nil)")
	} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeForbidden {
		t.Fatalf("expected forbidden ChordError, got %v", err)
	}
}
