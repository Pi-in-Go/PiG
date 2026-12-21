package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

func testLabel(key string) *contracts.MessageData {
	m := contracts.MessageData{Namespace: "test", Key: key, Params: []any{}}
	return &m
}

func mustDefineThing(t *testing.T, name string, decl ThingDeclaration) *ThingKind {
	t.Helper()
	k, err := DefineThing(name, decl)
	if err != nil {
		t.Fatalf("DefineThing(%q): %v", name, err)
	}
	return k
}

func mustDefineInterface(t *testing.T, name string, decl InterfaceDeclaration) *ThingInterface {
	t.Helper()
	iface, err := DefineInterface(name, decl)
	if err != nil {
		t.Fatalf("DefineInterface(%q): %v", name, err)
	}
	return iface
}

func assertErrContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("expected error containing %q, got %q", substr, err.Error())
	}
}

// Ports apps/p4/plugins/things/test/kind.test.ts.
func TestKindDeclarationAndEvolution(t *testing.T) {
	board := mustDefineThing(t, "test.board", ThingDeclaration{
		Version: 1,
		State:   map[string]contracts.Schema{"title": contracts.Str()},
		Methods: map[string]*contracts.Method{
			"doRead":  contracts.NewMethod(),
			"doWrite": contracts.NewMethod(),
			"doBash":  contracts.NewMethod(),
		},
		Ticks: map[string]TickDeclaration{
			"read":  {Label: testLabel("read"), Gives: []string{"title", "doRead"}},
			"write": {Label: testLabel("write"), Gives: []string{"doWrite", "read"}},
			"bash":  {Label: testLabel("bash"), For: TickForAgents, Gives: []string{"doBash"}},
			"look":  {Label: testLabel("look"), For: TickForPeople},
		},
		DefaultTicks: DefaultTicks{
			Everyone: []string{"read"},
			Agents:   []string{"read", "bash"},
			Guests:   []string{"read"},
		},
	})

	t.Run("contract members, ticks, labels, and implicit name", func(t *testing.T) {
		if board.Contract.Name != "test.board" || board.Contract.Version != 1 {
			t.Fatalf("got %s v%d", board.Contract.Name, board.Contract.Version)
		}
		data, err := contracts.ContractDataOf(board.Contract)
		if err != nil {
			t.Fatal(err)
		}
		stateNames := data.Versions[0].Members.State.Keys()
		slices.Sort(stateNames)
		if !slices.Equal(stateNames, []string{"name", "title"}) {
			t.Fatalf("state names = %v", stateNames)
		}
		if len(board.Info.Ticks) != 4 {
			t.Fatalf("ticks = %v", board.Info.Ticks)
		}
	})

	t.Run("defaults: ticks for all, makers plugin, workspaces many, stacking all", func(t *testing.T) {
		if board.Info.For["read"] != TickForAll || board.Info.For["bash"] != TickForAgents || board.Info.For["look"] != TickForPeople {
			t.Fatalf("for = %v", board.Info.For)
		}
		if board.Info.Makers != MakersPlugin || board.Info.Workspaces != WorkspacesMany || board.Info.Stacking != StackingAll || board.Info.One != nil {
			t.Fatalf("defaults mismatch: %+v", board.Info)
		}
	})

	t.Run("refuses narrower audience, wrong party default, missing label, reserved chars, declared name", func(t *testing.T) {
		_, err := DefineThing("test.x", ThingDeclaration{
			Version: 1,
			Methods: map[string]*contracts.Method{"doIt": contracts.NewMethod()},
			Ticks: map[string]TickDeclaration{
				"run":  {Label: testLabel("run"), Gives: []string{"bash"}},
				"bash": {Label: testLabel("bash"), For: TickForAgents},
			},
		})
		assertErrContains(t, err, `test.x.ticks.run: gives "bash", which is not for all`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version: 1,
			Ticks: map[string]TickDeclaration{
				"see": {Label: testLabel("see"), For: TickForPeople, Gives: []string{"all"}},
				"all": {Label: testLabel("all"), For: TickForAgents},
			},
		})
		assertErrContains(t, err, `gives "all", which is not for people`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version:      1,
			Ticks:        map[string]TickDeclaration{"bash": {Label: testLabel("bash"), For: TickForAgents}},
			DefaultTicks: DefaultTicks{Everyone: []string{"bash"}},
		})
		assertErrContains(t, err, `defaultTicks.everyone: "bash" is no tick for everyone`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version:      1,
			Ticks:        map[string]TickDeclaration{"look": {Label: testLabel("look"), For: TickForPeople}},
			DefaultTicks: DefaultTicks{Agents: []string{"look"}},
		})
		assertErrContains(t, err, `defaultTicks.agents: "look" is no tick for agents`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version:      1,
			Ticks:        map[string]TickDeclaration{"look": {Label: testLabel("look"), For: TickForPeople}},
			DefaultTicks: DefaultTicks{Guests: []string{"nothing"}},
		})
		assertErrContains(t, err, `defaultTicks.guests: "nothing" is no tick for guests`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version: 1,
			Methods: map[string]*contracts.Method{"doIt": contracts.NewMethod()},
			Ticks:   map[string]TickDeclaration{"run": {Gives: []string{"doIt"}}},
		})
		assertErrContains(t, err, "a tick needs a label")

		_, err = DefineThing("test.x", ThingDeclaration{
			Version: 1,
			Ticks:   map[string]TickDeclaration{"@make": {Label: testLabel("make")}},
		})
		assertErrContains(t, err, `may hold no "/" or "@"`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version: 1,
			State:   map[string]contracts.Schema{"name": contracts.Str()},
			Ticks:   map[string]TickDeclaration{"run": {Label: testLabel("run")}},
		})
		assertErrContains(t, err, `"name" is on every reference, not declared`)

		_, err = DefineThing("test.x", ThingDeclaration{
			Version: 1,
			Ticks:   map[string]TickDeclaration{"read": {Label: testLabel("read"), Gives: []string{"name"}}},
		})
		assertErrContains(t, err, `test.x.ticks.read: "name" is on every reference, no tick gives it`)
	})

	t.Run("Kind.Evolve carries data, maps old ticks, keeps name", func(t *testing.T) {
		next, err := board.Evolve(func(e *ThingEditor) *ThingEditor {
			return e.RenameTick("look", "view").AddTick("draw", TickDeclaration{Label: testLabel("draw")})
		}, KindData{
			For:          map[string]TickFor{"draw": TickForPeople},
			DefaultTicks: &DefaultTicks{Everyone: []string{"read", "draw"}},
			Makers:       MakersAnyone,
		})
		if err != nil {
			t.Fatal(err)
		}
		if next.Contract.Version != 2 {
			t.Fatalf("version = %d", next.Contract.Version)
		}
		if next.Info.For["view"] != TickForPeople || next.Info.For["draw"] != TickForPeople || next.Info.For["bash"] != TickForAgents {
			t.Fatalf("for = %v", next.Info.For)
		}
		if next.Info.Makers != MakersAnyone || next.Info.Workspaces != WorkspacesMany {
			t.Fatalf("makers/workspaces = %s/%s", next.Info.Makers, next.Info.Workspaces)
		}
		tm := next.TickMapping(1)
		if !slices.Equal(tm["look"], []string{"view"}) {
			t.Fatalf("tickMapping[look] = %v", tm["look"])
		}

		// Refuses removing name, shadowing name, giving name.
		_, err = board.Evolve(func(e *ThingEditor) *ThingEditor { return e.RemoveState("name") })
		assertErrContains(t, err, `"name" is on every reference: no edit removes it`)

		_, err = board.Evolve(func(e *ThingEditor) *ThingEditor { return e.AddMethod("name", contracts.Obj(), contracts.Obj()) })
		assertErrContains(t, err, "already declared")

		_, err = board.Evolve(func(e *ThingEditor) *ThingEditor {
			return e.AddTick("rename", TickDeclaration{Label: testLabel("rename"), Gives: []string{"name"}})
		})
		assertErrContains(t, err, `"name"`)

		// Refuses not returning the given editor.
		_, err = board.Evolve(func(_ *ThingEditor) *ThingEditor { return NewThingEditor(nil) })
		assertErrContains(t, err, "evolve must return the editor it was given")
	})

	t.Run("Kind implementing an interface and evolving with implements", func(t *testing.T) {
		status := contracts.OneOf("ready", "unavailable")
		deviceV1 := mustDefineInterface(t, "test.device", InterfaceDeclaration{
			Version: 1,
			State:   map[string]contracts.Schema{"status": status},
			Methods: map[string]*contracts.Method{"exec": contracts.NewMethod(contracts.Obj(contracts.Prop("command", contracts.Str())), contracts.Obj(contracts.Prop("output", contracts.Str())))},
			Ticks: map[string]TickDeclaration{
				"use":  {Label: testLabel("use"), For: TickForPeople},
				"work": {Label: testLabel("work"), For: TickForAgents, Gives: []string{"exec"}},
			},
			DefaultTicks: DefaultTicks{Everyone: []string{"use"}, Agents: []string{"work"}},
		})
		deviceV2, err := EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor {
			return e.State("status", contracts.Obj(contracts.Prop("kind", status))).
				AddState("info", contracts.Str()).
				RenameTick("work", "run")
		}, map[int]StepMappings{
			1: {State: map[string]StateDownMapping{"status": {Func: func(v any) (any, error) { return v.(map[string]any)["kind"], nil }}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		deviceV3, err := EvolveInterface(deviceV2, func(e *ThingEditor) *ThingEditor {
			return e.Args("exec", contracts.Obj(contracts.Prop("command", contracts.Str()), contracts.Prop("folder", contracts.Str())))
		}, map[int]StepMappings{
			2: {Methods: map[string]MethodDownMapping{"exec": {Args: func(v any) (any, error) {
				m := v.(map[string]any)
				return map[string]any{"command": m["command"], "folder": "/"}, nil
			}}}},
		})
		if err != nil {
			t.Fatal(err)
		}

		box := mustDefineThing(t, "test.box", ThingDeclaration{
			Implements:   deviceV1,
			Version:      1,
			Makers:       MakersPeople,
			State:        map[string]contracts.Schema{"address": contracts.Str()},
			Methods:      map[string]*contracts.Method{"setAddress": contracts.NewMethod(contracts.Obj(contracts.Prop("address", contracts.Str())))},
			Ticks:        map[string]TickDeclaration{"edit": {Label: testLabel("edit"), For: TickForPeople, Gives: []string{"address", "setAddress", "use"}}},
			DefaultTicks: DefaultTicks{Everyone: []string{"edit"}},
		})

		if !slices.Equal(box.Info.DefaultTicks.Everyone, []string{"use", "edit"}) || !slices.Equal(box.Info.DefaultTicks.Agents, []string{"work"}) {
			t.Fatalf("merged defaults = %+v", box.Info.DefaultTicks)
		}

		// Refuses reusing inherited names.
		_, err = DefineThing("test.x", ThingDeclaration{Implements: deviceV1, Version: 1, State: map[string]contracts.Schema{"status": contracts.Str()}})
		assertErrContains(t, err, `"status" is its interface's, not declared again`)
		_, err = DefineThing("test.x", ThingDeclaration{Implements: deviceV1, Version: 1, Ticks: map[string]TickDeclaration{"use": {Label: testLabel("use")}}})
		assertErrContains(t, err, `"use" is its interface's`)

		// Plain stays plain.
		_, err = DefineThing("test.x", ThingDeclaration{
			Implements: deviceV1,
			Version:    1,
			Ticks:      map[string]TickDeclaration{"see": {Label: testLabel("see"), Gives: []string{"status"}}},
		})
		assertErrContains(t, err, `test.x.ticks.see: gives "status", a plain member of its interface: it stays plain`)

		// Interface tick in kind defaultTicks refused.
		_, err = DefineThing("test.x", ThingDeclaration{
			Implements:   deviceV1,
			Version:      1,
			Ticks:        map[string]TickDeclaration{"edit": {Label: testLabel("edit"), For: TickForPeople}},
			DefaultTicks: DefaultTicks{Everyone: []string{"use"}},
		})
		assertErrContains(t, err, `test.x.defaultTicks: "use" is its interface's tick`)

		// Kind.Evolve refuses touching interface members/ticks.
		_, err = box.Evolve(func(e *ThingEditor) *ThingEditor { return e.State("status", contracts.Str()) })
		assertErrContains(t, err, `test.box: "status" is its interface's: only an implements step changes it (state)`)
		_, err = box.Evolve(func(e *ThingEditor) *ThingEditor { return e.RenameTick("work", "labour") })
		assertErrContains(t, err, `"work" is its interface's`)

		// Kind.Evolve refuses giving a newly added plain interface member.
		_, err = box.Evolve(func(e *ThingEditor) *ThingEditor {
			return e.ChangeTick("edit", TickChangeSpec{HasGives: true, Gives: []string{"address", "setAddress", "info"}})
		}, KindData{Implements: deviceV2})
		assertErrContains(t, err, `test.box.ticks.edit: gives "info", a plain member of its interface: it stays plain`)

		// Step to deviceV2 + kind edit in one version.
		box2, err := box.Evolve(func(e *ThingEditor) *ThingEditor { return e.AddState("label", contracts.Str()) }, KindData{Implements: deviceV2})
		if err != nil {
			t.Fatal(err)
		}
		if box2.Contract.Version != 2 || box2.Info.For["run"] != TickForAgents {
			t.Fatalf("box2 = v%d for=%v", box2.Contract.Version, box2.Info.For)
		}
		if !slices.Equal(box2.Info.DefaultTicks.Agents, []string{"run"}) {
			t.Fatalf("box2 agents defaults = %v", box2.Info.DefaultTicks.Agents)
		}

		// Skipping versions (v1 -> v3 in one kind version).
		boxSkip, err := box.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: deviceV3})
		if err != nil {
			t.Fatal(err)
		}
		if boxSkip.Contract.Version != 2 || boxSkip.Info.Versions[1].Implements.Version != 3 {
			t.Fatalf("boxSkip = v%d impl=v%d", boxSkip.Contract.Version, boxSkip.Info.Versions[1].Implements.Version)
		}

		// Refuses another interface, downgrade, or adopting interface on plain kind.
		other := mustDefineInterface(t, "test.other", InterfaceDeclaration{Version: 1, Ticks: map[string]TickDeclaration{"use": {Label: testLabel("use")}}})
		_, err = box.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: other})
		assertErrContains(t, err, "use a new kind name to implement test.other")
		_, err = box2.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: deviceV1})
		assertErrContains(t, err, "implements test.device v1, not after v2")
		_, err = board.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: deviceV1})
		assertErrContains(t, err, "implements no interface, so evolve has no interface steps to replay")

		// Refuses interface step adding a name held by the kind's own declaration.
		infoKind := mustDefineThing(t, "test.info", ThingDeclaration{
			Implements: deviceV1,
			Version:    1,
			State:      map[string]contracts.Schema{"info": contracts.Str()},
		})
		_, err = infoKind.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: deviceV2})
		assertErrContains(t, err, `test.info: test.device v2 adds "info", a name of its own: rename its own first`)

		// Refuses forked history with differing earlier fingerprint.
		aged := mustDefineInterface(t, "test.aged", InterfaceDeclaration{Version: 1, State: map[string]contracts.Schema{"age": contracts.Num()}})
		kept := mustDefineThing(t, "test.kept", ThingDeclaration{Implements: aged, Version: 1})
		fork := mustDefineInterface(t, "test.aged", InterfaceDeclaration{Version: 1, State: map[string]contracts.Schema{"age": contracts.Str()}})
		fork2, err := EvolveInterface(fork, func(e *ThingEditor) *ThingEditor { return e.AddState("extra", contracts.Num()) }, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = kept.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: fork2})
		assertErrContains(t, err, `test.kept: its version 1 implemented test.aged v1, which test.aged v2's history declares otherwise`)
	})
}

// Ports apps/p4/plugins/things/test/interface.test.ts.
func TestInterfaceDeclarationAndEvolution(t *testing.T) {
	status := contracts.OneOf("ready", "unavailable")
	execArgs := contracts.Obj(contracts.Prop("command", contracts.Str()))
	execRes := contracts.Obj(contracts.Prop("output", contracts.Str()))

	deviceV1 := mustDefineInterface(t, "test.device", InterfaceDeclaration{
		Version: 1,
		State:   map[string]contracts.Schema{"status": status},
		Methods: map[string]*contracts.Method{"exec": contracts.NewMethod(execArgs, execRes)},
		Ticks: map[string]TickDeclaration{
			"use":  {Label: testLabel("use"), For: TickForPeople},
			"work": {Label: testLabel("work"), For: TickForAgents, Gives: []string{"exec"}},
		},
		DefaultTicks: DefaultTicks{Everyone: []string{"use"}, Agents: []string{"work"}},
	})

	t.Run("identity matches across copies, differs on tick audience, ignores labels", func(t *testing.T) {
		declare := func(workFor TickFor, workLabel string) *ThingInterface {
			return mustDefineInterface(t, "test.device", InterfaceDeclaration{
				Version: 1,
				State:   map[string]contracts.Schema{"status": status},
				Methods: map[string]*contracts.Method{"exec": contracts.NewMethod(execArgs, execRes)},
				Ticks: map[string]TickDeclaration{
					"use":  {Label: testLabel("use"), For: TickForPeople},
					"work": {Label: testLabel(workLabel), For: workFor, Gives: []string{"exec"}},
				},
			})
		}
		if !SameIdentity(declare(TickForAgents, "work").Identity, deviceV1.Identity) {
			t.Fatal("identical declaration copies should share identity")
		}
		if !SameIdentity(declare(TickForAgents, "run").Identity, deviceV1.Identity) {
			t.Fatal("label change should not change identity")
		}
		other := declare(TickForAll, "work")
		if other.Contract.Fingerprint != deviceV1.Contract.Fingerprint {
			t.Fatal("wire shape should match")
		}
		if SameIdentity(other.Identity, deviceV1.Identity) {
			t.Fatal("different tick audience should produce different identity")
		}
	})

	t.Run("step mappings validation", func(t *testing.T) {
		_, err := EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.State("status", contracts.Str()) }, map[int]StepMappings{1: {}})
		assertErrContains(t, err, "test.device v2 mappings[1].state.status: missing mapping")

		_, err = EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.AddState("info", contracts.Str()) }, map[int]StepMappings{
			1: {State: map[string]StateDownMapping{"info": {Func: func(any) (any, error) { return "", nil }}}},
		})
		assertErrContains(t, err, "state.info: unnecessary mapping")

		_, err = EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.RemoveState("status") }, map[int]StepMappings{
			1: {State: map[string]StateDownMapping{"status": {}}},
		})
		assertErrContains(t, err, `state.status: expected a function or "refuse"`)

		_, err = EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e }, map[int]StepMappings{
			1: {UnknownSections: []string{"cows"}},
		})
		assertErrContains(t, err, "cows: unknown section")

		_, err = EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.AddState("info", contracts.Str()) }, map[int]StepMappings{7: {}})
		assertErrContains(t, err, "test.device v2 mappings[7]: maps only the version before")

		// Removed method may be omitted (left to each kind) or refused.
		rem, err := EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.RemoveMethod("exec") }, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(rem.Data.Methods) != 0 || len(rem.Data.Ticks["work"].Gives) != 0 {
			t.Fatalf("removed method should disappear from methods and tick gives")
		}

		// Name cannot be edited.
		_, err = EvolveInterface(deviceV1, func(e *ThingEditor) *ThingEditor { return e.RemoveState("name") }, nil)
		assertErrContains(t, err, `"name" is on every reference`)
	})

	t.Run("ImplementedName and Contradicts", func(t *testing.T) {
		owners := OwnerHistories{"test.device": {deviceV1.Identity}}
		if got := ImplementedName(deviceV1, owners); got != "test.device" {
			t.Fatalf("got %q", got)
		}
		tampered := OwnerHistories{"test.device": {{Name: "test.device", Version: 1, Fingerprint: "different"}}}
		if got := ImplementedName(deviceV1, tampered); got != NoKind {
			t.Fatalf("expected NoKind for contradicting owner, got %q", got)
		}
	})
}

// Ports apps/p4/plugins/things/test/interface-accepts.test.ts.
func TestInterfaceAcceptsComposition(t *testing.T) {
	args1 := contracts.Obj(contracts.Prop("command", contracts.Str()))
	args2 := contracts.Obj(contracts.Prop("command", contracts.Str()), contracts.Prop("folder", contracts.Str()))
	args3 := contracts.Obj(contracts.Prop("command", contracts.Str()), contracts.Prop("folder", contracts.Str()), contracts.Prop("env", contracts.Str()))
	res1 := contracts.Obj(contracts.Prop("output", contracts.Str()))
	res2 := contracts.Obj(contracts.Prop("output", contracts.Str()), contracts.Prop("code", contracts.Int()))

	v1 := mustDefineInterface(t, "test.device", InterfaceDeclaration{
		Version: 1,
		State:   map[string]contracts.Schema{"status": contracts.OneOf("ready", "unavailable"), "note": contracts.Str()},
		Methods: map[string]*contracts.Method{"exec": contracts.NewMethod(args1, res1), "reset": contracts.NewMethod()},
		Events:  map[string]contracts.Schema{"ping": contracts.Obj(contracts.Prop("at", contracts.Int()))},
		Ticks:   map[string]TickDeclaration{"use": {Label: testLabel("use"), For: TickForPeople}},
	})
	v2, err := EvolveInterface(v1, func(e *ThingEditor) *ThingEditor {
		return e.State("status", contracts.Obj(contracts.Prop("kind", contracts.OneOf("ready", "unavailable")))).
			Method("exec", args2, res2).
			RemoveState("note").
			RemoveMethod("reset")
	}, map[int]StepMappings{
		1: {
			State: map[string]StateDownMapping{
				"status": {Func: func(v any) (any, error) { return v.(map[string]any)["kind"], nil }},
				"note": {Func: func(v any) (any, error) {
					st := v.(map[string]any)
					if s, ok := st["status"].(map[string]any); ok {
						return "was " + s["kind"].(string), nil
					}
					return "was ?", nil
				}},
			},
			Methods: map[string]MethodDownMapping{
				"exec": {
					Args: func(v any) (any, error) {
						m := v.(map[string]any)
						return map[string]any{"command": m["command"], "folder": "/"}, nil
					},
					Result: func(v any) (any, error) {
						m := v.(map[string]any)
						return map[string]any{"output": m["output"].(string) + " (0)"}, nil
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	v3, err := EvolveInterface(v2, func(e *ThingEditor) *ThingEditor {
		return e.Args("exec", args3).AddState("note", contracts.Int()).Event("ping", contracts.Obj(contracts.Prop("at", contracts.Int()), contracts.Prop("by", contracts.Str())))
	}, map[int]StepMappings{
		2: {
			Methods: map[string]MethodDownMapping{
				"exec": {Args: func(v any) (any, error) {
					m := v.(map[string]any)
					env := "dev"
					if m["folder"] == "/" {
						env = "root"
					}
					return map[string]any{"command": m["command"], "folder": m["folder"], "env": env}, nil
				}},
			},
			Events: map[string]EventDownMapping{
				"ping": {Func: func(v any) (any, error) { return map[string]any{"at": v.(map[string]any)["at"]}, nil }},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	box1 := mustDefineThing(t, "test.box", ThingDeclaration{Implements: v1, Version: 1, State: map[string]contracts.Schema{"address": contracts.Str()}})
	box2, _ := box1.Evolve(func(e *ThingEditor) *ThingEditor { return e.AddState("label", contracts.Str()) })
	box3, _ := box2.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: v2})
	box4, _ := box3.Evolve(func(e *ThingEditor) *ThingEditor {
		return e.State("address", contracts.Obj(contracts.Prop("host", contracts.Str())))
	})
	box5, _ := box4.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Implements: v3})

	addrMap := StateDownMapping{Func: func(v any) (any, error) { return v.(map[string]any)["host"], nil }}
	noteKept := StateDownMapping{Func: func(any) (any, error) { return "kept", nil }}

	ka, err := ComposeKindAccepts(&box5.Info, OwnAccepts{
		1: {State: map[string]StateDownMapping{"address": addrMap, "note": noteKept}, Methods: map[string]MethodDownMapping{"reset": {Refuse: true}}},
		2: {State: map[string]StateDownMapping{"address": addrMap, "note": noteKept}, Methods: map[string]MethodDownMapping{"reset": {Refuse: true}}},
		3: {State: map[string]StateDownMapping{"address": addrMap}},
		4: {},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ka.Accepts) != 4 {
		t.Fatalf("expected 4 accepts entries, got %d", len(ka.Accepts))
	}
	// Versions 1 and 2 have refuse on reset -> not bindable; 3, 4, 5 are bindable.
	if len(ka.Bindable) != 3 || ka.Bindable[0].Contract.Version != 3 || ka.Bindable[1].Contract.Version != 4 || ka.Bindable[2].Contract.Version != 5 {
		t.Fatalf("bindable versions mismatch: %d", len(ka.Bindable))
	}

	// Test composed exec args & result on v1.
	gotArgs, err := ka.Accepts[1].Methods["exec"].Args(map[string]any{"command": "ls"})
	if err != nil {
		t.Fatal(err)
	}
	am := gotArgs.(map[string]any)
	if am["command"] != "ls" || am["folder"] != "/" || am["env"] != "root" {
		t.Fatalf("composed args = %v", am)
	}

	// Missing left-to-kind mapping refused.
	_, err = ComposeKindAccepts(&box5.Info, OwnAccepts{
		1: {State: map[string]StateDownMapping{"address": addrMap}, Methods: map[string]MethodDownMapping{"reset": {Refuse: true}}},
	})
	assertErrContains(t, err, "test.box accepts[1].state.note: missing mapping (its interface leaves it to each kind)")

	// Overriding interface-mapped member refused.
	_, err = ComposeKindAccepts(&box5.Info, OwnAccepts{
		1: {State: map[string]StateDownMapping{"address": addrMap, "note": noteKept, "status": noteKept}, Methods: map[string]MethodDownMapping{"reset": {Refuse: true}}},
	})
	assertErrContains(t, err, "test.box accepts[1].state.status: its interface maps it; the kind maps only the rest")

	// Unknown version key refused.
	_, err = ComposeKindAccepts(&box5.Info, OwnAccepts{9: {}})
	assertErrContains(t, err, "test.box accepts[9]: not an older version")

	// Without own mappings, only v4 is auto-served (no kind-only changes or left-to-kind gaps).
	auto, err := ComposeKindAccepts(&box5.Info, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(auto.Accepts) != 1 || auto.Accepts[4].Methods["exec"].Args == nil {
		t.Fatalf("auto accepts = %v", auto.Accepts)
	}
}

// Ports apps/p4/plugins/things/test/summary.test.ts.
func TestSummaryDeclarationAndEvolution(t *testing.T) {
	v1, err := DefineSummary(SummaryDeclaration{
		Version: 1,
		Schema:  contracts.Obj(contracts.Prop("turns", contracts.Int()), contracts.Prop("title", contracts.Opt(contracts.Str()))),
		Fields:  []string{"turns", "title"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v1.Field("turns"); err != nil {
		t.Fatal(err)
	}
	if _, err := v1.Field("missing"); err == nil {
		t.Fatal("expected error for undeclared field")
	}

	_, err = DefineSummary(SummaryDeclaration{Version: 1, Schema: contracts.Int()})
	assertErrContains(t, err, "is an object")

	_, err = DefineSummaryFloat(0, contracts.Obj(), nil, nil)
	assertErrContains(t, err, "version is a safe integer of 1 or more")
	_, err = DefineSummaryFloat(1.5, contracts.Obj(), nil, nil)
	assertErrContains(t, err, "version is a safe integer of 1 or more")
	_, err = DefineSummary(SummaryDeclaration{Version: 2, Schema: contracts.Obj()})
	assertErrContains(t, err, "migrates the one before")

	kind := mustDefineThing(t, "test.summed", ThingDeclaration{
		Version: 1,
		Ticks:   map[string]TickDeclaration{"read": {Label: testLabel("read")}},
		Summary: v1,
	})
	sameShapeNewSchema, err := DefineSummary(SummaryDeclaration{Version: 1, Schema: contracts.Obj(contracts.Prop("turns", contracts.Int()))})
	if err != nil {
		t.Fatal(err)
	}
	_, err = kind.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Summary: sameShapeNewSchema})
	assertErrContains(t, err, "needs a higher version")

	v3, err := DefineSummary(SummaryDeclaration{
		Version: 3,
		Schema:  contracts.Obj(),
		Migrate: func(delta.JsonValue, int) (delta.JsonValue, error) { return delta.NewJsonObject(0), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := kind.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Summary: v3})
	if err != nil {
		t.Fatal(err)
	}
	_, err = next.Evolve(func(e *ThingEditor) *ThingEditor { return e }, KindData{Summary: v1})
	assertErrContains(t, err, "version goes down")
}

// Ports apps/p4/plugins/things/test/collect.test.ts.
func TestCollector(t *testing.T) {
	c := NewCollector()
	if !c.Collect("r", "a") {
		t.Fatal("first collect should return true")
	}
	if c.Collect("r", "b", "c") {
		t.Fatal("second collect should return false")
	}
	if len(c.Entries("r")) != 3 {
		t.Fatalf("entries = %v", c.Entries("r"))
	}

	type entry struct {
		kind string
		n    int
	}
	var conflicts []registries.RegistryConflict
	table := registries.RegistryTable[[]entry]{
		{Plugin: "a", Value: []entry{{kind: "x", n: 1}, {kind: "x", n: 2}, {kind: "y", n: 3}}},
		{Plugin: "b", Value: []entry{{kind: "y", n: 4}, {kind: "z", n: 5}}},
	}
	byKey := CollectedByKey(table, func(e entry) string { return e.kind }, func(rc registries.RegistryConflict) {
		conflicts = append(conflicts, rc)
	})
	if byKey["x"].Value.n != 1 || byKey["y"].Value.n != 3 || byKey["z"].Value.n != 5 {
		t.Fatalf("byKey = %+v", byKey)
	}
	if len(conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %+v", conflicts)
	}

	conflicts = nil
	byPlugin := CollectedByPlugin(table, func(e entry) string { return e.kind }, func(rc registries.RegistryConflict) {
		conflicts = append(conflicts, rc)
	})
	if len(byPlugin["x"]) != 1 || len(byPlugin["y"]) != 2 || len(conflicts) != 1 {
		t.Fatalf("byPlugin = %+v conflicts=%+v", byPlugin, conflicts)
	}
}

// Ports apps/p4/plugins/things/test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	if len(EnglishCatalog) != 64 {
		t.Fatalf("expected 64 message keys, got %d", len(EnglishCatalog))
	}
	for k := range EnglishCatalog {
		msg := Message(k, "a", "b")
		if !contracts.IsMessageData(msg) {
			t.Fatalf("invalid MessageData for key %s", k)
		}
		if RenderMessage(msg) == "" {
			t.Fatalf("empty rendered message for key %s", k)
		}
	}
	// Override catalog replaces English.
	override := map[MessageKey]func(...any) string{
		MsgNotGiven: staticMsg("Kein Zugriff."),
	}
	if got := RenderMessage(Message(MsgNotGiven), override); got != "Kein Zugriff." {
		t.Fatalf("override failed: got %q", got)
	}
}
