package things

import (
	"slices"
	"strings"
)

// Make ticks (@make:*, @make:<kind>, @make:<interface>) and creatable-kind authorization.
// Ported from apps/p4/plugins/things/makes.ts.

const (
	MakeAny    = "@make:*"
	makePrefix = "@make:"
)

// MakeTick returns "@make:<name>" (apps/p4/plugins/things/makes.ts:38).
func MakeTick(name string) string {
	return makePrefix + name
}

// IsMakeTick reports whether tick starts with "@make:" (apps/p4/plugins/things/makes.ts:43).
func IsMakeTick(tick string) bool {
	return strings.HasPrefix(tick, makePrefix)
}

// MakeTickTarget returns ("", true) for "@make:*" or (name, false) for "@make:<name>"
// (apps/p4/plugins/things/makes.ts:48).
func MakeTickTarget(tick string) (name string, isAny bool) {
	if tick == MakeAny {
		return "", true
	}
	return strings.TrimPrefix(tick, makePrefix), false
}

// MayMake reports whether makes includes kindName (apps/p4/plugins/things/makes.ts:56).
func MayMake(makes []string, kindName string) bool {
	return slices.Contains(makes, kindName)
}

// Maker is "person" or "agent" for the make ceiling (apps/p4/plugins/things/makes.ts:61).
type Maker string

const (
	MakerPerson Maker = "person"
	MakerAgent  Maker = "agent"
)

// CatalogWorkspaceKind holds the workspace kind data read by make rules.
type CatalogWorkspaceKind struct {
	Leaf   bool
	Agent  bool
	MadeIn []string
	Guests []string
}

// CatalogKind is one registered thing or workspace kind in MakeCatalog.
type CatalogKind struct {
	IsWorkspace   bool
	Name          string
	Makers        Makers
	Agents        bool // whether the kind gives agents at least one tick
	Tick          string
	InterfaceTick string // non-empty for thing kinds implementing a non-contradicting interface
	Workspace     *CatalogWorkspaceKind
}

// MakeCatalog holds the registered kinds as make rules read them (apps/p4/plugins/things/makes.ts:90).
type MakeCatalog struct {
	Kinds           []CatalogKind
	byWorkspaceKind map[string]*CatalogWorkspaceKind
	ownerMakesCache map[string][]string
}

// CatalogOf builds a MakeCatalog from registered thing kinds, workspace kinds, and interface owners
// (apps/p4/plugins/things/makes.ts:109).
func CatalogOf(
	kinds map[string]*KindInfo,
	workspaceKinds map[string]*WorkspaceKindInfo,
	owners OwnerHistories,
) *MakeCatalog {
	listed := make([]CatalogKind, 0, len(kinds)+len(workspaceKinds))
	byWS := make(map[string]*CatalogWorkspaceKind, len(workspaceKinds))

	for _, info := range kinds {
		agents := false
		for _, aud := range info.For {
			if aud != TickForPeople {
				agents = true
				break
			}
		}
		face := ImplementedName(info.Interface, owners)
		ifaceTick := ""
		if face != NoKind {
			ifaceTick = MakeTick(face)
		}
		listed = append(listed, CatalogKind{
			IsWorkspace:   false,
			Name:          info.Name,
			Makers:        info.Makers,
			Agents:        agents,
			Tick:          MakeTick(info.Name),
			InterfaceTick: ifaceTick,
		})
	}

	for _, ws := range workspaceKinds {
		cws := &CatalogWorkspaceKind{
			Leaf:   ws.Leaf,
			Agent:  ws.Agent,
			MadeIn: slices.Clone(ws.MadeIn),
			Guests: slices.Clone(ws.DefaultTicks.Guests),
		}
		byWS[ws.Name] = cws
		listed = append(listed, CatalogKind{
			IsWorkspace: true,
			Name:        ws.Name,
			Makers:      ws.Makers,
			Agents:      true,
			Tick:        MakeTick(ws.Name),
			Workspace:   cws,
		})
	}

	slices.SortFunc(listed, func(a, b CatalogKind) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})

	return &MakeCatalog{
		Kinds:           listed,
		byWorkspaceKind: byWS,
		ownerMakesCache: make(map[string][]string),
	}
}

// WorkspaceKind returns the CatalogWorkspaceKind for kindName, or nil if unregistered.
func (c *MakeCatalog) WorkspaceKind(kindName string) *CatalogWorkspaceKind {
	if c == nil {
		return nil
	}
	return c.byWorkspaceKind[kindName]
}

// OwnerMakes returns every kind the ceiling admits for people in a workspace of kind here.
func (c *MakeCatalog) OwnerMakes(here string) []string {
	if cached, ok := c.ownerMakesCache[here]; ok {
		return cached
	}
	makes := offerOf(c, here, MakerPerson, func(CatalogKind) bool { return true })
	c.ownerMakesCache[here] = makes
	return makes
}

// MakeRows holds Make ticks given and withheld per party key in a workspace
// (apps/p4/plugins/things/makes.ts:149).
type MakeRows struct {
	Given    map[string]map[string]bool
	Withheld map[string]map[string]bool
}

// SameMakeRows compares two MakeRows for equality.
func SameMakeRows(a, b MakeRows) bool {
	return sameNestedSets(a.Given, b.Given) && sameNestedSets(a.Withheld, b.Withheld)
}

func sameNestedSets(a, b map[string]map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || len(va) != len(vb) {
			return false
		}
		for t := range va {
			if !vb[t] {
				return false
			}
		}
	}
	return true
}

// MakesOf computes the sorted list of kind names a caller counted as counted may make in a workspace
// of kind here (apps/p4/plugins/things/makes.ts:180).
func MakesOf(
	rows MakeRows,
	counted Counted,
	maker Maker,
	here string,
	catalog *MakeCatalog,
	guests []string,
) []string {
	var takenFromNamed map[string]bool
	if counted.Named != "" {
		takenFromNamed = rows.Withheld[counted.Named]
	}
	var vetoed map[string]bool
	if counted.Agent {
		vetoed = rows.Withheld[AgentsKey]
	}
	everyone := rows.Given[EveryoneKey]
	everyoneWithheld := rows.Withheld[EveryoneKey]

	var guestDefaults map[string]bool
	if len(counted.Guests) > 0 && len(guests) > 0 {
		guestDefaults = make(map[string]bool, len(guests))
		for _, g := range guests {
			guestDefaults[g] = true
		}
	}

	everyoneMakes := func(kind CatalogKind) bool {
		return len(everyone) > 0 && makeCovers(everyone, kind) && !makeCovers(everyoneWithheld, kind)
	}

	guestsMake := func(kind CatalogKind) bool {
		if len(counted.Guests) == 0 || !everyoneMakes(kind) {
			return false
		}
		for _, grp := range counted.Guests {
			if makeCovers(rows.Withheld[grp], kind) {
				continue
			}
			if makeCovers(guestDefaults, kind) || makeCovers(rows.Given[grp], kind) {
				return true
			}
		}
		return false
	}

	return offerOf(catalog, here, maker, func(kind CatalogKind) bool {
		if makeCovers(takenFromNamed, kind) {
			return false
		}
		if makeCovers(vetoed, kind) {
			return false
		}
		if guestsMake(kind) {
			return true
		}
		for _, party := range counted.Plain {
			given := rows.Given[party]
			if !makeCovers(given, kind) {
				continue
			}
			if !makeCovers(rows.Withheld[party], kind) {
				return true
			}
		}
		return false
	})
}

// OwnerMakesOf returns what an owner may make in a workspace of kind here, minus Make ticks withheld
// from the owner's person (apps/p4/plugins/things/makes.ts:226).
func OwnerMakesOf(catalog *MakeCatalog, here string, taken map[string]bool) []string {
	all := catalog.OwnerMakes(here)
	if len(taken) == 0 {
		return slices.Clone(all)
	}
	offered := make(map[string]bool, len(all))
	for _, k := range all {
		offered[k] = true
	}
	var out []string
	for _, kind := range catalog.Kinds {
		if offered[kind.Name] && !makeCovers(taken, kind) {
			out = append(out, kind.Name)
		}
	}
	return out
}

func makeCovers(ticks map[string]bool, kind CatalogKind) bool {
	if len(ticks) == 0 {
		return false
	}
	if ticks[MakeAny] || ticks[kind.Tick] {
		return true
	}
	return !kind.IsWorkspace && kind.InterfaceTick != "" && ticks[kind.InterfaceTick]
}

func offerOf(catalog *MakeCatalog, here string, maker Maker, offered func(CatalogKind) bool) []string {
	if catalog == nil {
		return nil
	}
	wsKind := catalog.WorkspaceKind(here)
	holdsWorkspaces := wsKind != nil && !wsKind.Leaf
	var makes []string
	for _, kind := range catalog.Kinds {
		if !admitsMaker(kind.Makers, maker) || (maker == MakerAgent && !kind.Agents) {
			continue
		}
		if kind.IsWorkspace {
			if !holdsWorkspaces {
				continue
			}
			if kind.Workspace.MadeIn != nil && !slices.Contains(kind.Workspace.MadeIn, here) {
				continue
			}
		}
		if offered(kind) {
			makes = append(makes, kind.Name)
		}
	}
	return makes
}

func admitsMaker(makers Makers, maker Maker) bool {
	return makers == MakersAnyone || (makers == MakersPeople && maker == MakerPerson)
}

// SameMakes reports whether two sorted Makes slices are equal.
func SameMakes(a, b []string) bool {
	return slices.Equal(a, b)
}
