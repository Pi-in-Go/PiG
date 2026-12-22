package things

import (
	"maps"
	"slices"
	"strings"
)

// Pure access evaluation rules: tree inheritance, show/hide switches, tick grants/withholdings,
// nearest stacking, guest caps, Agents veto, owner routes, and effective tick closure.
// Ported from apps/p4/plugins/things/rules.ts.

// Audience is "agents" or "people" (apps/p4/plugins/things/rules.ts:45).
type Audience string

const (
	AudienceAgents Audience = "agents"
	AudiencePeople Audience = "people"
)

// AudienceOf returns AudienceAgents for agents/agent parties, AudiencePeople otherwise
// (apps/p4/plugins/things/rules.ts:48).
func AudienceOf(partyKind string) Audience {
	if partyKind == "agents" || partyKind == "agent" {
		return AudienceAgents
	}
	return AudiencePeople
}

// IsNamedParty reports whether partyKey names a person, group, or session agent
// (apps/p4/plugins/things/rules.ts:40).
func IsNamedParty(key string) bool {
	return strings.HasPrefix(key, "person/") || strings.HasPrefix(key, "group/") || strings.HasPrefix(key, "agent/")
}

// TickEntry is one resolved tick row as the rules read it (apps/p4/plugins/things/rules.ts:57).
type TickEntry struct {
	Thing    string
	PartyKey string
	Who      Party
	Source   Source
	Audience Audience
	Tick     string
	Gives    bool
}

// WorkspaceEntries is what is written about one workspace (apps/p4/plugins/things/rules.ts:70).
type WorkspaceEntries struct {
	Workspace   string
	Kind        string
	Name        string
	Parent      string
	ShowsThings bool
	ShowsPeople bool
	Links       map[string]string // thing -> kind
	Members     map[string]bool   // partyKey -> true
	Switches    map[string]bool   // itemKey -> shown
	Ticks       []TickEntry       // tick rows on other things
	OwnTicks    []TickEntry       // tick rows on the workspace itself
}

// ThingHere describes what one thing available in a workspace gives (apps/p4/plugins/things/rules.ts:97).
type ThingHere struct {
	Kind           string
	At             string // nearest workspace where linked
	Ticks          map[string]map[string]bool
	TakenFromNamed map[string]map[string]bool
	GroupsWithheld map[string]map[string]bool
	Vetoed         map[string]bool
}

// OwnHere is what a workspace's own thing gives here (apps/p4/plugins/things/rules.ts:117).
type OwnHere struct {
	ThingHere
	Workspace string
	Make      MakeRows
}

// WorkspaceAccess is what a workspace ends up with (apps/p4/plugins/things/rules.ts:123).
type WorkspaceAccess struct {
	Gone    bool
	Things  map[string]*ThingHere
	Present map[string]bool
	Hidden  map[string]bool
	Own     *OwnHere
}

// AboveTheRoot is what the workspace above Pi ends up with (apps/p4/plugins/things/rules.ts:183).
var AboveTheRoot = &WorkspaceAccess{
	Things:  map[string]*ThingHere{},
	Present: map[string]bool{},
	Hidden:  map[string]bool{},
}

// GoneAccess represents a missing or cut/archived workspace (apps/p4/plugins/things/rules.ts:194).
var GoneAccess = &WorkspaceAccess{
	Gone:    true,
	Things:  map[string]*ThingHere{},
	Present: map[string]bool{},
	Hidden:  map[string]bool{},
}

// KindsLookup provides kind metadata to the access rules (apps/p4/plugins/things/rules.ts:134).
type KindsLookup interface {
	TickFor(kind, tick string) (TickFor, bool)
	TicksOf(kind string) []string
	PeopleTicksOf(kind string) []string
	GivenBy(kind, tick string) map[string]bool
	VersionOf(kind string) int
	GuestsOf(kind string) []string
	StackingOf(kind string) Stacking
	InterfaceOf(kind string) string
}

// PersonGroupEntry describes one group membership of a person (apps/p4/plugins/things/rules.ts:156).
type PersonGroupEntry struct {
	PartyKey string
	Outside  bool
	Guests   bool
}

// PersonEntries holds a person's owner flag and group memberships (apps/p4/plugins/things/rules.ts:154).
type PersonEntries struct {
	Owner  bool
	Groups []PersonGroupEntry
}

// Counted describes whom a caller counts as in a workspace (apps/p4/plugins/things/rules.ts:165).
type Counted struct {
	Parties []string
	Plain   []string
	Named   string
	Guests  []string
	Agent   bool
}

// Nobody counts as nothing (apps/p4/plugins/things/rules.ts:205).
var Nobody = Counted{}

// Answer is what a caller gets for one thing or workspace they are admitted to
// (apps/p4/plugins/things/rules.ts:180).
type Answer struct {
	Kind       string   `json:"kind"`
	Version    int      `json:"version"`
	Ticks      []string `json:"ticks"`
	Depth      int      `json:"depth"`
	Name       string   `json:"name"`
	Implements string   `json:"implements"`
	Above      []string `json:"above,omitempty"`
	Makes      []string `json:"makes,omitempty"`
}

// AccessHere computes a workspace's access from its parent's access and its own entries
// (apps/p4/plugins/things/rules.ts:214).
func AccessHere(above *WorkspaceAccess, own WorkspaceEntries, kinds KindsLookup, ownThing *OwnHere) *WorkspaceAccess {
	if above == nil || above.Gone {
		return GoneAccess
	}
	return &WorkspaceAccess{
		Things:  thingsHere(above.Things, own, kinds),
		Present: partiesHere(above.Present, own),
		Hidden:  hiddenHere(above.Hidden, own),
		Own:     ownThing,
	}
}

func thingsHere(above map[string]*ThingHere, own WorkspaceEntries, kinds KindsLookup) map[string]*ThingHere {
	if own.ShowsThings && len(own.Links) == 0 && len(own.Ticks) == 0 && len(own.Switches) == 0 {
		return above
	}
	here := make(map[string]*ThingHere, len(above)+len(own.Links))
	for thing, given := range above {
		shown, hasSwitch := own.Switches[ThingItemKey(thing)]
		if (hasSwitch && shown) || (!hasSwitch && own.ShowsThings) {
			here[thing] = given
		}
	}

	giving := make(map[string][]TickEntry)
	for _, grant := range own.Ticks {
		if !grant.Gives {
			continue
		}
		if _, linked := own.Links[grant.Thing]; !linked {
			continue
		}
		giving[grant.Thing] = append(giving[grant.Thing], grant)
	}
	for thing, kind := range own.Links {
		here[thing] = linkedHere(kind, own.Workspace, giving[thing], kinds)
	}

	dropFarther(here, own, kinds)

	withholding := make(map[string][]TickEntry)
	for _, grant := range own.Ticks {
		if grant.Gives {
			continue
		}
		if _, present := here[grant.Thing]; !present {
			continue
		}
		withholding[grant.Thing] = append(withholding[grant.Thing], grant)
	}
	for thing, rows := range withholding {
		here[thing] = applyWithheld(here[thing], rows)
	}
	return here
}

// dropFarther enforces nearest stacking: a nearest-stacking kind linked here hides ancestor things
// of that kind here and below (apps/p4/plugins/things/rules.ts:273).
func dropFarther(here map[string]*ThingHere, own WorkspaceEntries, kinds KindsLookup) {
	nearest := map[string]bool{}
	for _, kind := range own.Links {
		if kinds.StackingOf(kind) == StackingNearest {
			nearest[kind] = true
		}
	}
	if len(nearest) == 0 {
		return
	}
	for thing, given := range here {
		if nearest[given.Kind] {
			if _, linkedHere := own.Links[thing]; !linkedHere {
				delete(here, thing)
			}
		}
	}
}

// OwnHereOf computes a workspace's own ThingHere + MakeRows (apps/p4/plugins/things/rules.ts:289).
func OwnHereOf(workspace string, ownTicks []TickEntry, kinds KindsLookup) *OwnHere {
	makeRows := MakeRowsOf(ownTicks)
	var giveRows, withholdRows []TickEntry
	for _, r := range ownTicks {
		if IsMakeTick(r.Tick) {
			continue
		}
		if r.Gives {
			giveRows = append(giveRows, r)
		} else {
			withholdRows = append(withholdRows, r)
		}
	}
	given := linkedHere(WorkspaceKindName, workspace, giveRows, kinds)
	if len(withholdRows) > 0 {
		given = applyWithheld(given, withholdRows)
	}
	return &OwnHere{
		ThingHere: *given,
		Workspace: workspace,
		Make:      makeRows,
	}
}

// MakeRowsOf extracts Make ticks from a workspace's own tick rows (apps/p4/plugins/things/rules.ts:333).
func MakeRowsOf(rows []TickEntry) MakeRows {
	given := make(map[string]map[string]bool)
	withheld := make(map[string]map[string]bool)
	for _, r := range rows {
		if !IsMakeTick(r.Tick) {
			continue
		}
		target := withheld
		if r.Gives {
			target = given
		}
		if target[r.PartyKey] == nil {
			target[r.PartyKey] = make(map[string]bool)
		}
		target[r.PartyKey][r.Tick] = true
	}
	return MakeRows{Given: given, Withheld: withheld}
}

// IsFor reports whether a tick for forWhom counts for a party of audience
// (apps/p4/plugins/things/rules.ts:366).
func IsFor(forWhom TickFor, ok bool, audience Audience) bool {
	if !ok {
		return false
	}
	return forWhom == TickForAll || string(forWhom) == string(audience)
}

func linkedHere(kind, at string, grants []TickEntry, kinds KindsLookup) *ThingHere {
	ticks := make(map[string]map[string]bool)
	for _, grant := range grants {
		aud, ok := kinds.TickFor(kind, grant.Tick)
		if !IsFor(aud, ok, grant.Audience) {
			continue
		}
		if ticks[grant.PartyKey] == nil {
			ticks[grant.PartyKey] = make(map[string]bool)
		}
		ticks[grant.PartyKey][grant.Tick] = true
	}
	return &ThingHere{
		Kind:           kind,
		At:             at,
		Ticks:          ticks,
		TakenFromNamed: map[string]map[string]bool{},
		GroupsWithheld: map[string]map[string]bool{},
		Vetoed:         map[string]bool{},
	}
}

func applyWithheld(given *ThingHere, rows []TickEntry) *ThingHere {
	var ticks map[string]map[string]bool
	var named map[string]map[string]bool
	var groups map[string]map[string]bool
	var vetoed map[string]bool

	for _, r := range rows {
		if strings.HasPrefix(r.PartyKey, "group/") {
			cur := given.GroupsWithheld
			if groups != nil {
				cur = groups
			}
			if !cur[r.PartyKey][r.Tick] {
				if groups == nil {
					groups = cloneNestedSet(given.GroupsWithheld)
				}
				if groups[r.PartyKey] == nil {
					groups[r.PartyKey] = make(map[string]bool)
				}
				groups[r.PartyKey][r.Tick] = true
			}
		}
		if r.PartyKey == AgentsKey {
			curV := given.Vetoed
			if vetoed != nil {
				curV = vetoed
			}
			if !curV[r.Tick] {
				if vetoed == nil {
					vetoed = maps.Clone(given.Vetoed)
					if vetoed == nil {
						vetoed = make(map[string]bool)
					}
				}
				vetoed[r.Tick] = true
			}
		}
		curT := given.Ticks
		if ticks != nil {
			curT = ticks
		}
		if curT[r.PartyKey][r.Tick] {
			if ticks == nil {
				ticks = cloneNestedSet(given.Ticks)
			}
			delete(ticks[r.PartyKey], r.Tick)
			if len(ticks[r.PartyKey]) == 0 {
				delete(ticks, r.PartyKey)
			}
		}
		if withheldFromNamed(r.PartyKey) {
			curN := given.TakenFromNamed
			if named != nil {
				curN = named
			}
			if !curN[r.PartyKey][r.Tick] {
				if named == nil {
					named = cloneNestedSet(given.TakenFromNamed)
				}
				if named[r.PartyKey] == nil {
					named[r.PartyKey] = make(map[string]bool)
				}
				named[r.PartyKey][r.Tick] = true
			}
		}
	}

	if ticks == nil && named == nil && groups == nil && vetoed == nil {
		return given
	}
	out := *given
	if ticks != nil {
		out.Ticks = ticks
	}
	if named != nil {
		out.TakenFromNamed = named
	}
	if groups != nil {
		out.GroupsWithheld = groups
	}
	if vetoed != nil {
		out.Vetoed = vetoed
	}
	return &out
}

func withheldFromNamed(partyKey string) bool {
	return strings.HasPrefix(partyKey, "person/") || strings.HasPrefix(partyKey, "agent/")
}

func cloneNestedSet(m map[string]map[string]bool) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(m))
	for k, v := range m {
		out[k] = maps.Clone(v)
	}
	return out
}

func partiesHere(above map[string]bool, own WorkspaceEntries) map[string]bool {
	if own.ShowsPeople && len(own.Members) == 0 && len(own.Switches) == 0 {
		return above
	}
	here := maps.Clone(own.Members)
	if here == nil {
		here = make(map[string]bool)
	}
	for partyKey := range above {
		shown, hasSwitch := own.Switches[PartyItemKey(partyKey)]
		if (hasSwitch && shown) || (!hasSwitch && own.ShowsPeople) {
			here[partyKey] = true
		}
	}
	return here
}

func hiddenHere(above map[string]bool, own WorkspaceEntries) map[string]bool {
	var put []string
	for person := range above {
		if own.Members[person] {
			put = append(put, person)
		}
	}
	var hides []string
	for item, shown := range own.Switches {
		if !shown && strings.HasPrefix(item, "person/") {
			pk := ItemPartyKey(item)
			if !own.Members[pk] && !above[pk] {
				hides = append(hides, pk)
			}
		}
	}
	if len(put) == 0 && len(hides) == 0 {
		return above
	}
	hidden := maps.Clone(above)
	if hidden == nil {
		hidden = make(map[string]bool)
	}
	for _, p := range put {
		delete(hidden, p)
	}
	for _, p := range hides {
		hidden[p] = true
	}
	return hidden
}

// PersonCounts computes whom a person counts as in a workspace (apps/p4/plugins/things/rules.ts:460).
func PersonCounts(access *WorkspaceAccess, personKey string, entries PersonEntries) Counted {
	if access == nil || access.Gone || access.Hidden[personKey] {
		return Nobody
	}
	self := access.Present[personKey]
	var parties, plain, guests []string
	if self {
		parties = append(parties, personKey)
		plain = append(plain, personKey)
	}
	partOfEveryone := self
	for _, g := range entries.Groups {
		if !access.Present[g.PartyKey] {
			continue
		}
		parties = append(parties, g.PartyKey)
		if !g.Outside {
			partOfEveryone = true
		}
		if !g.Guests {
			plain = append(plain, g.PartyKey)
		} else {
			guests = append(guests, g.PartyKey)
		}
	}
	// A guest's own named rows count on their own; only Everyone never reaches them.
	if len(guests) > 0 && !self {
		parties = append(parties, personKey)
		plain = append(plain, personKey)
	}
	if partOfEveryone {
		parties = append(parties, EveryoneKey)
		plain = append(plain, EveryoneKey)
	}
	if len(parties) == 0 {
		return Nobody
	}
	return Counted{
		Parties: parties,
		Plain:   plain,
		Named:   personKey,
		Guests:  guests,
		Agent:   false,
	}
}

// CountsAt checks whether any of parties is present in a workspace given its parent's access
// (apps/p4/plugins/things/rules.ts:500).
func CountsAt(
	above *WorkspaceAccess,
	showsPeople bool,
	parties []string,
	isPerson bool,
	member func(partyKey string) bool,
	shown func(partyKey string) (bool, bool),
) bool {
	if above == nil || above.Gone {
		return false
	}
	if isPerson && len(parties) > 0 {
		self := parties[0]
		s, hasSwitch := shown(self)
		if !member(self) && (above.Hidden[self] || (hasSwitch && !s)) {
			return false
		}
	}
	for _, pk := range parties {
		if member(pk) {
			return true
		}
		if above.Present[pk] {
			s, hasSwitch := shown(pk)
			if (hasSwitch && s) || (!hasSwitch && showsPeople) {
				return true
			}
		}
	}
	return false
}

// SeesPeople reports whether counted sees other workspace members (apps/p4/plugins/things/rules.ts:523).
func SeesPeople(counted Counted) bool {
	return counted.Agent || slices.Contains(counted.Parties, EveryoneKey)
}

// GetsListing reports whether workspace ticks include hide, link, or manageTicks
// (apps/p4/plugins/things/rules.ts:531).
func GetsListing(ticks []string) bool {
	return slices.Contains(ticks, TickHide) || slices.Contains(ticks, TickLink) || slices.Contains(ticks, TickManageTicks)
}

// AgentCounts computes whom a session agent counts as in a workspace (apps/p4/plugins/things/rules.ts:536).
func AgentCounts(access *WorkspaceAccess, agentKey string) Counted {
	if access == nil || access.Gone || !access.Present[agentKey] {
		return Nobody
	}
	parties := []string{agentKey, AgentsKey}
	return Counted{
		Parties: parties,
		Plain:   parties,
		Named:   agentKey,
		Agent:   true,
	}
}

// EffectiveTicks closes ticks transitively over the kind's tick-gives-tick graph
// (apps/p4/plugins/things/rules.ts:686).
func EffectiveTicks(kind string, ticks map[string]bool, kinds KindsLookup) map[string]bool {
	eff := maps.Clone(ticks)
	if eff == nil {
		eff = make(map[string]bool)
	}
	for _, t := range sortedKeys(eff) {
		for g := range kinds.GivenBy(kind, t) {
			eff[g] = true
		}
	}
	return eff
}

// EveryoneHas returns Everyone's effective ticks on given (apps/p4/plugins/things/rules.ts:580).
func EveryoneHas(given *ThingHere, kinds KindsLookup) map[string]bool {
	return EffectiveTicks(given.Kind, given.Ticks[EveryoneKey], kinds)
}

// GuestRoute computes what a Guests group gets on given, capped by EveryoneHas
// (apps/p4/plugins/things/rules.ts:589).
func GuestRoute(given *ThingHere, groupKey string, guests []string, everyone map[string]bool) map[string]bool {
	own := given.Ticks[groupKey]
	withheld := given.GroupsWithheld[groupKey]
	route := make(map[string]bool)
	for tick := range own {
		if everyone[tick] {
			route[tick] = true
		}
	}
	for _, tick := range guests {
		if !withheld[tick] && everyone[tick] {
			route[tick] = true
		}
	}
	return route
}

func tickUnion(given *ThingHere, counted Counted, guests []string, kinds KindsLookup) map[string]bool {
	var taken map[string]bool
	if counted.Named != "" {
		taken = given.TakenFromNamed[counted.Named]
	}
	union := make(map[string]bool)
	add := func(tick string) {
		if !taken[tick] && !(counted.Agent && given.Vetoed[tick]) {
			union[tick] = true
		}
	}
	for _, party := range counted.Plain {
		for tick := range given.Ticks[party] {
			add(tick)
		}
	}
	if len(counted.Guests) == 0 {
		return union
	}
	everyone := EveryoneHas(given, kinds)
	for _, grp := range counted.Guests {
		for tick := range GuestRoute(given, grp, guests, everyone) {
			add(tick)
		}
	}
	return union
}

func buildAnswer(kind string, kinds KindsLookup, ticks map[string]bool, depth int, name string) *Answer {
	closed := sortedKeys(EffectiveTicks(kind, ticks, kinds))
	return &Answer{
		Kind:       kind,
		Version:    kinds.VersionOf(kind),
		Ticks:      closed,
		Depth:      depth,
		Name:       name,
		Implements: kinds.InterfaceOf(kind),
	}
}

// AnswerOf computes a non-owner caller's answer on a thing (apps/p4/plugins/things/rules.ts:547).
// Returns nil if no tick survives (Decision 146: minimum one tick).
func AnswerOf(given *ThingHere, counted Counted, kinds KindsLookup, depth int, name string) *Answer {
	union := tickUnion(given, counted, kinds.GuestsOf(given.Kind), kinds)
	if len(union) == 0 {
		return nil
	}
	return buildAnswer(given.Kind, kinds, union, depth, name)
}

// OwnAnswerOf computes a non-owner caller's answer on a workspace's own thing
// (apps/p4/plugins/things/rules.ts:629). Any counted party is admitted even with zero ticks.
func OwnAnswerOf(own *OwnHere, counted Counted, kinds KindsLookup, guests []string, name string) *Answer {
	if len(counted.Parties) == 0 {
		return nil
	}
	return buildAnswer(own.Kind, kinds, tickUnion(&own.ThingHere, counted, guests, kinds), 0, name)
}

// OwnerAnswer computes an owner's answer on a thing: all people/all ticks minus withheld from owner's person
// (apps/p4/plugins/things/rules.ts:646).
func OwnerAnswer(kind string, kinds KindsLookup, depth int, name string, taken map[string]bool) *Answer {
	ticks := make(map[string]bool)
	for _, t := range kinds.PeopleTicksOf(kind) {
		if !taken[t] {
			ticks[t] = true
		}
	}
	if len(ticks) == 0 {
		return nil
	}
	return buildAnswer(kind, kinds, ticks, depth, name)
}

// OwnerOwnAnswer computes an owner's answer on a workspace: all workspace ticks minus withheld
// EXCEPT manageTicks which can never be withheld from an owner (apps/p4/plugins/things/rules.ts:661).
func OwnerOwnAnswer(kind string, kinds KindsLookup, name string, taken map[string]bool) *Answer {
	ticks := make(map[string]bool)
	for _, t := range kinds.PeopleTicksOf(kind) {
		if t == TickManageTicks || !taken[t] {
			ticks[t] = true
		}
	}
	return buildAnswer(kind, kinds, ticks, 0, name)
}

// SameAnswer reports whether two Answers are field-by-field equal (apps/p4/plugins/things/rules.ts:693).
func SameAnswer(a, b *Answer) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Kind == b.Kind &&
		a.Version == b.Version &&
		a.Depth == b.Depth &&
		a.Name == b.Name &&
		a.Implements == b.Implements &&
		slices.Equal(a.Ticks, b.Ticks) &&
		slices.Equal(a.Above, b.Above) &&
		slices.Equal(a.Makes, b.Makes)
}

// RegistryKindsLookup implements KindsLookup backed by registered KindInfos and OwnerHistories.
type RegistryKindsLookup struct {
	Kinds  map[string]*KindInfo
	Owners OwnerHistories
}

func (r *RegistryKindsLookup) info(kind string) *KindInfo {
	if kind == WorkspaceKindName {
		return &WorkspaceContractKindInfo
	}
	if r == nil || r.Kinds == nil {
		return nil
	}
	return r.Kinds[kind]
}

func (r *RegistryKindsLookup) TickFor(kind, tick string) (TickFor, bool) {
	return TickForOf(r.info(kind), tick)
}

func (r *RegistryKindsLookup) TicksOf(kind string) []string {
	inf := r.info(kind)
	if inf == nil {
		return nil
	}
	out := make([]string, len(inf.Ticks))
	for i, t := range inf.Ticks {
		out[i] = t.Name
	}
	slices.Sort(out)
	return out
}

func (r *RegistryKindsLookup) PeopleTicksOf(kind string) []string {
	inf := r.info(kind)
	if inf == nil {
		return nil
	}
	var out []string
	for _, t := range inf.Ticks {
		if aud, ok := inf.For[t.Name]; ok && Covers(aud, TickForPeople) {
			out = append(out, t.Name)
		}
	}
	slices.Sort(out)
	return out
}

func (r *RegistryKindsLookup) GivenBy(kind, tick string) map[string]bool {
	inf := r.info(kind)
	if inf == nil {
		return nil
	}
	closure := TickClosure(inf.Ticks)
	return closure[tick]
}

func (r *RegistryKindsLookup) VersionOf(kind string) int {
	inf := r.info(kind)
	if inf == nil || inf.Contract == nil {
		if kind == WorkspaceKindName {
			return 2
		}
		return 0
	}
	return inf.Contract.Version
}

func (r *RegistryKindsLookup) GuestsOf(kind string) []string {
	inf := r.info(kind)
	if inf == nil {
		return nil
	}
	return inf.DefaultTicks.Guests
}

func (r *RegistryKindsLookup) StackingOf(kind string) Stacking {
	inf := r.info(kind)
	if inf == nil || inf.Stacking == "" {
		return StackingAll
	}
	return inf.Stacking
}

func (r *RegistryKindsLookup) InterfaceOf(kind string) string {
	inf := r.info(kind)
	if inf == nil {
		return NoKind
	}
	return ImplementedName(inf.Interface, r.Owners)
}
