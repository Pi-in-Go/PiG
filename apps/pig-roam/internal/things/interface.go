package things

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Interfaces declaration, evolution, identity fingerprinting, and edit forwarding/replay.
// Ported from apps/p4/plugins/things/interface.ts.

// InterfaceIdentity is an interface's structural identity: name, version, and fingerprint
// (its contract fingerprint combined with each tick's audience; excludes labels & defaultTicks).
// Ported from apps/p4/plugins/things/interface.ts:57.
type InterfaceIdentity struct {
	Name        string `json:"name"`
	Version     int    `json:"version"`
	Fingerprint string `json:"fingerprint"`
}

// SameIdentity reports whether a and b have identical name, version, and fingerprint
// (apps/p4/plugins/things/interface.ts:710).
func SameIdentity(a, b InterfaceIdentity) bool {
	return a.Name == b.Name && a.Version == b.Version && a.Fingerprint == b.Fingerprint
}

// InterfaceTick is a tick of an interface version as kinds merge it (apps/p4/plugins/things/interface.ts:60).
type InterfaceTick struct {
	Label *contracts.MessageData
	For   TickFor
	Gives []string
}

// InterfaceData is an interface version's declaration data merged by implementing kinds
// (apps/p4/plugins/things/interface.ts:66).
type InterfaceData struct {
	State        map[string]contracts.Schema
	Methods      map[string]*contracts.Method
	Events       map[string]contracts.Schema
	Ticks        map[string]InterfaceTick
	DefaultTicks DefaultTicks
}

// EditName names one of the 16 allowed remote contract edits (apps/p4/plugins/things/interface.ts:81).
type EditName string

const (
	EditState        EditName = "state"
	EditAddState     EditName = "addState"
	EditRemoveState  EditName = "removeState"
	EditArgs         EditName = "args"
	EditResult       EditName = "result"
	EditMethod       EditName = "method"
	EditAddMethod    EditName = "addMethod"
	EditRemoveMethod EditName = "removeMethod"
	EditEvent        EditName = "event"
	EditAddEvent     EditName = "addEvent"
	EditRemoveEvent  EditName = "removeEvent"
	EditAddTick      EditName = "addTick"
	EditRemoveTick   EditName = "removeTick"
	EditRenameTick   EditName = "renameTick"
	EditChangeTick   EditName = "changeTick"
	EditSplitTick    EditName = "splitTick"
)

var nameEdits = map[EditName]bool{
	EditState:       true,
	EditAddState:    true,
	EditRemoveState: true,
}

// EditOp is one recorded edit operation: name and arguments (apps/p4/plugins/things/interface.ts:75).
type EditOp struct {
	Edit EditName
	Args []any
}

// TickChangeSpec is the payload for ChangeTick.
type TickChangeSpec struct {
	Label    *contracts.MessageData
	HasGives bool
	Gives    []string
}

// TickSplitTarget is one target of SplitTick.
type TickSplitTarget struct {
	Name  string
	Label *contracts.MessageData
	Gives []string
}

// StepChanges records what a step changed as "<member>:<side>" strings (apps/p4/plugins/things/interface.ts:126).
type StepChanges map[string]bool

// StateDownMapping maps a changed or removed state member from current to old, or refuses it.
type StateDownMapping struct {
	// Func maps either the changed member's value (for changed state) or the whole state object (for removed state).
	Func   func(current any) (any, error)
	Refuse bool
}

// MethodDownMapping maps a changed or removed method from old to current (apps/p4/plugins/things/interface.ts:107).
type MethodDownMapping struct {
	Args   func(old any) (any, error)
	Result func(current any) (any, error)
	Call   func(args any, ctx any, current any) (any, error)
	Refuse bool
	// UnknownKeys records any extra keys for validation tests.
	UnknownKeys []string
}

// EventDownMapping maps a changed event from current to old, or refuses it.
type EventDownMapping struct {
	Func   func(current any) (any, error)
	Refuse bool
}

// StepMappings holds one step's down-mappings (apps/p4/plugins/things/interface.ts:119).
type StepMappings struct {
	State   map[string]StateDownMapping
	Methods map[string]MethodDownMapping
	Events  map[string]EventDownMapping
	// UnknownSections records any section outside state/methods/events for validation.
	UnknownSections []string
}

// InterfaceStep records the evolution step from an interface's previous version
// (apps/p4/plugins/things/interface.ts:132).
type InterfaceStep struct {
	Previous *ThingInterface
	Ops      []EditOp
	Changes  StepChanges
	Mappings StepMappings
}

// ThingInterface is a declared interface version (apps/p4/plugins/things/interface.ts:143).
type ThingInterface struct {
	Kind        string // always "interface"
	Name        string
	Version     int
	Identity    InterfaceIdentity
	Contract    *contracts.Contract
	Data        InterfaceData
	Step        *InterfaceStep
	TickHistory []TickMappingStep
}

// InterfaceDeclaration is the input to DefineInterface (apps/p4/plugins/things/interface.ts:182).
type InterfaceDeclaration struct {
	Version      int
	State        map[string]contracts.Schema
	Methods      map[string]*contracts.Method
	Events       map[string]contracts.Schema
	Ticks        map[string]TickDeclaration
	DefaultTicks DefaultTicks
}

// InterfaceStepData overrides tick audiences and defaultTicks in EvolveInterface
// (apps/p4/plugins/things/interface.ts:247).
type InterfaceStepData struct {
	For          map[string]TickFor
	DefaultTicks *DefaultTicks
}

// serverHostAddress is the placeholder HostAddress for server-hosted thing/interface contracts.
func serverHostAddress(_ *delta.JsonObject) (contracts.Address, error) {
	return contracts.Address{Kind: "server", Params: delta.NewJsonObject(0), Key: "server"}, nil
}

// buildRemoteContract creates the underlying Chord remote contract for a kind or interface.
func buildRemoteContract(
	name string,
	version int,
	state map[string]contracts.Schema,
	methods map[string]*contracts.Method,
	events map[string]contracts.Schema,
	ticks map[string]TickInfo,
) (*contracts.Contract, error) {
	stateEntries := make([]contracts.RemoteStateEntry, 0, len(state)+1)
	for _, k := range sortedKeys(state) {
		stateEntries = append(stateEntries, contracts.StateEntry(k, state[k]))
	}
	stateEntries = append(stateEntries, contracts.StateEntry("name", contracts.Str()))

	methodEntries := make([]contracts.RemoteMethodEntry, 0, len(methods))
	for _, k := range sortedKeys(methods) {
		methodEntries = append(methodEntries, contracts.Meth(k, methods[k]))
	}

	eventEntries := make([]contracts.RemoteEventEntry, 0, len(events))
	for _, k := range sortedKeys(events) {
		eventEntries = append(eventEntries, contracts.EventEntry(k, events[k]))
	}

	tickEntries := make([]contracts.TickEntry, 0, len(ticks))
	for _, k := range sortedKeys(ticks) {
		t := ticks[k]
		var label *contracts.MessageData
		if t.Label != nil && contracts.IsMessageData(*t.Label) {
			l := *t.Label
			label = &l
		}
		tickEntries = append(tickEntries, contracts.Tick(k, contracts.TickDeclaration{
			Label: label,
			Gives: t.Gives,
		}))
	}

	adm := ThingAdmissionSchema
	return contracts.Remote(name, contracts.RemoteDeclaration{
		Version:     float64(version),
		Params:      ThingParams,
		HostAddress: serverHostAddress,
		Admission:   &adm,
		State:       stateEntries,
		Methods:     methodEntries,
		Events:      eventEntries,
		Ticks:       tickEntries,
	})
}

// validateTickTargets verifies every target in each tick's Gives is an existing member or tick.
func validateTickTargets(
	what string,
	ticks []TickInfo,
	state map[string]contracts.Schema,
	methods map[string]*contracts.Method,
	events map[string]contracts.Schema,
) error {
	tickSet := make(map[string]bool, len(ticks))
	for _, t := range ticks {
		tickSet[t.Name] = true
	}
	for _, t := range ticks {
		for _, g := range t.Gives {
			if g == "name" {
				// Let CheckTicks produce the canonical error message.
				continue
			}
			_, inState := state[g]
			_, inMethod := methods[g]
			_, inEvent := events[g]
			if !inState && !inMethod && !inEvent && !tickSet[g] {
				return fmt.Errorf(`%s.ticks.%s: gives unknown member or tick "%s"`, what, t.Name, g)
			}
		}
	}
	return nil
}

// DefineInterface declares a ThingInterface (apps/p4/plugins/things/interface.ts:207).
func DefineInterface(name string, decl InterfaceDeclaration) (*ThingInterface, error) {
	if _, hasName := decl.State["name"]; hasName {
		return nil, fmt.Errorf(`%s: "name" is on every reference, not declared`, name)
	}
	state := cloneMap(decl.State)
	methods := cloneMap(decl.Methods)
	events := cloneMap(decl.Events)

	tickMap := make(map[string]TickInfo, len(decl.Ticks))
	tickList := make([]TickInfo, 0, len(decl.Ticks))
	ifaceTicks := make(map[string]InterfaceTick, len(decl.Ticks))
	for _, k := range sortedKeys(decl.Ticks) {
		td := decl.Ticks[k]
		aud := td.For
		if aud == "" {
			aud = TickForAll
		}
		ti := TickInfo{Name: k, Label: td.Label, Gives: slices.Clone(td.Gives)}
		tickMap[k] = ti
		tickList = append(tickList, ti)
		ifaceTicks[k] = InterfaceTick{Label: td.Label, For: aud, Gives: slices.Clone(td.Gives)}
	}

	what := fmt.Sprintf("%s v%d", name, decl.Version)
	forOfFn := func(tick string) (TickFor, bool) {
		t, ok := ifaceTicks[tick]
		return t.For, ok
	}
	if err := CheckTicks(what, tickList, forOfFn); err != nil {
		return nil, err
	}
	if err := validateTickTargets(what, tickList, state, methods, events); err != nil {
		return nil, err
	}
	if err := CheckDefaults(what, decl.DefaultTicks, forOfFn); err != nil {
		return nil, err
	}

	contract, err := buildRemoteContract(name, decl.Version, state, methods, events, tickMap)
	if err != nil {
		return nil, err
	}

	data := InterfaceData{
		State:        state,
		Methods:      methods,
		Events:       events,
		Ticks:        ifaceTicks,
		DefaultTicks: decl.DefaultTicks.Clone(),
	}
	return interfaceOf(contract, data, nil, nil)
}

// interfaceOf constructs a validated ThingInterface and computes its identity fingerprint
// (apps/p4/plugins/things/interface.ts:362).
func interfaceOf(
	contract *contracts.Contract,
	data InterfaceData,
	step *InterfaceStep,
	tickHistory []TickMappingStep,
) (*ThingInterface, error) {
	what := fmt.Sprintf("%s v%d", contract.Name, contract.Version)
	tickList := tickInfosFromInterface(data.Ticks)
	forOfFn := func(tick string) (TickFor, bool) {
		t, ok := data.Ticks[tick]
		return t.For, ok
	}
	if err := CheckTicks(what, tickList, forOfFn); err != nil {
		return nil, err
	}
	if err := CheckDefaults(what, data.DefaultTicks, forOfFn); err != nil {
		return nil, err
	}
	fp, err := identityFingerprint(contract, data)
	if err != nil {
		return nil, err
	}
	return &ThingInterface{
		Kind:    "interface",
		Name:    contract.Name,
		Version: contract.Version,
		Identity: InterfaceIdentity{
			Name:        contract.Name,
			Version:     contract.Version,
			Fingerprint: fp,
		},
		Contract:    contract,
		Data:        data,
		Step:        step,
		TickHistory: tickHistory,
	}, nil
}

// identityFingerprint hashes contract.Fingerprint + each tick's audience + tick gives
// (excluding labels and defaultTicks) so copies compare by value (apps/p4/plugins/things/interface.ts:390).
func identityFingerprint(contract *contracts.Contract, data InterfaceData) (string, error) {
	audProps := make([]contracts.Property, 0, len(data.Ticks))
	givesProps := make([]contracts.Property, 0, len(data.Ticks))
	for _, k := range sortedKeys(data.Ticks) {
		t := data.Ticks[k]
		audProps = append(audProps, contracts.Prop(k, contracts.Lit(string(t.For))))
		sortedGives := slices.Clone(t.Gives)
		slices.Sort(sortedGives)
		giveSchemas := make([]contracts.Schema, len(sortedGives))
		for i, g := range sortedGives {
			giveSchemas[i] = contracts.Lit(g)
		}
		givesProps = append(givesProps, contracts.Prop(k, contracts.Lit(fmt.Sprintf("%v", sortedGives))))
	}
	local, err := contracts.Local(ThingsPlugin+".interface-identity", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("contract", contracts.Lit(contract.Fingerprint)),
			contracts.Mem("audiences", contracts.Obj(audProps...)),
			contracts.Mem("gives", contracts.Obj(givesProps...)),
		},
	})
	if err != nil {
		return "", err
	}
	return local.Fingerprint, nil
}

// ThingEditor records and validates the 16 allowed remote contract edits for EvolveInterface and ThingKind.Evolve
// (apps/p4/plugins/things/interface.ts:428).
type ThingEditor struct {
	before func(edit EditName, args []any) error
	ops    []EditOp
	err    error
}

// NewThingEditor constructs a ThingEditor with an optional pre-check hook.
func NewThingEditor(before func(edit EditName, args []any) error) *ThingEditor {
	return &ThingEditor{before: before}
}

func (e *ThingEditor) record(edit EditName, args ...any) *ThingEditor {
	if e.err != nil {
		return e
	}
	if e.before != nil {
		if err := e.before(edit, args); err != nil {
			e.err = err
			return e
		}
	}
	e.ops = append(e.ops, EditOp{Edit: edit, Args: args})
	return e
}

func (e *ThingEditor) State(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditState, member, schema)
}
func (e *ThingEditor) AddState(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditAddState, member, schema)
}
func (e *ThingEditor) RemoveState(member string) *ThingEditor {
	return e.record(EditRemoveState, member)
}
func (e *ThingEditor) Args(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditArgs, member, schema)
}
func (e *ThingEditor) Result(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditResult, member, schema)
}
func (e *ThingEditor) Method(member string, args, result contracts.Schema) *ThingEditor {
	return e.record(EditMethod, member, args, result)
}
func (e *ThingEditor) AddMethod(member string, args, result contracts.Schema) *ThingEditor {
	return e.record(EditAddMethod, member, args, result)
}
func (e *ThingEditor) RemoveMethod(member string) *ThingEditor {
	return e.record(EditRemoveMethod, member)
}
func (e *ThingEditor) Event(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditEvent, member, schema)
}
func (e *ThingEditor) AddEvent(member string, schema contracts.Schema) *ThingEditor {
	return e.record(EditAddEvent, member, schema)
}
func (e *ThingEditor) RemoveEvent(member string) *ThingEditor {
	return e.record(EditRemoveEvent, member)
}
func (e *ThingEditor) AddTick(name string, decl TickDeclaration) *ThingEditor {
	return e.record(EditAddTick, name, decl)
}
func (e *ThingEditor) RemoveTick(name string) *ThingEditor {
	return e.record(EditRemoveTick, name)
}
func (e *ThingEditor) RenameTick(from, to string) *ThingEditor {
	return e.record(EditRenameTick, from, to)
}
func (e *ThingEditor) ChangeTick(name string, spec TickChangeSpec) *ThingEditor {
	return e.record(EditChangeTick, name, spec)
}
func (e *ThingEditor) SplitTick(from string, targets ...TickSplitTarget) *ThingEditor {
	return e.record(EditSplitTick, from, targets)
}

// applyOps applies recorded EditOps to state, methods, events, and ticks, returning updated maps and tick image map.
func applyOps(
	what string,
	prevState map[string]contracts.Schema,
	prevMethods map[string]*contracts.Method,
	prevEvents map[string]contracts.Schema,
	prevTicks map[string]TickInfo,
	ops []EditOp,
) (
	state map[string]contracts.Schema,
	methods map[string]*contracts.Method,
	events map[string]contracts.Schema,
	ticks map[string]TickInfo,
	tickImages map[string][]string,
	err error,
) {
	state = cloneMap(prevState)
	methods = cloneMap(prevMethods)
	events = cloneMap(prevEvents)
	ticks = make(map[string]TickInfo, len(prevTicks))
	tickImages = make(map[string][]string, len(prevTicks))
	for k, v := range prevTicks {
		ticks[k] = TickInfo{Name: v.Name, Label: v.Label, Gives: slices.Clone(v.Gives)}
		tickImages[k] = []string{k}
	}

	// Track which members existed before this step and were plain (ungated).
	wasPlain := map[string]bool{}
	givenBefore := map[string]bool{}
	for _, t := range prevTicks {
		for _, g := range t.Gives {
			givenBefore[g] = true
		}
	}
	for k := range prevState {
		if !givenBefore[k] {
			wasPlain[k] = true
		}
	}
	for k := range prevMethods {
		if !givenBefore[k] {
			wasPlain[k] = true
		}
	}
	for k := range prevEvents {
		if !givenBefore[k] {
			wasPlain[k] = true
		}
	}

	memberExists := func(name string) bool {
		if name == "name" {
			return true
		}
		_, s := state[name]
		_, m := methods[name]
		_, ev := events[name]
		return s || m || ev
	}

	rewriteTickRefs := func(oldTick string, newTicks []string) {
		for k, t := range ticks {
			if !slices.Contains(t.Gives, oldTick) {
				continue
			}
			var nextGives []string
			for _, g := range t.Gives {
				if g == oldTick {
					nextGives = append(nextGives, newTicks...)
				} else {
					nextGives = append(nextGives, g)
				}
			}
			t.Gives = nextGives
			ticks[k] = t
		}
	}

	removeMemberFromTicks := func(member string) {
		for k, t := range ticks {
			if !slices.Contains(t.Gives, member) {
				continue
			}
			t.Gives = slices.DeleteFunc(slices.Clone(t.Gives), func(g string) bool { return g == member })
			ticks[k] = t
		}
	}

	for _, op := range ops {
		switch op.Edit {
		case EditState:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			if _, ok := state[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: state "%s" not declared`, what, name)
			}
			state[name] = schema

		case EditAddState:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			if memberExists(name) {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: "%s" already declared`, what, name)
			}
			state[name] = schema

		case EditRemoveState:
			name := op.Args[0].(string)
			if name == "name" {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: "name" is on every reference: no edit removes it`, what)
			}
			if _, ok := state[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: state "%s" not declared`, what, name)
			}
			delete(state, name)
			removeMemberFromTicks(name)

		case EditArgs:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			m, ok := methods[name]
			if !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: method "%s" not declared`, what, name)
			}
			methods[name] = contracts.NewMethod(schema, m.Result)

		case EditResult:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			m, ok := methods[name]
			if !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: method "%s" not declared`, what, name)
			}
			methods[name] = contracts.NewMethod(m.Args, schema)

		case EditMethod:
			name := op.Args[0].(string)
			args := op.Args[1].(contracts.Schema)
			res := op.Args[2].(contracts.Schema)
			if _, ok := methods[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: method "%s" not declared`, what, name)
			}
			methods[name] = contracts.NewMethod(args, res)

		case EditAddMethod:
			name := op.Args[0].(string)
			args := op.Args[1].(contracts.Schema)
			res := op.Args[2].(contracts.Schema)
			if memberExists(name) {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: "%s" already declared`, what, name)
			}
			methods[name] = contracts.NewMethod(args, res)

		case EditRemoveMethod:
			name := op.Args[0].(string)
			if _, ok := methods[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: method "%s" not declared`, what, name)
			}
			delete(methods, name)
			removeMemberFromTicks(name)

		case EditEvent:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			if _, ok := events[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: event "%s" not declared`, what, name)
			}
			events[name] = schema

		case EditAddEvent:
			name := op.Args[0].(string)
			schema := op.Args[1].(contracts.Schema)
			if memberExists(name) {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: "%s" already declared`, what, name)
			}
			events[name] = schema

		case EditRemoveEvent:
			name := op.Args[0].(string)
			if _, ok := events[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: event "%s" not declared`, what, name)
			}
			delete(events, name)
			removeMemberFromTicks(name)

		case EditAddTick:
			name := op.Args[0].(string)
			decl := op.Args[1].(TickDeclaration)
			if _, ok := ticks[name]; ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" already declared`, what, name)
			}
			for _, g := range decl.Gives {
				if g == "name" {
					return nil, nil, nil, nil, nil, fmt.Errorf(`%s.ticks.%s: "name" is on every reference, no tick gives it`, what, name)
				}
				if wasPlain[g] {
					return nil, nil, nil, nil, nil, fmt.Errorf(`%s.ticks.%s: cannot gate previously plain member "%s"`, what, name, g)
				}
			}
			ticks[name] = TickInfo{Name: name, Label: decl.Label, Gives: slices.Clone(decl.Gives)}

		case EditRemoveTick:
			name := op.Args[0].(string)
			if _, ok := ticks[name]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" not declared`, what, name)
			}
			delete(ticks, name)
			rewriteTickRefs(name, nil)
			updateTickImages(tickImages, name, nil)

		case EditRenameTick:
			from := op.Args[0].(string)
			to := op.Args[1].(string)
			cur, ok := ticks[from]
			if !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" not declared`, what, from)
			}
			if _, exists := ticks[to]; exists {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" already declared`, what, to)
			}
			delete(ticks, from)
			cur.Name = to
			ticks[to] = cur
			rewriteTickRefs(from, []string{to})
			updateTickImages(tickImages, from, []string{to})

		case EditChangeTick:
			name := op.Args[0].(string)
			spec := op.Args[1].(TickChangeSpec)
			cur, ok := ticks[name]
			if !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" not declared`, what, name)
			}
			if spec.Label != nil {
				cur.Label = spec.Label
			}
			if spec.HasGives {
				for _, g := range spec.Gives {
					if g == "name" {
						return nil, nil, nil, nil, nil, fmt.Errorf(`%s.ticks.%s: "name" is on every reference, no tick gives it`, what, name)
					}
					if wasPlain[g] {
						return nil, nil, nil, nil, nil, fmt.Errorf(`%s.ticks.%s: cannot gate previously plain member "%s"`, what, name, g)
					}
				}
				cur.Gives = slices.Clone(spec.Gives)
			}
			ticks[name] = cur

		case EditSplitTick:
			from := op.Args[0].(string)
			targets := op.Args[1].([]TickSplitTarget)
			if _, ok := ticks[from]; !ok {
				return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" not declared`, what, from)
			}
			delete(ticks, from)
			names := make([]string, 0, len(targets))
			for _, tgt := range targets {
				if _, exists := ticks[tgt.Name]; exists {
					return nil, nil, nil, nil, nil, fmt.Errorf(`%s: tick "%s" already declared`, what, tgt.Name)
				}
				ticks[tgt.Name] = TickInfo{Name: tgt.Name, Label: tgt.Label, Gives: slices.Clone(tgt.Gives)}
				names = append(names, tgt.Name)
			}
			rewriteTickRefs(from, names)
			updateTickImages(tickImages, from, names)
		}
	}
	return state, methods, events, ticks, tickImages, nil
}

func updateTickImages(images map[string][]string, from string, to []string) {
	for orig, cur := range images {
		if !slices.Contains(cur, from) {
			continue
		}
		var next []string
		for _, c := range cur {
			if c == from {
				next = append(next, to...)
			} else {
				next = append(next, c)
			}
		}
		images[orig] = next
	}
}

// ChangesOf returns the set of "<member>:<side>" changes recorded by ops
// (apps/p4/plugins/things/interface.ts:494).
func ChangesOf(ops []EditOp) StepChanges {
	changes := make(StepChanges)
	for _, op := range ops {
		if len(op.Args) == 0 {
			continue
		}
		member, _ := op.Args[0].(string)
		switch op.Edit {
		case EditState, EditAddState:
			changes[member+":state"] = true
		case EditArgs:
			changes[member+":args"] = true
		case EditResult:
			changes[member+":result"] = true
		case EditMethod, EditAddMethod:
			changes[member+":args"] = true
			changes[member+":result"] = true
		case EditEvent, EditAddEvent:
			changes[member+":event"] = true
		}
	}
	return changes
}

// MethodNeed describes whether a method was removed or had args/result changed.
type MethodNeed struct {
	Removed bool
	Args    bool
	Result  bool
}

// StepNeeds describes what mappings a step requires (apps/p4/plugins/things/interface.ts:523).
type StepNeeds struct {
	State   map[string]string // "changed" or "removed"
	Methods map[string]MethodNeed
	Events  map[string]bool
}

// MemberSections holds member names by section for StepNeeds computation.
type MemberSections struct {
	State   map[string]bool
	Methods map[string]bool
	Events  map[string]bool
}

func sectionsFromInterface(d InterfaceData) MemberSections {
	s := make(map[string]bool, len(d.State))
	for k := range d.State {
		s[k] = true
	}
	m := make(map[string]bool, len(d.Methods))
	for k := range d.Methods {
		m[k] = true
	}
	ev := make(map[string]bool, len(d.Events))
	for k := range d.Events {
		ev[k] = true
	}
	return MemberSections{State: s, Methods: m, Events: ev}
}

// ComputeStepNeeds computes what a step from before to after with changes requires mapped
// (apps/p4/plugins/things/interface.ts:540).
func ComputeStepNeeds(before, after MemberSections, changes StepChanges) StepNeeds {
	needs := StepNeeds{
		State:   make(map[string]string),
		Methods: make(map[string]MethodNeed),
		Events:  make(map[string]bool),
	}
	for member := range before.State {
		if !after.State[member] {
			needs.State[member] = "removed"
		} else if changes[member+":state"] {
			needs.State[member] = "changed"
		}
	}
	for member := range before.Methods {
		args := changes[member+":args"]
		result := changes[member+":result"]
		if !after.Methods[member] {
			needs.Methods[member] = MethodNeed{Removed: true}
		} else if args || result {
			needs.Methods[member] = MethodNeed{Args: args, Result: result}
		}
	}
	// Removed events need no mapping (apps/p4/plugins/things/interface.ts:557).
	for member := range before.Events {
		if after.Events[member] && changes[member+":event"] {
			needs.Events[member] = true
		}
	}
	return needs
}

// EvolveInterface creates the next version of an interface (apps/p4/plugins/things/interface.ts:306).
// mappings is keyed by version number and may only contain previous.Version.
func EvolveInterface(
	previous *ThingInterface,
	edit func(e *ThingEditor) *ThingEditor,
	mappings map[int]StepMappings,
	data ...InterfaceStepData,
) (*ThingInterface, error) {
	nextVer := previous.Version + 1
	what := fmt.Sprintf("%s v%d", previous.Name, nextVer)

	recorder := NewThingEditor(func(op EditName, args []any) error {
		if len(args) > 0 && args[0] == "name" && nameEdits[op] {
			return fmt.Errorf(`%s: "name" is on every reference: no edit changes it`, what)
		}
		return nil
	})
	returned := edit(recorder)
	if recorder.err != nil {
		return nil, recorder.err
	}
	if returned != recorder {
		return nil, fmt.Errorf("%s: evolveInterface must return the editor it was given", what)
	}

	prevTicks := make(map[string]TickInfo, len(previous.Data.Ticks))
	for k, t := range previous.Data.Ticks {
		prevTicks[k] = TickInfo{Name: k, Label: t.Label, Gives: slices.Clone(t.Gives)}
	}
	state, methods, events, ticks, tickImages, err := applyOps(
		what,
		previous.Data.State,
		previous.Data.Methods,
		previous.Data.Events,
		prevTicks,
		recorder.ops,
	)
	if err != nil {
		return nil, err
	}

	changes := ChangesOf(recorder.ops)
	for verKey := range mappings {
		if verKey != previous.Version {
			return nil, fmt.Errorf("%s mappings[%d]: maps only the version before", what, verKey)
		}
	}
	stepMap := mappings[previous.Version]
	afterData := InterfaceData{State: state, Methods: methods, Events: events}
	if err := checkStepMappings(previous, afterData, changes, stepMap, what); err != nil {
		return nil, err
	}

	var stepData InterfaceStepData
	if len(data) > 0 {
		stepData = data[0]
	}

	// Carry tick audiences across renames and splits.
	forOf := make(map[string]TickFor, len(ticks))
	for oldTick, td := range previous.Data.Ticks {
		for _, img := range tickImages[oldTick] {
			forOf[img] = td.For
		}
	}
	for k, aud := range stepData.For {
		forOf[k] = aud
	}

	nextTicks := make(map[string]InterfaceTick, len(ticks))
	for k, ti := range ticks {
		aud := forOf[k]
		if aud == "" {
			aud = TickForAll
		}
		nextTicks[k] = InterfaceTick{Label: ti.Label, For: aud, Gives: slices.Clone(ti.Gives)}
	}

	nextDefaults := carriedDefaults(previous.Data.DefaultTicks, tickImages)
	if stepData.DefaultTicks != nil {
		nextDefaults = stepData.DefaultTicks.Clone()
	}

	contract, err := buildRemoteContract(previous.Name, nextVer, state, methods, events, ticks)
	if err != nil {
		return nil, err
	}

	nextData := InterfaceData{
		State:        state,
		Methods:      methods,
		Events:       events,
		Ticks:        nextTicks,
		DefaultTicks: nextDefaults,
	}
	nextHistory := append(slices.Clone(previous.TickHistory), TickMappingStep{
		FromVersion: previous.Version,
		Images:      tickImages,
	})
	return interfaceOf(contract, nextData, &InterfaceStep{
		Previous: previous,
		Ops:      slices.Clone(recorder.ops),
		Changes:  changes,
		Mappings: stepMap,
	}, nextHistory)
}

func checkStepMappings(
	previous *ThingInterface,
	after InterfaceData,
	changes StepChanges,
	mappings StepMappings,
	what string,
) error {
	needs := ComputeStepNeeds(sectionsFromInterface(previous.Data), sectionsFromInterface(after), changes)
	path := fmt.Sprintf("%s mappings[%d]", what, previous.Version)

	for _, sec := range mappings.UnknownSections {
		if sec != "state" && sec != "methods" && sec != "events" {
			return fmt.Errorf("%s.%s: unknown section", path, sec)
		}
	}

	// State mappings.
	for k := range mappings.State {
		if _, ok := needs.State[k]; !ok {
			return fmt.Errorf("%s.state.%s: unnecessary mapping", path, k)
		}
	}
	for _, k := range sortedKeys(needs.State) {
		need := needs.State[k]
		m, ok := mappings.State[k]
		if !ok {
			return fmt.Errorf("%s.state.%s: missing mapping", path, k)
		}
		if need == "removed" {
			if m.Func == nil && !m.Refuse {
				return fmt.Errorf(`%s.state.%s: expected a function or "refuse"`, path, k)
			}
		} else {
			if m.Func == nil || m.Refuse {
				return fmt.Errorf("%s.state.%s: expected a function", path, k)
			}
		}
	}

	// Event mappings.
	for k := range mappings.Events {
		if !needs.Events[k] {
			return fmt.Errorf("%s.events.%s: unnecessary mapping", path, k)
		}
	}
	for _, k := range sortedKeys(needs.Events) {
		m, ok := mappings.Events[k]
		if !ok {
			return fmt.Errorf("%s.events.%s: missing mapping", path, k)
		}
		if m.Func == nil && !m.Refuse {
			return fmt.Errorf(`%s.events.%s: expected a function or "refuse"`, path, k)
		}
	}

	// Method mappings.
	for k := range mappings.Methods {
		if _, ok := needs.Methods[k]; !ok {
			return fmt.Errorf("%s.methods.%s: unnecessary mapping", path, k)
		}
	}
	for _, k := range sortedKeys(needs.Methods) {
		need := needs.Methods[k]
		m, ok := mappings.Methods[k]
		at := fmt.Sprintf("%s.methods.%s", path, k)
		if !ok {
			if need.Removed {
				continue
			}
			return fmt.Errorf("%s: missing mapping", at)
		}
		if err := checkMethodMapping(m, need, at); err != nil {
			return err
		}
	}
	return nil
}

func checkMethodMapping(m MethodDownMapping, need MethodNeed, path string) error {
	for _, k := range m.UnknownKeys {
		return fmt.Errorf("%s.%s: unknown mapping", path, k)
	}
	if m.Refuse {
		return nil
	}
	if m.Call != nil || need.Removed {
		if m.Call == nil || m.Args != nil || m.Result != nil {
			return fmt.Errorf(`%s: expected { call } or "refuse"`, path)
		}
		return nil
	}
	if !need.Args && m.Args != nil {
		return fmt.Errorf("%s.args: unnecessary mapping", path)
	}
	if need.Args && m.Args == nil {
		return fmt.Errorf("%s.args: missing mapping", path)
	}
	if !need.Result && m.Result != nil {
		return fmt.Errorf("%s.result: unnecessary mapping", path)
	}
	if need.Result && m.Result == nil {
		return fmt.Errorf("%s.result: missing mapping", path)
	}
	return nil
}

// carriedDefaults maps default ticks through tickImages (apps/p4/plugins/things/interface.ts:414).
func carriedDefaults(defaults DefaultTicks, images map[string][]string) DefaultTicks {
	mapSlice := func(ticks []string) []string {
		if ticks == nil {
			return nil
		}
		out := make([]string, 0, len(ticks))
		for _, t := range ticks {
			out = append(out, images[t]...)
		}
		return out
	}
	return DefaultTicks{
		Everyone: mapSlice(defaults.Everyone),
		Agents:   mapSlice(defaults.Agents),
		Guests:   mapSlice(defaults.Guests),
	}
}

// TickMapping returns the tick rename/split mapping from olderVersion to current for an interface.
func (f *ThingInterface) TickMapping(olderVersion int) map[string][]string {
	return ComposeTickMapping(f.TickHistory, olderVersion, f.Version)
}

// HistoryOf returns every version of face from its first, in order (apps/p4/plugins/things/interface.ts:657).
func HistoryOf(face *ThingInterface) []*ThingInterface {
	var versions []*ThingInterface
	for at := face; at != nil; {
		versions = append(versions, at)
		if at.Step != nil {
			at = at.Step.Previous
		} else {
			break
		}
	}
	slices.Reverse(versions)
	return versions
}

// Contradicts reports whether history declares face's version with a different fingerprint
// (apps/p4/plugins/things/interface.ts:668).
func Contradicts(face InterfaceIdentity, history []InterfaceIdentity) bool {
	for _, h := range history {
		if h.Version == face.Version {
			return h.Fingerprint != face.Fingerprint
		}
	}
	return false
}

// OwnerHistories maps interface names to their installed owner's version histories.
type OwnerHistories map[string][]InterfaceIdentity

// ImplementedName returns face's name, or "" if face is nil or contradicts the installed owner's history
// (apps/p4/plugins/things/interface.ts:684).
func ImplementedName(face *ThingInterface, owners OwnerHistories) string {
	if face == nil {
		return NoKind
	}
	if Contradicts(face.Identity, owners[face.Name]) {
		return NoKind
	}
	return face.Name
}

// InterfaceNames returns the set of all member and tick names declared by data
// (apps/p4/plugins/things/interface.ts:690).
func InterfaceNames(data InterfaceData) map[string]bool {
	out := make(map[string]bool, len(data.State)+len(data.Methods)+len(data.Events)+len(data.Ticks))
	for k := range data.State {
		out[k] = true
	}
	for k := range data.Methods {
		out[k] = true
	}
	for k := range data.Events {
		out[k] = true
	}
	for k := range data.Ticks {
		out[k] = true
	}
	return out
}

// PlainMembers returns the set of members in data not given by any tick of data
// (apps/p4/plugins/things/interface.ts:700).
func PlainMembers(data InterfaceData) map[string]bool {
	given := map[string]bool{}
	for _, t := range data.Ticks {
		for _, g := range t.Gives {
			given[g] = true
		}
	}
	out := map[string]bool{}
	for k := range data.State {
		if !given[k] {
			out[k] = true
		}
	}
	for k := range data.Methods {
		if !given[k] {
			out[k] = true
		}
	}
	for k := range data.Events {
		if !given[k] {
			out[k] = true
		}
	}
	return out
}

func tickInfosFromInterface(ticks map[string]InterfaceTick) []TickInfo {
	out := make([]TickInfo, 0, len(ticks))
	for _, k := range sortedKeys(ticks) {
		t := ticks[k]
		out = append(out, TickInfo{Name: k, Label: t.Label, Gives: slices.Clone(t.Gives)})
	}
	return out
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return make(map[K]V)
	}
	return maps.Clone(m)
}
