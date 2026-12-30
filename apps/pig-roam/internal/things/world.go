package things

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/chord/sqlite"
	"github.com/google/uuid"
)

// World is the in-memory live capability graph backed by the 18 SQLite tables.
// Every mutation commits atomically to SQLite and refreshes the in-memory state + drops affected memos.
// Ported from apps/p4/plugins/things/store.ts, world.ts, tree.ts, ticks.ts, people.ts,
// placement.ts, my-marks.ts, invites.ts, archive.ts, cleanup.ts, secret-records.ts, and presence-paths.ts.

// MarkSpec declares a per-person mark schema, fallback, and monotonicity (apps/p4/plugins/things/marks.ts).
type MarkSpec struct {
	Name     string
	Fallback any
	Rises    bool
	Validate func(v any) error
}

// KindHookSet holds lifecycle hooks for a registered thing or workspace kind.
type KindHookSet struct {
	Making        func(thingID string, workspace string, input any) error
	Made          func(thingID string, workspace string) error
	Deleted       func(thingID string) error
	WorkspaceGone func(workspaceID string) error
}

// SelectionSpec describes a registered Selection query (apps/p4/plugins/things/selection-spec.ts).
type SelectionSpec struct {
	Name       string
	Rows       *SelectionRowsSelector
	ThingKinds []string // legacy/shorthand: empty means all kinds
	Interface  string   // legacy/shorthand: optional interface filter
	Depth      string   // "here", "below", "everything"
	Where      *SelectionWhere
	Sort       []SelectionSortKey
	Group      string // "" | "where" | "kind"
	OwnersOnly bool
}

// StoreConfig configures a new World/Store instance.
type StoreConfig struct {
	Now   func() int64 // epoch ms clock; defaults to time.Now().UnixMilli()
	Clock *WorldClock  // optional WorldClock for SelectionView time-window expiries
	// MachineUser is the account the server runs as. It names the owner made at the first start.
	MachineUser string
}

// World owns the SQLite database, registered kinds/marks/hooks/selections, and in-memory live caches + access memos.
type World struct {
	mu sync.RWMutex
	db sqlite.SqliteDatabase

	now func() int64

	// Registries.
	kinds          map[string]*KindInfo
	workspaceKinds map[string]*WorkspaceKindInfo
	interfaceOwner OwnerHistories
	marks          map[string]*MarkSpec
	hooks          map[string]*KindHookSet
	selections     map[string]*SelectionSpec
	signOutHooks   []func(personID string) error
	refReporters   []ReferenceReporter

	// Derived catalog & lookup.
	lookup  *RegistryKindsLookup
	catalog *MakeCatalog

	// Live in-memory tables (archivedAt == 0).
	piID             string
	ownerID          string
	persons          map[string]*PersonRow
	groups           map[string]*GroupRow
	groupMembers     map[string]map[string]map[string]*GroupMemberRow // group -> person -> sourceKey -> row
	things           map[string]*ThingRow
	workspaces       map[string]*WorkspaceRow
	links            map[string]map[string]*LinkRow            // workspace -> thing -> row
	workspaceMembers map[string]map[string]*WorkspaceMemberRow // workspace -> partyKey -> row
	switches         map[string]map[string]*SwitchRow          // workspace -> itemKey -> row
	ticks            map[string][]*TickRow                     // workspace -> rows
	markRows         map[string]map[string]map[string]*MarkRow // person -> row -> mark -> row
	homeApp          string

	// Access memos (workspace -> *WorkspaceAccess). Cleared on commit.
	accessMemo map[string]*WorkspaceAccess
	// Open Selection views & expiry heap.
	openViews map[string]*SelectionView
	expiries  *Expiries[string, ViewCandidate]

	// Background job callbacks / queue.
	pendingJobs             []JobRecord
	pendingWorkspaceChanges []WorkspaceChange
}

// JobRecord represents a durable background job enqueued by a commit (the 6 upstream jobs).
type JobRecord struct {
	Kind    string // p4.things.retire, p4.things.making, p4.things.made, p4.things.remove, p4.things.gone, p4.things.sign-out
	Payload map[string]any
}

// The 6 upstream durable job names.
const (
	JobRetire  = "p4.things.retire"
	JobMaking  = "p4.things.making"
	JobMade    = "p4.things.made"
	JobRemove  = "p4.things.remove"
	JobGone    = "p4.things.gone"
	JobSignOut = "p4.things.sign-out"
)

// OpenWorld opens a SQLite-backed Things World at path (or ":memory:"), applies migrations,
// seeds Pi and the machine owner on first start, and loads all live rows into memory.
func OpenWorld(path string, cfg ...StoreConfig) (*World, error) {
	db, err := OpenSQLite(path)
	if err != nil {
		return nil, err
	}
	w, err := NewWorldFromDB(db, cfg...)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return w, nil
}

// NewWorldFromDB initializes a World over an already-open SqliteDatabase (applying migrations if needed).
func NewWorldFromDB(db sqlite.SqliteDatabase, cfg ...StoreConfig) (*World, error) {
	if err := ApplyMigrations(db); err != nil {
		return nil, err
	}
	clock := SystemClock()
	if len(cfg) > 0 && cfg[0].Clock != nil {
		clock = *cfg[0].Clock
	}
	nowFn := clock.Now
	if len(cfg) > 0 && cfg[0].Now != nil {
		nowFn = cfg[0].Now
		clock.Now = nowFn
	}

	w := &World{
		db:               db,
		now:              nowFn,
		kinds:            make(map[string]*KindInfo),
		workspaceKinds:   DefaultWorkspaceKinds(),
		interfaceOwner:   make(OwnerHistories),
		marks:            make(map[string]*MarkSpec),
		hooks:            make(map[string]*KindHookSet),
		selections:       make(map[string]*SelectionSpec),
		persons:          make(map[string]*PersonRow),
		groups:           make(map[string]*GroupRow),
		groupMembers:     make(map[string]map[string]map[string]*GroupMemberRow),
		things:           make(map[string]*ThingRow),
		workspaces:       make(map[string]*WorkspaceRow),
		links:            make(map[string]map[string]*LinkRow),
		workspaceMembers: make(map[string]map[string]*WorkspaceMemberRow),
		switches:         make(map[string]map[string]*SwitchRow),
		ticks:            make(map[string][]*TickRow),
		markRows:         make(map[string]map[string]map[string]*MarkRow),
		accessMemo:       make(map[string]*WorkspaceAccess),
		openViews:        make(map[string]*SelectionView),
	}
	w.expiries = NewExpiries[string, ViewCandidate](clock, w.handleExpiredCandidates, nil)
	w.rebuildCatalogLocked()

	machineUser := ""
	if len(cfg) > 0 {
		machineUser = cfg[0].MachineUser
	}
	if err := w.ensureFirstStart(ownerNameOf(machineUser)); err != nil {
		return nil, err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

// Close closes the underlying SQLite database.
func (w *World) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.expiries != nil {
		w.expiries.Close()
	}
	return w.db.Close()
}

// DB returns the underlying SqliteDatabase.
func (w *World) DB() sqlite.SqliteDatabase { return w.db }

// Pi returns the root Pi workspace ID.
func (w *World) Pi() string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.piID
}

// MachineOwner returns the machine owner's person ID.
func (w *World) MachineOwner() string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.ownerID
}

// IsOwner reports whether personID is an active owner in the World.
func (w *World) IsOwner(personID string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	p := w.persons[personID]
	return p != nil && p.Owner
}

// DrainJobs returns and clears the list of background jobs enqueued by commits.
func (w *World) DrainJobs() []JobRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.pendingJobs
	w.pendingJobs = nil
	return out
}

// RegisterKind registers a ThingKind and optional lifecycle hooks.
func (w *World) RegisterKind(kind *ThingKind, hooks ...*KindHookSet) {
	w.mu.Lock()
	defer w.mu.Unlock()
	info := kind.Info
	w.kinds[kind.Name] = &info
	if len(hooks) > 0 && hooks[0] != nil {
		w.hooks[kind.Name] = hooks[0]
	}
	w.rebuildCatalogLocked()
	w.invalidateMemosLocked()
}

// RegisterWorkspaceKind registers a WorkspaceKindInfo.
func (w *World) RegisterWorkspaceKind(ws *WorkspaceKindInfo) {
	w.mu.Lock()
	defer w.mu.Unlock()
	copied := *ws
	w.workspaceKinds[ws.Name] = &copied
	w.rebuildCatalogLocked()
	w.invalidateMemosLocked()
}

// RegisterInterfaceOwner registers an interface's version history.
func (w *World) RegisterInterfaceOwner(iface *ThingInterface) {
	w.mu.Lock()
	defer w.mu.Unlock()
	hist := HistoryOf(iface)
	ids := make([]InterfaceIdentity, len(hist))
	for i, v := range hist {
		ids[i] = v.Identity
	}
	w.interfaceOwner[iface.Name] = ids
	w.rebuildCatalogLocked()
	w.invalidateMemosLocked()
}

// RegisterMark registers a per-person mark specification.
func (w *World) RegisterMark(spec *MarkSpec) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.marks[spec.Name] = spec
}

// RegisterSelection registers a Selection query specification.
func (w *World) RegisterSelection(spec *SelectionSpec) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.selections[spec.Name] = spec
}

// RegisterSignOut registers a callback invoked when an orphan person is removed.
func (w *World) RegisterSignOut(fn func(personID string) error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.signOutHooks = append(w.signOutHooks, fn)
}

func (w *World) rebuildCatalogLocked() {
	w.lookup = &RegistryKindsLookup{
		Kinds:  w.kinds,
		Owners: w.interfaceOwner,
	}
	w.catalog = CatalogOf(w.kinds, w.workspaceKinds, w.interfaceOwner)
}

func (w *World) invalidateMemosLocked() {
	clear(w.accessMemo)
}

const unnamedOwner = "Owner"

// ownerNameOf returns the owner's first name: the account with a capital (upstream people.ts ensureOwner).
func ownerNameOf(user string) string {
	first, size := utf8.DecodeRuneInString(user)
	if size == 0 {
		return unnamedOwner
	}
	return string(unicode.ToUpper(first)) + user[size:]
}

func (w *World) ensureFirstStart(ownerName string) error {
	return w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		// Check Pi workspace.
		piRow, err := tx.Get(`SELECT "workspace" FROM "p4.things.workspaces" WHERE "parent" = ? AND "archivedAt" = 0 LIMIT 1`, NoParent)
		if err != nil {
			return err
		}
		now := w.now()
		thingsSrc := ThingsPluginSource()
		srcJSON, _ := json.Marshal(thingsSrc)
		srcKey := SourceKey(thingsSrc)
		if piRow == nil {
			piID := uuid.NewString()
			if err := tx.Run(
				`INSERT INTO "p4.things.workspaces" ("workspace","kind","name","sort","view","madeBy","madeByKey","madeAt","parent","showsThings","showsPeople","pathText","touchedAt","attention","summary","summaryVersion","archivedAt","archived") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,0)`,
				piID, WorkspaceKindPi, "PiG Roam", FoldName("PiG Roam"), NoView, string(srcJSON), srcKey, now, NoParent, int64(1), int64(1), piID+"/", now, string(AttentionNone), "null", int64(0),
			); err != nil {
				return err
			}
			w.piID = piID
		} else {
			w.piID = piRow["workspace"].(string)
		}

		// Check machine owner.
		ownerRow, err := tx.Get(`SELECT "person" FROM "p4.things.owner" WHERE "mark" = 'owner'`)
		if err != nil {
			return err
		}
		if ownerRow == nil {
			ownerID := uuid.NewString()
			if err := tx.Run(
				`INSERT INTO "p4.things.persons" ("person","name","owner","madeBy","madeByKey") VALUES (?,?,1,?,?)`,
				ownerID, ownerName, string(srcJSON), srcKey,
			); err != nil {
				return err
			}
			if err := tx.Run(`INSERT INTO "p4.things.owner" ("mark","person") VALUES ('owner', ?)`, ownerID); err != nil {
				return err
			}
			// Put owner in Pi.
			ownerParty := PersonParty(ownerID)
			partyJSON, _ := json.Marshal(ownerParty)
			if err := tx.Run(
				`INSERT INTO "p4.things.workspace-members" ("workspace","partyKey","party","source","sourceKey","archivedAt") VALUES (?,?,?,?,?,0)`,
				w.piID, PartyKey(ownerParty), string(partyJSON), string(srcJSON), srcKey,
			); err != nil {
				return err
			}
			w.ownerID = ownerID
		} else {
			w.ownerID = ownerRow["person"].(string)
			// Stores made before the owner had a name hold the placeholder.
			if ownerName != unnamedOwner {
				return tx.Run(`UPDATE "p4.things.persons" SET "name" = ? WHERE "person" = ? AND "name" = ?`, ownerName, w.ownerID, unnamedOwner)
			}
		}
		return nil
	})
}

func (w *World) reloadLiveLocked() error {
	clear(w.persons)
	clear(w.groups)
	clear(w.groupMembers)
	clear(w.things)
	clear(w.workspaces)
	clear(w.links)
	clear(w.workspaceMembers)
	clear(w.switches)
	clear(w.ticks)
	clear(w.markRows)
	clear(w.accessMemo)

	// Persons
	rows, err := w.db.All(`SELECT "person","name","owner","madeBy","madeByKey" FROM "p4.things.persons"`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var src Source
		_ = json.Unmarshal([]byte(r["madeBy"].(string)), &src)
		p := &PersonRow{
			Person:    r["person"].(string),
			Name:      r["name"].(string),
			Owner:     r["owner"].(int64) != 0,
			MadeBy:    src,
			MadeByKey: r["madeByKey"].(string),
		}
		w.persons[p.Person] = p
	}

	// Groups
	rows, err = w.db.All(`SELECT "group","name","managedBy","managedByKey","outside" FROM "p4.things.groups"`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var mb ManagedBy
		_ = json.Unmarshal([]byte(r["managedBy"].(string)), &mb)
		g := &GroupRow{
			Group:        r["group"].(string),
			Name:         r["name"].(string),
			ManagedBy:    mb,
			ManagedByKey: r["managedByKey"].(string),
			Outside:      r["outside"].(int64) != 0,
		}
		w.groups[g.Group] = g
	}

	// Group members
	rows, err = w.db.All(`SELECT "group","person","source","sourceKey" FROM "p4.things.group-members"`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var src Source
		_ = json.Unmarshal([]byte(r["source"].(string)), &src)
		gm := &GroupMemberRow{
			Group:     r["group"].(string),
			Person:    r["person"].(string),
			Source:    src,
			SourceKey: r["sourceKey"].(string),
		}
		if w.groupMembers[gm.Group] == nil {
			w.groupMembers[gm.Group] = make(map[string]map[string]*GroupMemberRow)
		}
		if w.groupMembers[gm.Group][gm.Person] == nil {
			w.groupMembers[gm.Group][gm.Person] = make(map[string]*GroupMemberRow)
		}
		w.groupMembers[gm.Group][gm.Person][gm.SourceKey] = gm
	}

	// Things (live)
	rows, err = w.db.All(`SELECT "thing","kind","name","view","madeBy","madeByKey","madeAt","linkCount","fixed","touchedAt","attention","summary","summaryVersion","archivedAt" FROM "p4.things.things" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var src Source
		_ = json.Unmarshal([]byte(r["madeBy"].(string)), &src)
		var sum any
		_ = json.Unmarshal([]byte(r["summary"].(string)), &sum)
		th := &ThingRow{
			Thing:          r["thing"].(string),
			Kind:           r["kind"].(string),
			Name:           r["name"].(string),
			View:           r["view"].(string),
			MadeBy:         src,
			MadeByKey:      r["madeByKey"].(string),
			MadeAt:         r["madeAt"].(int64),
			LinkCount:      r["linkCount"].(int64),
			Fixed:          r["fixed"].(int64) != 0,
			TouchedAt:      r["touchedAt"].(int64),
			Attention:      Attention(r["attention"].(string)),
			Summary:        sum,
			SummaryVersion: r["summaryVersion"].(int64),
			ArchivedAt:     r["archivedAt"].(int64),
		}
		w.things[th.Thing] = th
	}

	// Workspaces (live)
	rows, err = w.db.All(`SELECT "workspace","kind","name","sort","view","madeBy","madeByKey","madeAt","parent","showsThings","showsPeople","pathText","touchedAt","attention","summary","summaryVersion","archivedAt","archived" FROM "p4.things.workspaces" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var src Source
		_ = json.Unmarshal([]byte(r["madeBy"].(string)), &src)
		var sum any
		_ = json.Unmarshal([]byte(r["summary"].(string)), &sum)
		ws := &WorkspaceRow{
			Workspace:      r["workspace"].(string),
			Kind:           r["kind"].(string),
			Name:           r["name"].(string),
			Sort:           r["sort"].(string),
			View:           r["view"].(string),
			MadeBy:         src,
			MadeByKey:      r["madeByKey"].(string),
			MadeAt:         r["madeAt"].(int64),
			Parent:         r["parent"].(string),
			ShowsThings:    r["showsThings"].(int64) != 0,
			ShowsPeople:    r["showsPeople"].(int64) != 0,
			PathText:       r["pathText"].(string),
			TouchedAt:      r["touchedAt"].(int64),
			Attention:      Attention(r["attention"].(string)),
			Summary:        sum,
			SummaryVersion: r["summaryVersion"].(int64),
			ArchivedAt:     r["archivedAt"].(int64),
			Archived:       r["archived"].(int64) != 0,
		}
		w.workspaces[ws.Workspace] = ws
	}

	// Links (live)
	rows, err = w.db.All(`SELECT "workspace","thing","kind","archivedAt" FROM "p4.things.links" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		lk := &LinkRow{
			Workspace:  r["workspace"].(string),
			Thing:      r["thing"].(string),
			Kind:       r["kind"].(string),
			ArchivedAt: r["archivedAt"].(int64),
		}
		if w.links[lk.Workspace] == nil {
			w.links[lk.Workspace] = make(map[string]*LinkRow)
		}
		w.links[lk.Workspace][lk.Thing] = lk
	}

	// Workspace members (live)
	rows, err = w.db.All(`SELECT "workspace","partyKey","party","source","sourceKey","archivedAt" FROM "p4.things.workspace-members" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var p Party
		var s Source
		_ = json.Unmarshal([]byte(r["party"].(string)), &p)
		_ = json.Unmarshal([]byte(r["source"].(string)), &s)
		wm := &WorkspaceMemberRow{
			Workspace:  r["workspace"].(string),
			PartyKey:   r["partyKey"].(string),
			Party:      p,
			Source:     s,
			SourceKey:  r["sourceKey"].(string),
			ArchivedAt: r["archivedAt"].(int64),
		}
		if w.workspaceMembers[wm.Workspace] == nil {
			w.workspaceMembers[wm.Workspace] = make(map[string]*WorkspaceMemberRow)
		}
		w.workspaceMembers[wm.Workspace][wm.PartyKey] = wm
	}

	// Switches (live)
	rows, err = w.db.All(`SELECT "workspace","itemKey","item","shown","archivedAt" FROM "p4.things.switches" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var it Item
		_ = json.Unmarshal([]byte(r["item"].(string)), &it)
		sw := &SwitchRow{
			Workspace:  r["workspace"].(string),
			ItemKey:    r["itemKey"].(string),
			Item:       it,
			Shown:      r["shown"].(int64) != 0,
			ArchivedAt: r["archivedAt"].(int64),
		}
		if w.switches[sw.Workspace] == nil {
			w.switches[sw.Workspace] = make(map[string]*SwitchRow)
		}
		w.switches[sw.Workspace][sw.ItemKey] = sw
	}

	// Ticks (live)
	rows, err = w.db.All(`SELECT "workspace","thing","kind","partyKey","party","tick","gives","version","source","sourceKey","archivedAt" FROM "p4.things.ticks" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var p Party
		var s Source
		_ = json.Unmarshal([]byte(r["party"].(string)), &p)
		_ = json.Unmarshal([]byte(r["source"].(string)), &s)
		tr := &TickRow{
			Workspace:  r["workspace"].(string),
			Thing:      r["thing"].(string),
			Kind:       r["kind"].(string),
			PartyKey:   r["partyKey"].(string),
			Party:      p,
			Tick:       r["tick"].(string),
			Gives:      r["gives"].(int64) != 0,
			Version:    r["version"].(int64),
			Source:     s,
			SourceKey:  r["sourceKey"].(string),
			ArchivedAt: r["archivedAt"].(int64),
		}
		w.ticks[tr.Workspace] = append(w.ticks[tr.Workspace], tr)
	}

	// Marks (live)
	rows, err = w.db.All(`SELECT "person","row","mark","value","archivedAt" FROM "p4.things.marks" WHERE "archivedAt" = 0`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		var val any
		_ = json.Unmarshal([]byte(r["value"].(string)), &val)
		mk := &MarkRow{
			Person:     r["person"].(string),
			Row:        r["row"].(string),
			Mark:       r["mark"].(string),
			Value:      val,
			ArchivedAt: r["archivedAt"].(int64),
		}
		if w.markRows[mk.Person] == nil {
			w.markRows[mk.Person] = make(map[string]map[string]*MarkRow)
		}
		if w.markRows[mk.Person][mk.Row] == nil {
			w.markRows[mk.Person][mk.Row] = make(map[string]*MarkRow)
		}
		w.markRows[mk.Person][mk.Row][mk.Mark] = mk
	}

	// Home mark
	homeRow, err := w.db.Get(`SELECT "app" FROM "p4.things.home" WHERE "mark" = 'home'`)
	if err != nil {
		return err
	}
	if homeRow != nil {
		w.homeApp = homeRow["app"].(string)
	} else {
		w.homeApp = ""
	}
	w.refreshOpenViewsLocked()
	return nil
}

// accessOfLocked computes (and memoizes) WorkspaceAccess for workspace.
func (w *World) accessOfLocked(workspace string) *WorkspaceAccess {
	if workspace == NoParent {
		return AboveTheRoot
	}
	if cached, ok := w.accessMemo[workspace]; ok {
		return cached
	}
	ws, ok := w.workspaces[workspace]
	if !ok {
		return GoneAccess
	}
	above := w.accessOfLocked(ws.Parent)
	if above.Gone {
		w.accessMemo[workspace] = GoneAccess
		return GoneAccess
	}
	entries := w.entriesOfLocked(ws)
	own := OwnHereOf(ws.Workspace, entries.OwnTicks, w.lookup)
	acc := AccessHere(above, entries, w.lookup, own)
	w.accessMemo[workspace] = acc
	return acc
}

func (w *World) entriesOfLocked(ws *WorkspaceRow) WorkspaceEntries {
	links := make(map[string]string, len(w.links[ws.Workspace]))
	for thingID, lk := range w.links[ws.Workspace] {
		links[thingID] = lk.Kind
	}
	members := make(map[string]bool, len(w.workspaceMembers[ws.Workspace]))
	for pk := range w.workspaceMembers[ws.Workspace] {
		members[pk] = true
	}
	switches := make(map[string]bool, len(w.switches[ws.Workspace]))
	for ik, sw := range w.switches[ws.Workspace] {
		switches[ik] = sw.Shown
	}
	var ticks, ownTicks []TickEntry
	for _, tr := range w.ticks[ws.Workspace] {
		mappedTicks := w.mapStoredTickLocked(tr.Kind, int(tr.Version), tr.Tick)
		for _, mt := range mappedTicks {
			entry := TickEntry{
				Thing:    tr.Thing,
				PartyKey: tr.PartyKey,
				Who:      tr.Party,
				Source:   tr.Source,
				Audience: AudienceOf(tr.Party.Kind),
				Tick:     mt,
				Gives:    tr.Gives,
			}
			if tr.Thing == ws.Workspace {
				ownTicks = append(ownTicks, entry)
			} else {
				ticks = append(ticks, entry)
			}
		}
	}
	return WorkspaceEntries{
		Workspace:   ws.Workspace,
		Kind:        ws.Kind,
		Name:        ws.Name,
		Parent:      ws.Parent,
		ShowsThings: ws.ShowsThings,
		ShowsPeople: ws.ShowsPeople,
		Links:       links,
		Members:     members,
		Switches:    switches,
		Ticks:       ticks,
		OwnTicks:    ownTicks,
	}
}

func (w *World) mapStoredTickLocked(kind string, version int, tick string) []string {
	if IsMakeTick(tick) || kind == WorkspaceKindName {
		return []string{tick}
	}
	info := w.kinds[kind]
	if info == nil || info.Contract == nil {
		return []string{tick}
	}
	if version == info.Contract.Version {
		return []string{tick}
	}
	mapping := ComposeTickMapping(info.TickHistory, version, info.Contract.Version)
	if mapping == nil {
		// Unknown version fails closed (decision 177).
		return nil
	}
	return mapping[tick]
}

func (w *World) personEntriesLocked(personID string) PersonEntries {
	p := w.persons[personID]
	if p == nil {
		return PersonEntries{}
	}
	var groups []PersonGroupEntry
	for gid, byPerson := range w.groupMembers {
		if len(byPerson[personID]) == 0 {
			continue
		}
		g := w.groups[gid]
		if g == nil {
			continue
		}
		groups = append(groups, PersonGroupEntry{
			PartyKey: PartyKey(GroupParty(gid)),
			Outside:  g.Outside,
			Guests:   g.Outside && g.ManagedBy.Kind == "workspace",
		})
	}
	return PersonEntries{Owner: p.Owner, Groups: groups}
}

func (w *World) depthOfLocked(workspace, at string) int {
	depth := 0
	for cur := workspace; cur != NoParent && cur != at; {
		ws := w.workspaces[cur]
		if ws == nil {
			return depth
		}
		depth++
		cur = ws.Parent
	}
	return depth
}

// Answers computes all Answer entries for caller in workspace (the Gives contract).
func (w *World) Answers(workspace string, caller Caller) map[string]*Answer {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.answersLocked(workspace, caller)
}

func (w *World) answersLocked(workspace string, caller Caller) map[string]*Answer {
	ws := w.workspaces[workspace]
	if ws == nil {
		return map[string]*Answer{}
	}
	acc := w.accessOfLocked(workspace)
	if acc.Gone {
		return map[string]*Answer{}
	}

	out := make(map[string]*Answer)
	wsKind := w.catalog.WorkspaceKind(ws.Kind)
	var wsGuests []string
	if wsKind != nil {
		wsGuests = wsKind.Guests
	}

	switch caller.Kind {
	case "server":
		ownAns := OwnerOwnAnswer(WorkspaceKindName, w.lookup, ws.Name, nil)
		ownAns.Makes = w.catalog.OwnerMakes(ws.Kind)
		out[workspace] = ownAns
		for thingID, th := range acc.Things {
			thingRow := w.things[thingID]
			if thingRow == nil {
				continue
			}
			// Server gets all ticks (including agent-only ticks).
			allTicks := make(map[string]bool)
			for _, t := range w.lookup.TicksOf(th.Kind) {
				allTicks[t] = true
			}
			if len(allTicks) > 0 {
				out[thingID] = buildAnswer(th.Kind, w.lookup, allTicks, w.depthOfLocked(workspace, th.At), thingRow.Name)
			}
		}

	case "person":
		entries := w.personEntriesLocked(caller.Person)
		pKey := PartyKey(PersonParty(caller.Person))
		if entries.Owner {
			var takenOwn map[string]bool
			if acc.Own != nil {
				takenOwn = acc.Own.TakenFromNamed[pKey]
			}
			ownAns := OwnerOwnAnswer(WorkspaceKindName, w.lookup, ws.Name, takenOwn)
			var takenMake map[string]bool
			if acc.Own != nil {
				takenMake = acc.Own.Make.Withheld[pKey]
			}
			ownAns.Makes = OwnerMakesOf(w.catalog, ws.Kind, takenMake)
			ownAns.Above = w.abovePresentLocked(workspace, caller)
			out[workspace] = ownAns
			for thingID, th := range acc.Things {
				thingRow := w.things[thingID]
				if thingRow == nil {
					continue
				}
				ans := OwnerAnswer(th.Kind, w.lookup, w.depthOfLocked(workspace, th.At), thingRow.Name, th.TakenFromNamed[pKey])
				if ans != nil {
					out[thingID] = ans
				}
			}
			return out
		}
		counted := PersonCounts(acc, pKey, entries)
		if len(counted.Parties) == 0 {
			return out
		}
		if acc.Own != nil {
			ownAns := OwnAnswerOf(acc.Own, counted, w.lookup, wsGuests, ws.Name)
			if ownAns != nil {
				ownAns.Makes = MakesOf(acc.Own.Make, counted, MakerPerson, ws.Kind, w.catalog, wsGuests)
				ownAns.Above = w.abovePresentLocked(workspace, caller)
				out[workspace] = ownAns
			}
		}
		for thingID, th := range acc.Things {
			thingRow := w.things[thingID]
			if thingRow == nil {
				continue
			}
			if ans := AnswerOf(th, counted, w.lookup, w.depthOfLocked(workspace, th.At), thingRow.Name); ans != nil {
				out[thingID] = ans
			}
		}

	case "agent":
		aKey := PartyKey(AgentParty(caller.Session))
		counted := AgentCounts(acc, aKey)
		if len(counted.Parties) == 0 {
			return out
		}
		if acc.Own != nil {
			ownAns := OwnAnswerOf(acc.Own, counted, w.lookup, wsGuests, ws.Name)
			if ownAns != nil {
				ownAns.Makes = MakesOf(acc.Own.Make, counted, MakerAgent, ws.Kind, w.catalog, wsGuests)
				ownAns.Above = w.abovePresentLocked(workspace, caller)
				out[workspace] = ownAns
			}
		}
		for thingID, th := range acc.Things {
			thingRow := w.things[thingID]
			if thingRow == nil {
				continue
			}
			if ans := AnswerOf(th, counted, w.lookup, w.depthOfLocked(workspace, th.At), thingRow.Name); ans != nil {
				out[thingID] = ans
			}
		}
	case "agents":
		counted := Counted{Parties: []string{AgentsKey}, Plain: []string{AgentsKey}, Agent: true}
		if acc.Own != nil {
			ownAns := OwnAnswerOf(acc.Own, counted, w.lookup, wsGuests, ws.Name)
			if ownAns != nil {
				ownAns.Makes = MakesOf(acc.Own.Make, counted, MakerAgent, ws.Kind, w.catalog, wsGuests)
				out[workspace] = ownAns
			}
		}
		for thingID, th := range acc.Things {
			thingRow := w.things[thingID]
			if thingRow == nil {
				continue
			}
			if ans := AnswerOf(th, counted, w.lookup, w.depthOfLocked(workspace, th.At), thingRow.Name); ans != nil {
				out[thingID] = ans
			}
		}
	}
	return out
}

func (w *World) abovePresentLocked(workspace string, caller Caller) []string {
	ws := w.workspaces[workspace]
	if ws == nil {
		return nil
	}
	var above []string
	for cur := ws.Parent; cur != NoParent; {
		parent := w.workspaces[cur]
		if parent == nil {
			break
		}
		if w.isPresentLocked(cur, caller) {
			above = append(above, cur)
		}
		cur = parent.Parent
	}
	return above
}

func (w *World) isPresentLocked(workspace string, caller Caller) bool {
	acc := w.accessOfLocked(workspace)
	if acc.Gone {
		return false
	}
	switch caller.Kind {
	case "server":
		return true
	case "person":
		entries := w.personEntriesLocked(caller.Person)
		if entries.Owner {
			return true
		}
		return len(PersonCounts(acc, PartyKey(PersonParty(caller.Person)), entries).Parties) > 0
	case "agent":
		return len(AgentCounts(acc, PartyKey(AgentParty(caller.Session))).Parties) > 0
	default:
		return false
	}
}

// isMemberLocked reports whether caller is present in workspace as more than a guest.
func (w *World) isMemberLocked(workspace string, caller Caller) bool {
	if caller.Kind != "person" {
		return w.isPresentLocked(workspace, caller)
	}
	acc := w.accessOfLocked(workspace)
	if acc.Gone {
		return false
	}
	entries := w.personEntriesLocked(caller.Person)
	if entries.Owner {
		return true
	}
	own := PartyKey(PersonParty(caller.Person))
	if acc.Hidden[own] {
		return false
	}
	return acc.Present[own] || slices.ContainsFunc(entries.Groups, func(g PersonGroupEntry) bool { return !g.Guests && acc.Present[g.PartyKey] })
}

// OnPath reports whether workspace is on a path from Pi to any workspace where caller is present
// (inert ancestors: apps/p4/plugins/things/presence-paths.ts).
func (w *World) OnPath(workspace string, caller Caller) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.onPathLocked(workspace, caller)
}

func (w *World) onPathLocked(workspace string, caller Caller) bool {
	ws := w.workspaces[workspace]
	if ws == nil {
		return false
	}
	if w.isPresentLocked(workspace, caller) {
		return true
	}
	prefix := ws.PathText
	for id, candidate := range w.workspaces {
		if id == workspace {
			continue
		}
		if strings.HasPrefix(candidate.PathText, prefix) && w.isPresentLocked(id, caller) {
			return true
		}
	}
	return false
}

// GroupAccess returns "change", "see", or "none" for caller on groupID
// (apps/p4/plugins/things/access-rules.ts:335).
func (w *World) GroupAccess(groupID string, caller Caller) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.groupAccessLocked(groupID, caller)
}

func (w *World) groupAccessLocked(groupID string, caller Caller) string {
	g := w.groups[groupID]
	if g == nil {
		return "none"
	}
	if caller.Kind == "server" {
		return "change"
	}
	if w.managesGroupLocked(g, caller) {
		return "change"
	}
	if caller.Kind == "person" {
		if p := w.persons[caller.Person]; p != nil && p.Owner {
			return "see"
		}
		if len(w.groupMembers[groupID][caller.Person]) > 0 {
			return "see"
		}
		gKey := PartyKey(GroupParty(groupID))
		entries := w.personEntriesLocked(caller.Person)
		pKey := PartyKey(PersonParty(caller.Person))
		for wsID := range w.workspaces {
			acc := w.accessOfLocked(wsID)
			if acc.Present[gKey] && SeesPeople(PersonCounts(acc, pKey, entries)) {
				return "see"
			}
		}
	}
	return "none"
}

func (w *World) managesGroupLocked(g *GroupRow, caller Caller) bool {
	if caller.Kind == "server" {
		return true
	}
	switch g.ManagedBy.Kind {
	case "people":
		return caller.Kind == "person" && w.persons[caller.Person] != nil && w.persons[caller.Person].Owner
	case "workspace":
		ans := w.answersLocked(g.ManagedBy.Workspace, caller)[g.ManagedBy.Workspace]
		return ans != nil && slices.Contains(ans.Ticks, TickManagePeople)
	default:
		// thing, provider, plugin: nobody over the wire.
		return false
	}
}

func (w *World) hasWorkspaceTickLocked(workspace string, caller Caller, tick string) bool {
	ans := w.answersLocked(workspace, caller)[workspace]
	return ans != nil && slices.Contains(ans.Ticks, tick)
}

func (w *World) isOnWorkspacePathLocked(workspace, ancestor string) bool {
	for at := workspace; at != NoParent; {
		ws := w.workspaces[at]
		if ws == nil {
			return false
		}
		if at == ancestor {
			return true
		}
		at = ws.Parent
	}
	return false
}

func (w *World) placementRefusalLocked(workspace, thing string, party Party, tick string, gives bool) error {
	if party.Kind == "group" {
		if g := w.groups[party.Group]; g != nil && g.ManagedBy.Kind == "workspace" {
			if !w.isOnWorkspacePathLocked(workspace, g.ManagedBy.Workspace) {
				return InvalidArgs(
					fmt.Sprintf("things: %s is managed by another workspace: not usable in %s", PartyKey(party), workspace),
					Message(MsgGroupOutsideSubtree),
				)
			}
		}
	}
	if thing != workspace {
		return nil
	}
	if gives && party.Kind == "agents" && IsManagementTick(tick) {
		return InvalidArgs(
			fmt.Sprintf("things: %s goes to a person, a group or one session's agent, never the agents", tick),
			Message(MsgManagementToNamed),
		)
	}
	if !gives && tick == TickManageTicks && party.Kind == "person" {
		if p := w.persons[party.Person]; p != nil && p.Owner {
			return InvalidArgs(
				"things: an owner's Manage ticks can't be withheld",
				Message(MsgOwnerManageTicks),
			)
		}
	}
	return nil
}

// token helpers for invites (apps/p4/plugins/things/invites.ts).
func generateInviteSecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func hashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func matchesTokenHash(secret, expected string) bool {
	got := hashToken(secret)
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
