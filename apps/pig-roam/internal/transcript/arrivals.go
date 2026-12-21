package transcript

// Which tool calls ended while a transcript watched (apps/p4/plugins/transcript/arrivals.ts): a call of a tool the
// cards ask about, in a top-level call the transcript saw running (its live slot not done yet), that ends without
// error is told to its tool's card once. A top-level call ends with its result entry (its error flag). A script's
// calls take milliseconds, so the transcript may never see one run: each is told when it first shows ended (its
// slot's summary), or, when it never showed, by its line in its script's result (details.calls, its arguments a cut
// text), with its last details seen, if any. What had ended when the transcript came is never told.

import (
	"encoding/json"
	"fmt"
	"sort"
)

type arrivalsRunning struct {
	args    JSONObject
	details any
}

type arrivalsWatched struct {
	name    string
	details any
	told    map[string]struct{}
	running map[string]arrivalsRunning
}

// Arrivals tracks one conversation's running calls and notifies tell once for each wanted call that ends without error.
type Arrivals struct {
	session   string
	wanted    func(tool string) bool
	tell      func(call ArrivedCall)
	watched   map[string]*arrivalsWatched
	refs      map[string]*CallRef
	started   bool
	hasNewest bool
	newest    int64
}

// NewArrivals creates an Arrivals tracker for session.
func NewArrivals(session string, wanted func(tool string) bool, tell func(call ArrivedCall)) *Arrivals {
	return &Arrivals{
		session: session,
		wanted:  wanted,
		tell:    tell,
		watched: make(map[string]*arrivalsWatched),
		refs:    make(map[string]*CallRef),
	}
}

// Refs sets the current committed calls by call id, used to resolve top-level arguments and turn authors.
func (a *Arrivals) Refs(refs map[string]*CallRef) {
	if refs == nil {
		a.refs = make(map[string]*CallRef)
		return
	}
	a.refs = refs
}

// Live updates the tracker with the current live slots and nested script slots.
func (a *Arrivals) Live(slots map[string]*LiveSlot, nested map[string][]*LiveNestedSlot) {
	for id, slot := range slots {
		if slot == nil {
			continue
		}
		watched := a.watched[id]
		if watched == nil && slot.Status != "done" {
			// A script running when the transcript came: its calls ended by then ended before it, never told.
			told := make(map[string]struct{})
			if !a.started {
				for _, each := range nested[id] {
					if each != nil && each.Summary != nil {
						told[each.CallID] = struct{}{}
					}
				}
			}
			a.watched[id] = &arrivalsWatched{
				name:    slot.Name,
				details: slot.Details,
				told:    told,
				running: make(map[string]arrivalsRunning),
			}
		} else if watched != nil {
			watched.details = slot.Details
		}
	}
	a.started = true

	// Its slot gone: its result came first (read in Items), or it ended without one.
	for id := range a.watched {
		if _, ok := slots[id]; !ok {
			delete(a.watched, id)
		}
	}

	if len(nested) == 0 {
		return
	}
	parents := make([]string, 0, len(nested))
	for parent := range nested {
		parents = append(parents, parent)
	}
	sort.Strings(parents)
	for _, parent := range parents {
		watched := a.watched[parent]
		if watched == nil {
			continue
		}
		for _, slot := range nested[parent] {
			if slot != nil && a.wanted(slot.Name) {
				a.nestedSlot(slot, parent, watched)
			}
		}
	}
}

// Items inspects the transcript's items; entries newer than those previously seen end the calls whose results they are.
func (a *Arrivals) Items(items []TranscriptItem) {
	var fresh []*EntryRecord
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		if item.Kind != ItemEntry || item.Entry == nil {
			continue
		}
		if a.hasNewest && item.Entry.ID <= a.newest {
			break
		}
		fresh = append(fresh, item.Entry)
	}
	if len(fresh) == 0 {
		return
	}
	a.newest = fresh[0].ID
	a.hasNewest = true
	if len(a.watched) == 0 {
		return
	}
	for i := len(fresh) - 1; i >= 0; i-- {
		if fresh[i].Kind == KindToolResult {
			a.result(fresh[i])
		}
	}
}

func (a *Arrivals) nestedSlot(slot *LiveNestedSlot, parent string, watched *arrivalsWatched) {
	if _, already := watched.told[slot.CallID]; already {
		return
	}
	if slot.Summary == nil {
		watched.running[slot.CallID] = arrivalsRunning{args: slot.Arguments, details: slot.Details}
		return
	}
	watched.told[slot.CallID] = struct{}{}
	delete(watched.running, slot.CallID)
	if !slot.Summary.IsError {
		args := slot.Arguments
		if args == nil {
			args = JSONObject{}
		}
		a.end(slot.Name, args, slot.Details, parent)
	}
}

func (a *Arrivals) result(entry *EntryRecord) {
	msg := entry.First()
	if msg == nil {
		return
	}
	id := Str(msg["toolCallId"])
	if id == "" {
		return
	}
	watched := a.watched[id]
	if watched == nil {
		return
	}
	delete(a.watched, id)

	isErr, _ := msg["isError"].(bool)
	if a.wanted(watched.name) && !isErr {
		args := JSONObject{}
		if ref := a.refs[id]; ref != nil && ref.Args != nil {
			args = ref.Args
		}
		details := msg["details"]
		if details == nil {
			details = watched.details
		}
		a.end(watched.name, args, details, id)
	}
	if Str(msg["toolName"]) != CodemodeTool {
		return
	}
	listed, ok := cardsListedCalls(msg["details"])
	if !ok {
		return
	}
	for _, each := range listed {
		callID := fmt.Sprintf("%s/c%d", id, each.id)
		if each.status != "ok" || !a.wanted(each.name) {
			continue
		}
		if _, already := watched.told[callID]; already {
			continue
		}
		if seen, ok := watched.running[callID]; ok {
			args := seen.args
			if args == nil {
				args = arrivalsArgumentsOf(each.args)
			}
			a.end(each.name, args, seen.details, id)
		} else {
			a.end(each.name, arrivalsArgumentsOf(each.args), nil, id)
		}
	}
}

func (a *Arrivals) end(name string, args JSONObject, details any, topLevel string) {
	var turn *InputAuthor
	if ref := a.refs[topLevel]; ref != nil {
		turn = ref.Turn
	}
	a.tell(ArrivedCall{
		Name:    name,
		Session: a.session,
		Args:    args,
		Details: details,
		Turn:    turn,
	})
}

// arrivalsArgumentsOf parses a listed call's cut JSON arguments into a JSONObject, returning an empty map when cut short.
func arrivalsArgumentsOf(text string) JSONObject {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err == nil {
		if obj, ok := raw.(map[string]any); ok && obj != nil {
			return obj
		}
	}
	return JSONObject{}
}
