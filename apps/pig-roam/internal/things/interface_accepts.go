package things

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Composition of older versions a kind serves, merging interface down-mappings with kind-own mappings.
// Ported from apps/p4/plugins/things/interface-accepts.ts.

// OwnAccepts holds a kind's own mappings for its older versions, keyed by version number
// (apps/p4/plugins/things/interface-accepts.ts:29).
type OwnAccepts map[int]StepMappings

// ServedBinding describes one bindable contract version registered for a kind
// (apps/p4/plugins/things/interface-accepts.ts:82).
type ServedBinding struct {
	Version     int
	Fingerprint string
	Implements  *InterfaceIdentity
	Contract    *contracts.Contract
}

// KindAccepts is the composed accepts table and bindable versions of a kind
// (apps/p4/plugins/things/interface-accepts.ts:42).
type KindAccepts struct {
	Accepts  map[int]StepMappings
	Bindable []KindVersion
}

// ComposeKindAccepts builds the accepts table and bindable version list for kind info with own mappings
// (apps/p4/plugins/things/interface-accepts.ts:53).
func ComposeKindAccepts(info *KindInfo, own OwnAccepts) (KindAccepts, error) {
	if len(info.Versions) == 0 {
		return KindAccepts{}, fmt.Errorf("%s: kind has no versions", info.Name)
	}
	current := info.Versions[len(info.Versions)-1]
	older := info.Versions[:len(info.Versions)-1]

	accepts := make(map[int]StepMappings)
	face := info.Interface

	for idx, ver := range older {
		at := ver.Contract.Version
		mine, hasMine := own[at]
		if face == nil {
			if hasMine {
				accepts[at] = mine
			}
			continue
		}
		var minePtr *StepMappings
		if hasMine {
			minePtr = &mine
		}
		table, ok, err := versionTable(info, idx, face, minePtr)
		if err != nil {
			return KindAccepts{}, err
		}
		if ok {
			accepts[at] = table
		}
	}

	for key := range own {
		found := false
		for _, v := range older {
			if v.Contract.Version == key {
				found = true
				break
			}
		}
		if !found {
			return KindAccepts{}, fmt.Errorf("%s accepts[%d]: not an older version", info.Name, key)
		}
	}

	var bindable []KindVersion
	for _, v := range older {
		if tbl, ok := accepts[v.Contract.Version]; ok && !tableRefuses(tbl) {
			bindable = append(bindable, v)
		}
	}
	bindable = append(bindable, current)

	return KindAccepts{Accepts: accepts, Bindable: bindable}, nil
}

// ServedOf converts bindable KindVersions into ServedBindings (apps/p4/plugins/things/interface-accepts.ts:82).
func ServedOf(bindable []KindVersion) []ServedBinding {
	out := make([]ServedBinding, len(bindable))
	for i, v := range bindable {
		out[i] = ServedBinding{
			Version:     v.Contract.Version,
			Fingerprint: v.Contract.Fingerprint,
			Implements:  v.Implements,
			Contract:    v.Contract,
		}
	}
	return out
}

func versionTable(info *KindInfo, index int, face *ThingInterface, mine *StepMappings) (StepMappings, bool, error) {
	ver := info.Versions[index]
	path := fmt.Sprintf("%s accepts[%d]", info.Name, ver.Contract.Version)
	curVer := info.Versions[len(info.Versions)-1]

	composed := composeInterface(face, ver.Implements.Version, memberSet(sectionsOfKindVersion(curVer)))
	kindOnly := kindNeeds(info, index, composed.owned)

	if mine == nil {
		if len(kindOnly) == 0 && len(composed.left) == 0 {
			return composed.table, true, nil
		}
		return StepMappings{}, false, nil
	}

	// Kind cannot override a member already mapped by its interface.
	for _, k := range sortedKeys(mine.State) {
		if _, exists := composed.table.State[k]; exists {
			return StepMappings{}, false, fmt.Errorf("%s.state.%s: its interface maps it; the kind maps only the rest", path, k)
		}
	}
	for _, k := range sortedKeys(mine.Methods) {
		if _, exists := composed.table.Methods[k]; exists {
			return StepMappings{}, false, fmt.Errorf("%s.methods.%s: its interface maps it; the kind maps only the rest", path, k)
		}
	}
	for _, k := range sortedKeys(mine.Events) {
		if _, exists := composed.table.Events[k]; exists {
			return StepMappings{}, false, fmt.Errorf("%s.events.%s: its interface maps it; the kind maps only the rest", path, k)
		}
	}

	// Kind must supply every member left to each kind.
	for _, lf := range composed.left {
		var present bool
		switch lf.section {
		case "state":
			_, present = mine.State[lf.name]
		case "methods":
			_, present = mine.Methods[lf.name]
		case "events":
			_, present = mine.Events[lf.name]
		}
		if !present {
			return StepMappings{}, false, fmt.Errorf("%s.%s.%s: missing mapping (its interface leaves it to each kind)", path, lf.section, lf.name)
		}
	}

	merged := StepMappings{
		State:           make(map[string]StateDownMapping, len(composed.table.State)+len(mine.State)),
		Methods:         make(map[string]MethodDownMapping, len(composed.table.Methods)+len(mine.Methods)),
		Events:          make(map[string]EventDownMapping, len(composed.table.Events)+len(mine.Events)),
		UnknownSections: slices.Clone(mine.UnknownSections),
	}
	maps.Copy(merged.State, composed.table.State)
	maps.Copy(merged.State, mine.State)
	maps.Copy(merged.Methods, composed.table.Methods)
	maps.Copy(merged.Methods, mine.Methods)
	maps.Copy(merged.Events, composed.table.Events)
	maps.Copy(merged.Events, mine.Events)
	return merged, true, nil
}

func tableRefuses(t StepMappings) bool {
	for _, m := range t.State {
		if m.Refuse {
			return true
		}
	}
	for _, m := range t.Methods {
		if m.Refuse {
			return true
		}
	}
	for _, m := range t.Events {
		if m.Refuse {
			return true
		}
	}
	return false
}

type leftMember struct {
	section string
	name    string
}

type composedResult struct {
	table StepMappings
	left  []leftMember
	owned map[string]bool
}

func composeInterface(face *ThingInterface, from int, kindNow map[string]bool) composedResult {
	chain := newIfaceChain(face, from)
	ifaceNow := memberSet(sectionsFromInterface(face.Data))
	owned := map[string]bool{}
	for m := range memberSet(sectionsFromInterface(chain.dataAt(from))) {
		if ifaceNow[m] || !kindNow[m] {
			owned[m] = true
		}
	}
	needs := ComputeStepNeeds(sectionsFromInterface(chain.dataAt(from)), sectionsFromInterface(face.Data), chain.changes())
	table := StepMappings{
		State:   make(map[string]StateDownMapping),
		Methods: make(map[string]MethodDownMapping),
		Events:  make(map[string]EventDownMapping),
	}
	var left []leftMember

	for _, member := range sortedKeys(needs.State) {
		if !owned[member] {
			continue
		}
		need := needs.State[member]
		var m StateDownMapping
		var ok bool
		if need == "changed" {
			m, ok = chain.stateDown(member, face.Version, from)
		} else {
			m, ok = chain.removedState(member)
		}
		if !ok {
			left = append(left, leftMember{section: "state", name: member})
		} else {
			table.State[member] = m
		}
	}

	for _, member := range sortedKeys(needs.Methods) {
		if !owned[member] {
			continue
		}
		m, ok := chain.method(member)
		if !ok {
			left = append(left, leftMember{section: "methods", name: member})
		} else {
			table.Methods[member] = m
		}
	}

	for _, member := range sortedKeys(needs.Events) {
		if !owned[member] {
			continue
		}
		m, ok := chain.eventDown(member)
		if !ok {
			left = append(left, leftMember{section: "events", name: member})
		} else {
			table.Events[member] = m
		}
	}

	return composedResult{table: table, left: left, owned: owned}
}

func memberSet(s MemberSections) map[string]bool {
	out := make(map[string]bool, len(s.State)+len(s.Methods)+len(s.Events))
	for k := range s.State {
		out[k] = true
	}
	for k := range s.Methods {
		out[k] = true
	}
	for k := range s.Events {
		out[k] = true
	}
	return out
}

type map1 = func(any) (any, error)

type ifaceChain struct {
	from      int
	to        int
	byVersion map[int]*ThingInterface
}

func newIfaceChain(face *ThingInterface, from int) *ifaceChain {
	byVer := make(map[int]*ThingInterface)
	for _, v := range HistoryOf(face) {
		byVer[v.Version] = v
	}
	return &ifaceChain{from: from, to: face.Version, byVersion: byVer}
}

func (c *ifaceChain) dataAt(ver int) InterfaceData {
	return c.byVersion[ver].Data
}

func (c *ifaceChain) step(ver int) *InterfaceStep {
	return c.byVersion[ver].Step
}

func (c *ifaceChain) changes() StepChanges {
	all := make(StepChanges)
	for v := c.from + 1; v <= c.to; v++ {
		for ch := range c.step(v).Changes {
			all[ch] = true
		}
	}
	return all
}

// stateDown composes changed-state mappings from top down to bottom (apps/p4/plugins/things/interface-accepts.ts:238).
func (c *ifaceChain) stateDown(member string, top, bottom int) (StateDownMapping, bool) {
	if _, ok := c.dataAt(top).State[member]; !ok {
		return StateDownMapping{}, false
	}
	var fns []map1
	for v := top; v > bottom; v-- {
		if _, ok := c.dataAt(v - 1).State[member]; !ok {
			return StateDownMapping{}, false
		}
		if c.step(v).Changes[member+":state"] {
			fns = append(fns, c.step(v).Mappings.State[member].Func)
		}
	}
	return StateDownMapping{Func: composeMap1(fns)}, true
}

// removedState computes backward needed-state sets and projects granted current interface state + name
// (apps/p4/plugins/things/interface-accepts.ts:258).
func (c *ifaceChain) removedState(member string) (StateDownMapping, bool) {
	needed := map[int]map[string]bool{
		c.from: {member: true},
	}
	for v := c.from + 1; v <= c.to; v++ {
		below := needed[v-1]
		state := c.dataAt(v).State
		removes := false
		for name := range below {
			if _, ok := state[name]; !ok {
				removes = true
				break
			}
		}
		if removes {
			all := make(map[string]bool, len(state))
			for k := range state {
				all[k] = true
			}
			needed[v] = all
		} else {
			needed[v] = below
		}
	}

	type memberStep struct {
		name string
		fn   func(map[string]any) (any, error)
		kept bool
	}
	var steps []func(map[string]any) (map[string]any, error)

	for v := c.to; v > c.from; v-- {
		st := c.step(v)
		keptState := c.dataAt(v).State
		var members []memberStep
		for _, name := range sortedKeys(needed[v-1]) {
			if _, isKept := keptState[name]; isKept {
				var fn map1
				if st.Changes[name+":state"] {
					fn = st.Mappings.State[name].Func
				}
				n := name
				f := fn
				members = append(members, memberStep{
					name: n,
					kept: true,
					fn: func(s map[string]any) (any, error) {
						if f == nil {
							return s[n], nil
						}
						return f(s[n])
					},
				})
				continue
			}
			removal, ok := st.Mappings.State[name]
			if !ok {
				return StateDownMapping{}, false
			}
			if removal.Refuse {
				return StateDownMapping{Refuse: true}, true
			}
			remFn := removal.Func
			members = append(members, memberStep{
				name: name,
				kept: false,
				fn: func(s map[string]any) (any, error) {
					return remFn(s)
				},
			})
		}
		ms := members
		steps = append(steps, func(state map[string]any) (map[string]any, error) {
			then := make(map[string]any, len(ms)+1)
			if nameVal, hasName := state["name"]; hasName {
				then["name"] = nameVal
			}
			for _, m := range ms {
				if m.kept {
					if _, present := state[m.name]; !present {
						continue
					}
				}
				val, err := m.fn(state)
				if err != nil {
					return nil, err
				}
				then[m.name] = val
			}
			return then, nil
		})
	}

	currentKeys := append(sortedKeys(c.dataAt(c.to).State), "name")
	return StateDownMapping{
		Func: func(raw any) (any, error) {
			in, _ := raw.(map[string]any)
			proj := make(map[string]any, len(currentKeys))
			for _, k := range currentKeys {
				if val, ok := in[k]; ok {
					proj[k] = val
				}
			}
			at := proj
			for _, st := range steps {
				var err error
				at, err = st(at)
				if err != nil {
					return nil, err
				}
			}
			return at[member], nil
		},
	}, true
}

// method composes method args up and results down (apps/p4/plugins/things/interface-accepts.ts:306).
func (c *ifaceChain) method(member string) (MethodDownMapping, bool) {
	var args []map1
	var results []map1
	for v := c.from + 1; v <= c.to; v++ {
		st := c.step(v)
		_, exists := c.dataAt(v).Methods[member]
		removed := !exists
		changedArgs := st.Changes[member+":args"]
		changedResult := st.Changes[member+":result"]
		if !removed && !changedArgs && !changedResult {
			continue
		}
		mapping, ok := st.Mappings.Methods[member]
		if !ok {
			return MethodDownMapping{}, false
		}
		if mapping.Refuse {
			return MethodDownMapping{Refuse: true}, true
		}
		if mapping.Call != nil {
			up := composeMap1(args)
			revResults := slices.Clone(results)
			slices.Reverse(revResults)
			down := composeMap1(revResults)
			callFn := mapping.Call
			return MethodDownMapping{
				Call: func(a any, ctx any, current any) (any, error) {
					mappedArgs, err := up(a)
					if err != nil {
						return nil, err
					}
					res, err := callFn(mappedArgs, ctx, current)
					if err != nil {
						return nil, err
					}
					return down(res)
				},
			}, true
		}
		if changedArgs {
			args = append(args, mapping.Args)
		}
		if changedResult {
			results = append(results, mapping.Result)
		}
	}
	out := MethodDownMapping{}
	if len(args) > 0 {
		out.Args = composeMap1(args)
	}
	if len(results) > 0 {
		rev := slices.Clone(results)
		slices.Reverse(rev)
		out.Result = composeMap1(rev)
	}
	return out, true
}

// eventDown composes changed-event mappings from current down to from (apps/p4/plugins/things/interface-accepts.ts:329).
func (c *ifaceChain) eventDown(member string) (EventDownMapping, bool) {
	var fns []map1
	for v := c.to; v > c.from; v-- {
		if _, ok := c.dataAt(v - 1).Events[member]; !ok {
			return EventDownMapping{}, false
		}
		if !c.step(v).Changes[member+":event"] {
			continue
		}
		m := c.step(v).Mappings.Events[member]
		if m.Refuse {
			return EventDownMapping{Refuse: true}, true
		}
		fns = append(fns, m.Func)
	}
	return EventDownMapping{Func: composeMap1(fns)}, true
}

func composeMap1(fns []map1) map1 {
	if len(fns) == 0 {
		return func(v any) (any, error) { return v, nil }
	}
	if len(fns) == 1 {
		return fns[0]
	}
	copied := slices.Clone(fns)
	return func(v any) (any, error) {
		at := v
		for _, fn := range copied {
			var err error
			at, err = fn(at)
			if err != nil {
				return nil, err
			}
		}
		return at, nil
	}
}

func kindNeeds(info *KindInfo, index int, owned map[string]bool) map[string]bool {
	oldVer := info.Versions[index]
	nowVer := info.Versions[len(info.Versions)-1]
	changes := make(StepChanges)
	for _, v := range info.Versions[index+1:] {
		for ch := range v.Changes {
			changes[ch] = true
		}
	}
	needs := ComputeStepNeeds(sectionsOfKindVersion(oldVer), sectionsOfKindVersion(nowVer), changes)
	out := map[string]bool{}
	for m := range needs.State {
		if !owned[m] {
			out[m] = true
		}
	}
	for m := range needs.Methods {
		if !owned[m] {
			out[m] = true
		}
	}
	for m := range needs.Events {
		if !owned[m] {
			out[m] = true
		}
	}
	return out
}

func sectionsOfKindVersion(v KindVersion) MemberSections {
	s := make(map[string]bool, len(v.State)+1)
	for k := range v.State {
		s[k] = true
	}
	s["name"] = true
	m := make(map[string]bool, len(v.Methods))
	for k := range v.Methods {
		m[k] = true
	}
	ev := make(map[string]bool, len(v.Events))
	for k := range v.Events {
		ev[k] = true
	}
	return MemberSections{State: s, Methods: m, Events: ev}
}
