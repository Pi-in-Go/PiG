package things

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// ThingKind declaration and evolution system.
// Ported from apps/p4/plugins/things/kind.ts and apps/p4/plugins/things/interface-ref.ts.

// Makers controls who may create things of a kind (apps/p4/plugins/things/kind.ts:82).
type Makers string

const (
	MakersAnyone Makers = "anyone"
	MakersPeople Makers = "people"
	MakersPlugin Makers = "plugin"
)

// Workspaces controls whether a thing is fixed to one workspace or multi-linkable (apps/p4/plugins/things/kind.ts:85).
type Workspaces string

const (
	WorkspacesOne  Workspaces = "one"
	WorkspacesMany Workspaces = "many"
)

// Stacking controls how multiple inherited things of the same kind combine in a workspace
// (apps/p4/plugins/things/kind.ts:88).
type Stacking string

const (
	StackingAll     Stacking = "all"
	StackingNearest Stacking = "nearest"
)

// OneThingDeclaration declares a singleton thing auto-created in Pi on kind registration
// (apps/p4/plugins/things/kind.ts:91).
type OneThingDeclaration struct {
	Name  string
	Input any
}

// KindVersion records one version of a kind (apps/p4/plugins/things/kind.ts:132).
type KindVersion struct {
	Contract   *contracts.Contract
	Implements *InterfaceIdentity
	Changes    StepChanges
	State      map[string]contracts.Schema
	Methods    map[string]*contracts.Method
	Events     map[string]contracts.Schema
	Ticks      map[string]TickInfo
}

// KindInfo holds the things-layer metadata of a declared ThingKind (apps/p4/plugins/things/kind.ts:100).
type KindInfo struct {
	Name         string
	Contract     *contracts.Contract
	For          map[string]TickFor
	DefaultTicks DefaultTicks
	Makers       Makers
	Workspaces   Workspaces
	Stacking     Stacking
	Input        contracts.Schema
	One          *OneThingDeclaration
	Views        []string
	Interface    *ThingInterface
	Summary      *DefinedSummary
	Versions     []KindVersion
	Ticks        []TickInfo
	TickHistory  []TickMappingStep
}

// ThingKind is a declared thing kind handle (apps/p4/plugins/things/kind.ts:339).
type ThingKind struct {
	Kind     string // always "thing"
	Name     string
	Contract *contracts.Contract
	Info     KindInfo
}

// ThingDeclaration is the input to DefineThing (apps/p4/plugins/things/kind.ts:461).
type ThingDeclaration struct {
	Implements   *ThingInterface
	Version      int
	State        map[string]contracts.Schema
	Methods      map[string]*contracts.Method
	Events       map[string]contracts.Schema
	Ticks        map[string]TickDeclaration
	DefaultTicks DefaultTicks
	Makers       Makers
	Workspaces   Workspaces
	Stacking     Stacking
	Input        *contracts.Schema
	One          *OneThingDeclaration
	Summary      *DefinedSummary
	Views        []string
}

// KindData holds the optional overrides for ThingKind.Evolve (apps/p4/plugins/things/kind.ts:143).
type KindData struct {
	Implements   *ThingInterface
	For          map[string]TickFor
	DefaultTicks *DefaultTicks
	Makers       Makers
	Workspaces   Workspaces
	Stacking     Stacking
	Input        *contracts.Schema
	One          *OneThingDeclaration
	Summary      *DefinedSummary
}

// DefineThing declares a ThingKind (apps/p4/plugins/things/kind.ts:528).
func DefineThing(name string, decl ThingDeclaration) (*ThingKind, error) {
	if _, hasName := decl.State["name"]; hasName {
		return nil, fmt.Errorf(`%s: "name" is on every reference, not declared`, name)
	}
	face := decl.Implements
	if face != nil {
		if err := checkImplements(name, face.Data, decl); err != nil {
			return nil, err
		}
	}

	// Merge interface members and ticks with kind's own.
	state := make(map[string]contracts.Schema)
	methods := make(map[string]*contracts.Method)
	events := make(map[string]contracts.Schema)
	ticks := make(map[string]TickInfo)
	forMap := make(map[string]TickFor)

	if face != nil {
		maps.Copy(state, face.Data.State)
		maps.Copy(methods, face.Data.Methods)
		maps.Copy(events, face.Data.Events)
		for k, t := range face.Data.Ticks {
			ticks[k] = TickInfo{Name: k, Label: t.Label, Gives: slices.Clone(t.Gives)}
			forMap[k] = t.For
		}
	}
	maps.Copy(state, decl.State)
	maps.Copy(methods, decl.Methods)
	maps.Copy(events, decl.Events)
	for k, td := range decl.Ticks {
		ticks[k] = TickInfo{Name: k, Label: td.Label, Gives: slices.Clone(td.Gives)}
		aud := td.For
		if aud == "" {
			aud = TickForAll
		}
		forMap[k] = aud
	}

	tickList := sortedTickInfos(ticks)
	if err := validateTickTargets(name, tickList, state, methods, events); err != nil {
		return nil, err
	}

	contract, err := buildRemoteContract(name, decl.Version, state, methods, events, ticks)
	if err != nil {
		return nil, err
	}

	makers := decl.Makers
	if makers == "" {
		makers = MakersPlugin
	}
	workspaces := decl.Workspaces
	if workspaces == "" {
		workspaces = WorkspacesMany
	}
	stacking := decl.Stacking
	if stacking == "" {
		stacking = StackingAll
	}
	input := contracts.Obj()
	if decl.Input != nil {
		input = *decl.Input
	}

	var ifaceID *InterfaceIdentity
	if face != nil {
		id := face.Identity
		ifaceID = &id
	}
	var faceData *InterfaceData
	if face != nil {
		faceData = &face.Data
	}

	info := KindInfo{
		Name:         name,
		Contract:     contract,
		For:          forMap,
		DefaultTicks: mergedDefaults(faceData, decl.DefaultTicks),
		Makers:       makers,
		Workspaces:   workspaces,
		Stacking:     stacking,
		Input:        input,
		One:          decl.One,
		Views:        slices.Clone(decl.Views),
		Interface:    face,
		Summary:      decl.Summary,
		Ticks:        tickList,
		Versions: []KindVersion{{
			Contract:   contract,
			Implements: ifaceID,
			Changes:    StepChanges{},
			State:      cloneMap(state),
			Methods:    cloneMap(methods),
			Events:     cloneMap(events),
			Ticks:      cloneMap(ticks),
		}},
	}
	return KindOf(contract, info)
}

// KindOf validates info and constructs a ThingKind (apps/p4/plugins/things/kind.ts:691).
func KindOf(contract *contracts.Contract, info KindInfo) (*ThingKind, error) {
	if err := CheckKind(&info); err != nil {
		return nil, err
	}
	return &ThingKind{
		Kind:     "thing",
		Name:     info.Name,
		Contract: contract,
		Info:     info,
	}, nil
}

// CheckKind enforces declaration policy on KindInfo (apps/p4/plugins/things/kind.ts:864).
func CheckKind(info *KindInfo) error {
	forFn := func(tick string) (TickFor, bool) {
		return TickForOf(info, tick)
	}
	if err := CheckTicks(info.Name, info.Ticks, forFn); err != nil {
		return err
	}
	return CheckDefaults(info.Name, info.DefaultTicks, forFn)
}

// TickForOf returns the audience of tick on info (apps/p4/plugins/things/kind.ts:873).
func TickForOf(info *KindInfo, tick string) (TickFor, bool) {
	if info == nil || info.For == nil {
		return "", false
	}
	aud, ok := info.For[tick]
	return aud, ok
}

// TickMapping returns the tick mapping from olderVersion to the kind's current version.
func (k *ThingKind) TickMapping(olderVersion int) map[string][]string {
	return ComposeTickMapping(k.Info.TickHistory, olderVersion, k.Contract.Version)
}

// Evolve creates the next version of k (apps/p4/plugins/things/kind.ts:702,713).
func (k *ThingKind) Evolve(edit func(e *ThingEditor) *ThingEditor, data ...KindData) (*ThingKind, error) {
	var d KindData
	if len(data) > 0 {
		d = data[0]
	}

	info := k.Info
	from := info.Interface
	var steps [][]EditOp
	if d.Implements != nil {
		var err error
		steps, err = stepsTo(&info, d.Implements)
		if err != nil {
			return nil, err
		}
	}
	face := from
	if d.Implements != nil {
		face = d.Implements
	}
	if face != nil {
		if err := checkOwnTickData(info.Name, face.Data, d.DefaultTicks, d.For); err != nil {
			return nil, err
		}
	}
	if d.Summary != nil {
		if err := CheckNextSummary(info.Name, info.Summary, d.Summary); err != nil {
			return nil, err
		}
	}

	var allOps []EditOp
	for _, s := range steps {
		allOps = append(allOps, s...)
	}

	var inherited map[string]bool
	if face != nil {
		inherited = InterfaceNames(face.Data)
	}
	recorder := NewThingEditor(func(op EditName, args []any) error {
		if len(args) > 0 {
			named, _ := args[0].(string)
			if inherited[named] {
				return fmt.Errorf(`%s: "%s" is its interface's: only an implements step changes it (%s)`, info.Name, named, op)
			}
			if named == "name" && nameEdits[op] {
				return fmt.Errorf(`%s: "name" is on every reference: no edit removes it`, info.Name)
			}
		}
		return nil
	})
	returned := edit(recorder)
	if recorder.err != nil {
		return nil, recorder.err
	}
	if returned != recorder {
		return nil, fmt.Errorf("%s: evolve must return the editor it was given", info.Name)
	}
	allOps = append(allOps, recorder.ops...)

	curVer := info.Versions[len(info.Versions)-1]
	nextVer := curVer.Contract.Version + 1
	state, methods, events, ticks, tickImages, err := applyOps(
		info.Name,
		curVer.State,
		curVer.Methods,
		curVer.Events,
		curVer.Ticks,
		allOps,
	)
	if err != nil {
		return nil, err
	}

	tickList := sortedTickInfos(ticks)
	if err := validateTickTargets(info.Name, tickList, state, methods, events); err != nil {
		return nil, err
	}

	// First tick rule: no kind tick may give a plain member of its interface (including newly added ones).
	if face != nil {
		if err := checkPlain(info.Name, face.Data, tickList); err != nil {
			return nil, err
		}
	}

	nextContract, err := buildRemoteContract(info.Name, nextVer, state, methods, events, ticks)
	if err != nil {
		return nil, err
	}

	// Carry tick audiences across renames and splits.
	nextFor := make(map[string]TickFor, len(ticks))
	for oldTick, aud := range info.For {
		imgs, ok := tickImages[oldTick]
		if !ok {
			imgs = []string{oldTick}
		}
		for _, img := range imgs {
			if _, exists := ticks[img]; exists {
				nextFor[img] = aud
			}
		}
	}
	for tick, aud := range d.For {
		if _, exists := ticks[tick]; exists {
			nextFor[tick] = aud
		}
	}
	if face != nil {
		for tick, td := range face.Data.Ticks {
			nextFor[tick] = td.For
		}
	}
	for tick := range ticks {
		if _, ok := nextFor[tick]; !ok {
			nextFor[tick] = TickForAll
		}
	}

	var fromData *InterfaceData
	if from != nil {
		fromData = &from.Data
	}
	var faceData *InterfaceData
	if face != nil {
		faceData = &face.Data
	}
	ownDef := ownDefaults(info.DefaultTicks, fromData)
	if d.DefaultTicks != nil {
		ownDef = d.DefaultTicks.Clone()
	}

	makers := info.Makers
	if d.Makers != "" {
		makers = d.Makers
	}
	workspaces := info.Workspaces
	if d.Workspaces != "" {
		workspaces = d.Workspaces
	}
	stacking := info.Stacking
	if d.Stacking != "" {
		stacking = d.Stacking
	}
	input := info.Input
	if d.Input != nil {
		input = *d.Input
	}
	one := info.One
	if d.One != nil {
		one = d.One
	}
	summary := info.Summary
	if d.Summary != nil {
		summary = d.Summary
	}

	var ifaceID *InterfaceIdentity
	if face != nil {
		id := face.Identity
		ifaceID = &id
	}

	nextVersions := append(slices.Clone(info.Versions), KindVersion{
		Contract:   nextContract,
		Implements: ifaceID,
		Changes:    ChangesOf(allOps),
		State:      cloneMap(state),
		Methods:    cloneMap(methods),
		Events:     cloneMap(events),
		Ticks:      cloneMap(ticks),
	})
	nextHistory := append(slices.Clone(info.TickHistory), TickMappingStep{
		FromVersion: curVer.Contract.Version,
		Images:      tickImages,
	})

	nextInfo := KindInfo{
		Name:         info.Name,
		Contract:     nextContract,
		For:          nextFor,
		DefaultTicks: mergedDefaults(faceData, ownDef),
		Makers:       makers,
		Workspaces:   workspaces,
		Stacking:     stacking,
		Input:        input,
		One:          one,
		Views:        slices.Clone(info.Views),
		Interface:    face,
		Summary:      summary,
		Versions:     nextVersions,
		Ticks:        tickList,
		TickHistory:  nextHistory,
	}
	return KindOf(nextContract, nextInfo)
}

func checkImplements(name string, data InterfaceData, decl ThingDeclaration) error {
	inherited := InterfaceNames(data)
	check := func(m string) error {
		if inherited[m] {
			return fmt.Errorf(`%s: "%s" is its interface's, not declared again`, name, m)
		}
		return nil
	}
	for _, k := range sortedKeys(decl.State) {
		if err := check(k); err != nil {
			return err
		}
	}
	for _, k := range sortedKeys(decl.Methods) {
		if err := check(k); err != nil {
			return err
		}
	}
	for _, k := range sortedKeys(decl.Events) {
		if err := check(k); err != nil {
			return err
		}
	}
	ownTicks := make([]TickInfo, 0, len(decl.Ticks))
	for _, k := range sortedKeys(decl.Ticks) {
		if err := check(k); err != nil {
			return err
		}
		ownTicks = append(ownTicks, TickInfo{Name: k, Label: decl.Ticks[k].Label, Gives: decl.Ticks[k].Gives})
	}
	if err := checkPlain(name, data, ownTicks); err != nil {
		return err
	}
	return checkOwnTickData(name, data, &decl.DefaultTicks, nil)
}

func checkOwnTickData(name string, data InterfaceData, defaults *DefaultTicks, forMap map[string]TickFor) error {
	if defaults != nil {
		for _, list := range [][]string{defaults.Everyone, defaults.Agents, defaults.Guests} {
			for _, tick := range list {
				if _, isIface := data.Ticks[tick]; isIface {
					return fmt.Errorf(`%s.defaultTicks: "%s" is its interface's tick: its default ticks come with it`, name, tick)
				}
			}
		}
	}
	for _, tick := range sortedKeys(forMap) {
		if _, isIface := data.Ticks[tick]; isIface {
			return fmt.Errorf(`%s.for: "%s" is its interface's tick: whom it is for comes with it`, name, tick)
		}
	}
	return nil
}

func checkPlain(name string, data InterfaceData, ticks []TickInfo) error {
	plain := PlainMembers(data)
	for _, t := range ticks {
		if _, isIface := data.Ticks[t.Name]; isIface {
			continue
		}
		for _, g := range t.Gives {
			if plain[g] {
				return fmt.Errorf(`%s.ticks.%s: gives "%s", a plain member of its interface: it stays plain`, name, t.Name, g)
			}
		}
	}
	return nil
}

func mergedDefaults(data *InterfaceData, own DefaultTicks) DefaultTicks {
	if data == nil {
		return own.Clone()
	}
	merge := func(from, mine []string) []string {
		if from == nil && mine == nil {
			return nil
		}
		out := make([]string, 0, len(from)+len(mine))
		out = append(out, from...)
		out = append(out, mine...)
		return out
	}
	return DefaultTicks{
		Everyone: merge(data.DefaultTicks.Everyone, own.Everyone),
		Agents:   merge(data.DefaultTicks.Agents, own.Agents),
		Guests:   merge(data.DefaultTicks.Guests, own.Guests),
	}
}

func ownDefaults(merged DefaultTicks, data *InterfaceData) DefaultTicks {
	if data == nil {
		return merged.Clone()
	}
	filter := func(ticks []string) []string {
		if ticks == nil {
			return nil
		}
		var out []string
		for _, t := range ticks {
			if _, isIface := data.Ticks[t]; !isIface {
				out = append(out, t)
			}
		}
		return out
	}
	return DefaultTicks{
		Everyone: filter(merged.Everyone),
		Agents:   filter(merged.Agents),
		Guests:   filter(merged.Guests),
	}
}

func stepsTo(info *KindInfo, target *ThingInterface) ([][]EditOp, error) {
	from := info.Interface
	if from == nil {
		return nil, fmt.Errorf("%s: implements no interface, so evolve has no interface steps to replay", info.Name)
	}
	if target.Name != from.Name {
		return nil, fmt.Errorf(
			"%s implements %s; evolve replays its steps only: use a new kind name to implement %s",
			info.Name, from.Name, target.Name,
		)
	}
	if target.Version <= from.Version {
		return nil, fmt.Errorf("%s: implements %s v%d, not after v%d", info.Name, target.Name, target.Version, from.Version)
	}
	if err := checkLineage(info, target); err != nil {
		return nil, err
	}
	inherited := InterfaceNames(from.Data)
	curVer := info.Versions[len(info.Versions)-1]
	own := map[string]bool{}
	for k := range curVer.State {
		if k != "name" && !inherited[k] {
			own[k] = true
		}
	}
	for k := range curVer.Methods {
		if !inherited[k] {
			own[k] = true
		}
	}
	for k := range curVer.Events {
		if !inherited[k] {
			own[k] = true
		}
	}
	for k := range curVer.Ticks {
		if !inherited[k] {
			own[k] = true
		}
	}

	var steps [][]EditOp
	for at := target; at.Version > from.Version; at = at.Step.Previous {
		steps = append(steps, at.Step.Ops)
	}
	slices.Reverse(steps)

	for _, added := range sortedKeys(InterfaceNames(target.Data)) {
		if own[added] {
			return nil, fmt.Errorf(`%s: %s v%d adds "%s", a name of its own: rename its own first`, info.Name, target.Name, target.Version, added)
		}
	}
	return steps, nil
}

func checkLineage(info *KindInfo, target *ThingInterface) error {
	history := make(map[int]InterfaceIdentity)
	for _, v := range HistoryOf(target) {
		history[v.Version] = v.Identity
	}
	for _, v := range info.Versions {
		adopted := v.Implements
		known, ok := history[adopted.Version]
		if !ok || known.Fingerprint != adopted.Fingerprint {
			reason := "declares otherwise"
			if !ok {
				reason = "lacks"
			}
			return fmt.Errorf(
				"%s: its version %d implemented %s v%d, which %s v%d's history %s",
				info.Name, v.Contract.Version, adopted.Name, adopted.Version, target.Name, target.Version, reason,
			)
		}
	}
	return nil
}

func sortedTickInfos(m map[string]TickInfo) []TickInfo {
	out := make([]TickInfo, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, m[k])
	}
	return out
}

// IdOfRow narrows a generic row's thing ID when row.Kind or row.Implements matches the target kind or interface
// (apps/p4/plugins/things/kind.ts:403).
type IdOfRow struct {
	Thing      string
	Kind       string
	Implements string
}

// IdOfKind returns row.Thing and true if row.Kind == k.Name.
func IdOfKind(k *ThingKind, row IdOfRow) (string, bool) {
	if k != nil && row.Kind == k.Name {
		return row.Thing, true
	}
	return "", false
}

// IdOfInterface returns row.Thing and true if row.Implements == iface.Name.
func IdOfInterface(iface *ThingInterface, row IdOfRow) (string, bool) {
	if iface != nil && row.Implements == iface.Name {
		return row.Thing, true
	}
	return "", false
}

// InterfaceGranted is the granted capability set for a thing held through an interface
// (apps/p4/plugins/things/interface-ref.ts:10).
type InterfaceGranted struct {
	Interface *ThingInterface
	Granted   map[string]bool
}

// Has reports whether name is in the granted set.
func (g InterfaceGranted) Has(name string) bool {
	return g.Granted[name]
}

// Names returns all granted names (truthfully including kind-specific ticks) in sorted order.
func (g InterfaceGranted) Names() []string {
	return sortedKeys(g.Granted)
}
