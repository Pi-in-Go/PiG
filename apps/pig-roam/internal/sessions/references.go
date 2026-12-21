package sessions

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// ReferenceTally is one count entry in a ThingReferences move-impact report
// (upstream apps/p4/plugins/sessions/references.ts:26).
type ReferenceTally struct {
	Thing ThingID
	What  contracts.MessageData
	Count int
}

// SubtreeSessions describes the moved workspace subtree passed to ThingReferences
// (upstream apps/p4/plugins/things/thing-references.ts).
type SubtreeSessions struct {
	Workspaces   map[WorkspaceID]bool
	Things       map[ThingID]bool
	ThingsOfKind map[string][]ThingID
}

const referenceKeyPageSize = 100

type namedChoiceRow struct {
	session         WorkspaceID
	agentThing      AgentThingID
	sessionDefaults SessionDefaultsID
	machine         MachineID
	provider        ProviderID
}

type namingRead struct {
	what   contracts.MessageData
	column string // "machine" | "provider"
	page   func(limit int) ([]namedChoiceRow, error)
}

type namingMatch struct {
	what  contracts.MessageData
	thing ThingID
	row   namedChoiceRow
}

// SessionChoiceReferences counts live sessions' default and per-conversation model &
// location choices in `under` that name any thing in `lostThings`, using the adaptive
// index-vs-key scan from upstream `apps/p4/plugins/sessions/references.ts:48-91`.
func SessionChoiceReferences(
	ctx context.Context,
	storeRef *host.Reference,
	lostThings []ThingID,
	under SubtreeSessions,
) ([]ReferenceTally, error) {
	if len(under.Workspaces) == 0 || len(lostThings) == 0 || storeRef == nil {
		return nil, nil
	}
	locMsg := Msg("choiceLocation")
	modMsg := Msg("choiceModel")

	thingsArg := thingIDsToAny(lostThings)
	agentByMachine, err := refQuery(storeRef, "agentChoices", "byMachine")
	if err != nil {
		return nil, err
	}
	agentByProvider, err := refQuery(storeRef, "agentChoices", "byProvider")
	if err != nil {
		return nil, err
	}
	settingByMachine, err := refQuery(storeRef, "settingChoices", "byMachine")
	if err != nil {
		return nil, err
	}
	settingByProvider, err := refQuery(storeRef, "settingChoices", "byProvider")
	if err != nil {
		return nil, err
	}

	pageNamed := func(q *host.ReferenceQuery, args *delta.JsonObject, limit int) ([]namedChoiceRow, error) {
		p, err := q.Page(args, int64(limit), ctx, contracts.QueryPageOptions{})
		if err != nil {
			return nil, err
		}
		out := make([]namedChoiceRow, 0, len(p.Items))
		for _, item := range p.Items {
			obj, ok := item.(*delta.JsonObject)
			if !ok || obj == nil {
				continue
			}
			out = append(out, namedChoiceRow{
				session:    WorkspaceID(jsonStr(obj, "session")),
				agentThing: jsonStr(obj, "agentThing"),
				machine:    MachineID(jsonStr(obj, "machine")),
				provider:   ProviderID(jsonStr(obj, "provider")),
			})
		}
		return out, nil
	}

	args := delta.JsonObjectOf("things", thingsArg)
	reads := []namingRead{
		{what: locMsg, column: "machine", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(agentByMachine, args, n) }},
		{what: modMsg, column: "provider", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(agentByProvider, args, n) }},
		{what: locMsg, column: "machine", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(settingByMachine, args, n) }},
		{what: modMsg, column: "provider", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(settingByProvider, args, n) }},
	}

	counts := newReferenceCounts()
	matches, withinBudget, err := atMostNamed(reads, len(under.Workspaces))
	if err != nil {
		return nil, err
	}
	if withinBudget {
		for _, m := range matches {
			if under.Workspaces[m.row.session] {
				counts.add(m.what, m.thing)
			}
		}
		return counts.all(), nil
	}

	// Fallback: by-key scan over subtree workspaces and their agent things.
	named := make(map[ThingID]bool, len(lostThings))
	for _, t := range lostThings {
		named[t] = true
	}
	countRow := func(r namedChoiceRow) {
		if named[ThingID(r.machine)] {
			counts.add(locMsg, ThingID(r.machine))
		}
		if named[ThingID(r.provider)] {
			counts.add(modMsg, ThingID(r.provider))
		}
	}

	wsList := make([]any, 0, len(under.Workspaces))
	for ws := range under.Workspaces {
		wsList = append(wsList, string(ws))
	}
	ofWorkspaces, err := refQuery(storeRef, "agentChoices", "ofWorkspaces")
	if err != nil {
		return nil, err
	}
	var agentThings []any
	if err := walkByKey(ctx, ofWorkspaces, delta.JsonObjectOf("workspaces", wsList), len(wsList), func(obj *delta.JsonObject) {
		r := namedChoiceRow{
			session:    WorkspaceID(jsonStr(obj, "session")),
			agentThing: jsonStr(obj, "agentThing"),
			machine:    MachineID(jsonStr(obj, "machine")),
			provider:   ProviderID(jsonStr(obj, "provider")),
		}
		countRow(r)
		agentThings = append(agentThings, r.agentThing)
	}); err != nil {
		return nil, err
	}

	if len(agentThings) > 0 {
		ofAgentThings, err := refQuery(storeRef, "settingChoices", "ofAgentThings")
		if err != nil {
			return nil, err
		}
		if err := walkByKey(ctx, ofAgentThings, delta.JsonObjectOf("agentThings", agentThings), len(agentThings), func(obj *delta.JsonObject) {
			countRow(namedChoiceRow{
				session:    WorkspaceID(jsonStr(obj, "session")),
				agentThing: jsonStr(obj, "agentThing"),
				machine:    MachineID(jsonStr(obj, "machine")),
				provider:   ProviderID(jsonStr(obj, "provider")),
			})
		}); err != nil {
			return nil, err
		}
	}
	return counts.all(), nil
}

// DefaultsChoiceReferences counts linked session defaults in `under` that name any thing
// in `lostThings`, using the adaptive index-vs-key scan from upstream
// `apps/p4/plugins/sessions/references.ts:94-125`.
func DefaultsChoiceReferences(
	ctx context.Context,
	defaultsRef *host.Reference,
	lostThings []ThingID,
	under SubtreeSessions,
) ([]ReferenceTally, error) {
	if len(under.Workspaces) == 0 || len(lostThings) == 0 || defaultsRef == nil {
		return nil, nil
	}
	defMsg := Msg("choiceDefaults")
	thingsArg := thingIDsToAny(lostThings)

	byMachine, err := refQuery(defaultsRef, "names", "byMachine")
	if err != nil {
		return nil, err
	}
	byProvider, err := refQuery(defaultsRef, "names", "byProvider")
	if err != nil {
		return nil, err
	}

	pageNamed := func(q *host.ReferenceQuery, args *delta.JsonObject, limit int) ([]namedChoiceRow, error) {
		p, err := q.Page(args, int64(limit), ctx, contracts.QueryPageOptions{})
		if err != nil {
			return nil, err
		}
		out := make([]namedChoiceRow, 0, len(p.Items))
		for _, item := range p.Items {
			obj, ok := item.(*delta.JsonObject)
			if !ok || obj == nil {
				continue
			}
			out = append(out, namedChoiceRow{
				sessionDefaults: jsonStr(obj, "sessionDefaults"),
				machine:         MachineID(jsonStr(obj, "machine")),
				provider:        ProviderID(jsonStr(obj, "provider")),
			})
		}
		return out, nil
	}

	args := delta.JsonObjectOf("things", thingsArg)
	reads := []namingRead{
		{what: defMsg, column: "machine", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(byMachine, args, n) }},
		{what: defMsg, column: "provider", page: func(n int) ([]namedChoiceRow, error) { return pageNamed(byProvider, args, n) }},
	}

	counts := newReferenceCounts()
	matches, withinBudget, err := atMostNamed(reads, len(under.Workspaces))
	if err != nil {
		return nil, err
	}
	if withinBudget {
		for _, m := range matches {
			if under.Things[ThingID(m.row.sessionDefaults)] {
				counts.add(defMsg, m.thing)
			}
		}
		return counts.all(), nil
	}

	named := make(map[ThingID]bool, len(lostThings))
	for _, t := range lostThings {
		named[t] = true
	}
	sds := under.ThingsOfKind[SessionDefaultsKind.Name]
	if len(sds) == 0 {
		return counts.all(), nil
	}
	sdArgs := make([]any, len(sds))
	for i, id := range sds {
		sdArgs[i] = string(id)
	}
	ofSD, err := refQuery(defaultsRef, "names", "ofSessionDefaults")
	if err != nil {
		return nil, err
	}
	if err := walkByKey(ctx, ofSD, delta.JsonObjectOf("sessionDefaults", sdArgs), len(sdArgs), func(obj *delta.JsonObject) {
		m := ThingID(jsonStr(obj, "machine"))
		p := ThingID(jsonStr(obj, "provider"))
		if named[m] {
			counts.add(defMsg, m)
		}
		if named[p] {
			counts.add(defMsg, p)
		}
	}); err != nil {
		return nil, err
	}
	return counts.all(), nil
}

// AllChoiceReferences combines SessionChoiceReferences and DefaultsChoiceReferences
// (upstream ThingReferences contribution `p4.sessions.choices`).
func AllChoiceReferences(
	ctx context.Context,
	agentStoreRef *host.Reference,
	defaultsStoreRef *host.Reference,
	lostThings []ThingID,
	under SubtreeSessions,
) ([]ReferenceTally, error) {
	sess, err := SessionChoiceReferences(ctx, agentStoreRef, lostThings, under)
	if err != nil {
		return nil, err
	}
	defs, err := DefaultsChoiceReferences(ctx, defaultsStoreRef, lostThings, under)
	if err != nil {
		return nil, err
	}
	return append(sess, defs...), nil
}

func atMostNamed(reads []namingRead, budget int) ([]namingMatch, bool, error) {
	var found []namingMatch
	for _, r := range reads {
		left := budget - len(found)
		items, err := r.page(left + 1)
		if err != nil {
			return nil, false, err
		}
		if len(items) > left {
			return nil, false, nil
		}
		for _, row := range items {
			var thing ThingID
			if r.column == "machine" {
				thing = ThingID(row.machine)
			} else {
				thing = ThingID(row.provider)
			}
			found = append(found, namingMatch{what: r.what, thing: thing, row: row})
		}
	}
	return found, true, nil
}

func walkByKey(
	ctx context.Context,
	q *host.ReferenceQuery,
	args *delta.JsonObject,
	listed int,
	visit func(*delta.JsonObject),
) error {
	size := referenceKeyPageSize
	if listed > size {
		size = listed
	}
	var after *string
	for {
		page, err := q.Page(args, int64(size), ctx, contracts.QueryPageOptions{After: after})
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			if obj, ok := item.(*delta.JsonObject); ok && obj != nil {
				visit(obj)
			}
		}
		if page.Next == nil || *page.Next == "" {
			break
		}
		after = page.Next
	}
	return nil
}

func thingIDsToAny(ids []ThingID) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

type referenceCounts struct {
	order  []contracts.MessageData
	byWhat map[string]map[ThingID]int
	things map[string][]ThingID
}

func newReferenceCounts() *referenceCounts {
	return &referenceCounts{
		byWhat: make(map[string]map[ThingID]int),
		things: make(map[string][]ThingID),
	}
}

func (c *referenceCounts) add(what contracts.MessageData, thing ThingID) {
	k := what.Namespace + ":" + what.Key
	m, ok := c.byWhat[k]
	if !ok {
		m = make(map[ThingID]int)
		c.byWhat[k] = m
		c.order = append(c.order, what)
	}
	if _, exists := m[thing]; !exists {
		c.things[k] = append(c.things[k], thing)
	}
	m[thing]++
}

func (c *referenceCounts) all() []ReferenceTally {
	var out []ReferenceTally
	for _, what := range c.order {
		k := what.Namespace + ":" + what.Key
		m := c.byWhat[k]
		for _, thing := range c.things[k] {
			out = append(out, ReferenceTally{
				Thing: thing,
				What:  what,
				Count: m[thing],
			})
		}
	}
	return out
}
