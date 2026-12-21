package coding

import (
	"context"
	"net/url"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"weak"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Upstream apps/p4/plugins/coding/rail-model.ts: the coding rail's headless
// model: every rule the rail draws by as a pure function of what the app's
// frame holds.

const (
	// SessionWorkspaceKind is upstream `SessionWorkspace.name`.
	SessionWorkspaceKind = "pi.sessions.session"
	// PiWorkspaceKind is upstream `Pi.name`.
	PiWorkspaceKind = "pi.things.pi"
	// RecentSessions is how many of a level's sessions show before its "N older" fold.
	RecentSessions = 5
)

// SettingsPiece is the coding app's settings piece (`app_route.go`).
var SettingsPiece = []string{"~settings"}

// FaceKind identifies how a target URL face is rendered.
type FaceKind string

const (
	FaceNone     FaceKind = "none"
	FaceSettings FaceKind = "settings"
	FaceApp      FaceKind = "app"
	FaceView     FaceKind = "view"
)

// Face is the address face (`?app=`, `?view=`, `/settings`, or none).
type Face struct {
	Kind FaceKind
	App  string
	View string
}

// AppChoice names an app via `?app=`.
type AppChoice struct {
	App string
}

// Face converts AppChoice to a Face.
func (c AppChoice) Face() Face {
	return Face{Kind: FaceApp, App: c.App}
}

// PathTargetKind identifies what a target path points to.
type PathTargetKind string

const (
	TargetWorkspace PathTargetKind = "workspace"
	TargetThing     PathTargetKind = "thing"
	TargetPerson    PathTargetKind = "person"
	TargetGroup     PathTargetKind = "group"
)

// PathTarget identifies a workspace, thing, person, or group at the end of a path.
type PathTarget struct {
	Kind      PathTargetKind
	Workspace string
	Thing     string
	Person    string
	Group     string
}

// TargetPath formats the address of target at path (from Pi down to target.Workspace)
// in face with optional piece segments (upstream `targetPath` in route.ts).
func TargetPath(path []string, target PathTarget, face Face, piece []string) string {
	segments := make([]string, 0, 1+len(path)+4+len(piece))
	segments = append(segments, "w")
	segments = append(segments, path...)
	switch target.Kind {
	case TargetThing:
		segments = append(segments, "t", target.Thing)
	case TargetPerson:
		segments = append(segments, "p", target.Person)
	case TargetGroup:
		segments = append(segments, "g", target.Group)
	}
	if face.Kind == FaceSettings {
		segments = append(segments, "settings")
	}
	if len(piece) > 0 {
		segments = append(segments, "-")
		segments = append(segments, piece...)
	}
	encoded := make([]string, len(segments))
	for i, seg := range segments {
		encoded[i] = encodeRouteSegment(seg)
	}
	out := "/" + strings.Join(encoded, "/")
	switch face.Kind {
	case FaceApp:
		return out + "?app=" + face.App
	case FaceView:
		return out + "?view=" + face.View
	default:
		return out
	}
}

// encodeRouteSegment matches upstream JS `encodeURIComponent(s).replaceAll("%3A", ":")`.
func encodeRouteSegment(s string) string {
	escaped := url.PathEscape(s)
	// url.PathEscape leaves ':' and '~' unescaped, and encodes spaces as %20.
	// Encode any characters that JS encodeURIComponent encodes but PathEscape keeps.
	replacer := strings.NewReplacer(
		"&", "%26",
		"=", "%3D",
		"+", "%2B",
		"$", "%24",
		",", "%2C",
		";", "%3B",
		"@", "%40",
	)
	return replacer.Replace(escaped)
}

// RegisteredApp describes an app registered in the page's Apps registry.
type RegisteredApp struct {
	App    string
	Title  MessageData
	Icon   ComponentRef
	Listed bool
}

// RegisteredApps is the composed Apps registry.
type RegisteredApps struct {
	ByID  map[string]RegisteredApp
	First *RegisteredApp
}

// OpensWithRow is a path row as read by AppOfMove.
type OpensWithRow struct {
	Workspace string
	OpensWith *OpensWith
}

// AppOfMove picks the app a move from `from` along `path` opens (upstream `appOfMove`).
func AppOfMove(from AppChoice, path []OpensWithRow, apps *RegisteredApps) AppChoice {
	if apps == nil {
		return from
	}
	var found *RegisteredApp
	for at := len(path) - 1; at >= 0; at-- {
		ow := path[at].OpensWith
		if ow == nil || ow.Kind != OpensWithApp {
			continue
		}
		named, ok := apps.ByID[ow.App]
		if !ok {
			continue
		}
		if found != nil && named.App != found.App {
			break
		}
		n := named
		found = &n
	}
	if found == nil {
		return from
	}
	return AppChoice{App: found.App}
}

// KindView is the subset of a thing kind's metadata read by KindGrouping.
type KindView struct {
	Name        string
	Override    bool
	OnePerPlace bool
	Implements  string
}

// InterfaceHeading describes a shared heading for kinds implementing an interface.
type InterfaceHeading struct {
	InterfaceName string
	Title         MessageData
	Icon          ComponentRef
}

// KindGroupKind distinguishes a single-kind group from an interface group.
type KindGroupKind string

const (
	KindGroupKindSingle    KindGroupKind = "kind"
	KindGroupKindInterface KindGroupKind = "interface"
)

// KindGroup is a group of things: one kind or an interface under its heading.
type KindGroup struct {
	Kind  KindGroupKind
	Key   string
	Title string
	Icon  ComponentRef
}

// GroupedRows pairs a KindGroup with its rows in their given order.
type GroupedRows[R any] struct {
	Group KindGroup
	Rows  []R
}

// KindGroupingInputs are the inputs for NewKindGrouping.
type KindGroupingInputs struct {
	Kinds     map[string]KindView
	HeadingOf func(kind string) *InterfaceHeading
	KindTitle func(kind string) string
	KindIcon  func(kind string) ComponentRef
	Text      func(message MessageData) string
}

// KindGrouping groups thing rows by kind/interface and ranks them.
type KindGrouping struct {
	mu     sync.Mutex
	inputs KindGroupingInputs
	made   map[string]KindGroup
}

// NewKindGrouping constructs a KindGrouping (upstream `kindGrouping`).
func NewKindGrouping(inputs KindGroupingInputs) *KindGrouping {
	return &KindGrouping{
		inputs: inputs,
		made:   map[string]KindGroup{},
	}
}

// GroupOf returns the KindGroup for kind, memoized per group key.
func (g *KindGrouping) GroupOf(kind string) KindGroup {
	g.mu.Lock()
	defer g.mu.Unlock()
	var heading *InterfaceHeading
	if g.inputs.HeadingOf != nil {
		heading = g.inputs.HeadingOf(kind)
	}
	key := kind
	if heading != nil {
		key = heading.InterfaceName
	}
	if known, ok := g.made[key]; ok {
		return known
	}
	var group KindGroup
	if heading == nil {
		title := kind
		if g.inputs.KindTitle != nil {
			title = g.inputs.KindTitle(kind)
		}
		var icon ComponentRef
		if g.inputs.KindIcon != nil {
			icon = g.inputs.KindIcon(kind)
		}
		group = KindGroup{Kind: KindGroupKindSingle, Key: key, Title: title, Icon: icon}
	} else {
		title := heading.Title.Key
		if g.inputs.Text != nil {
			title = g.inputs.Text(heading.Title)
		}
		group = KindGroup{Kind: KindGroupKindInterface, Key: key, Title: title, Icon: heading.Icon}
	}
	g.made[key] = group
	return group
}

// RankOf returns 0 for an override kind, 1 for a onePerPlace kind, 2 otherwise.
func (g *KindGrouping) RankOf(kind string) int {
	view, ok := g.inputs.Kinds[kind]
	if !ok {
		return 2
	}
	if view.Override {
		return 0
	}
	if view.OnePerPlace {
		return 1
	}
	return 2
}

// GroupRows groups rows by their kind's group, ordering groups by lowest rank
// then by title, keeping each group's rows in their given order.
func GroupRows[R any](rows []R, kindOf func(R) string, grouping *KindGrouping) []GroupedRows[R] {
	type bucket struct {
		group KindGroup
		rows  []R
		rank  int
	}
	byKey := map[string]*bucket{}
	order := []string{}
	for _, row := range rows {
		kind := kindOf(row)
		group := grouping.GroupOf(kind)
		rank := grouping.RankOf(kind)
		if b, ok := byKey[group.Key]; ok {
			b.rows = append(b.rows, row)
			if rank < b.rank {
				b.rank = rank
			}
		} else {
			byKey[group.Key] = &bucket{group: group, rows: []R{row}, rank: rank}
			order = append(order, group.Key)
		}
	}
	buckets := make([]*bucket, len(order))
	for i, k := range order {
		buckets[i] = byKey[k]
	}
	sort.SliceStable(buckets, func(i, j int) bool {
		if buckets[i].rank != buckets[j].rank {
			return buckets[i].rank < buckets[j].rank
		}
		return things.CompareNames(buckets[i].group.Title, buckets[i].group.Key, buckets[j].group.Title, buckets[j].group.Key) < 0
	})
	out := make([]GroupedRows[R], len(buckets))
	for i, b := range buckets {
		out[i] = GroupedRows[R]{Group: b.group, Rows: b.rows}
	}
	return out
}

// LevelMay holds the ticks a held Workspace grants the reader.
type LevelMay struct {
	Rename bool
	Move   bool
	Hide   bool
	Share  bool
}

// ChildRow is a workspace child row held by a level.
type ChildRow struct {
	Workspace string
	Kind      string
	Name      string
	Presence  ChildPresence
}

// WholeHoldKind distinguishes loading, denied, failed, and ready list holds.
type WholeHoldKind string

const (
	WholeHoldLoading WholeHoldKind = "loading"
	WholeHoldDenied  WholeHoldKind = "denied"
	WholeHoldFailed  WholeHoldKind = "failed"
	WholeHoldReady   WholeHoldKind = "ready"
)

// WholeHold is a whole list as a hook answers it.
type WholeHold[R any] struct {
	Kind  WholeHoldKind
	Rows  []R
	Error error
}

// HeldLevel is a workspace the frame holds: its facts, ticks, and open rows.
type HeldLevel struct {
	Path           []string
	Kind           string
	Name           string
	OpensWithKnown bool // false represents upstream `opensWith: undefined` (still loading)
	OpensWith      *OpensWith
	Present        bool
	HasMakes       bool // false represents upstream `makes: undefined`
	Makes          []string
	May            *LevelMay // nil represents upstream `may: undefined`
	HasChildren    bool
	Children       []ChildRow
	Things         *WholeHold[ManagedRow]
}

// RailActs holds the side-effecting callbacks bound by the frame.
type RailActs struct {
	SetSwitches func(switches RailSwitches)
	Toggle      func(workspace string, open bool)
	OpenMenu    func(row *RailRow)
	Navigate    func(path string)
	CopyLink    func(path string) error
	Rename      func(ctx context.Context, row RailRow, name string) error
	Hide        func(ctx context.Context, row RailRow, shown bool) error
	Archive     func(ctx context.Context, row RailRow) error
	Remove      func(ctx context.Context, row RailRow) error
}

// RailInputs are all inputs to RailModelOf.
type RailInputs struct {
	Root       string
	Choice     AppChoice
	Sections   []CodingRailSection
	Rows       map[string]CodingRailRow
	Actions    []RailAction
	IconOf     func(kind string) ComponentRef
	Apps       *RegisteredApps
	ThingName  func(kind, name string) string
	Grouping   *KindGrouping
	AppTitle   func(title MessageData) string
	Switches   RailSwitches
	Levels     map[string]*HeldLevel
	Expanded   func(workspace string) bool
	Selected   string
	MenuLevels map[string]*HeldLevel
	LinkHref   func(path string) string
	Act        RailActs
}

// LevelThingsKind distinguishes loading, ready, and failed level things states.
type LevelThingsKind string

const (
	LevelThingsLoading LevelThingsKind = "loading"
	LevelThingsReady   LevelThingsKind = "ready"
	LevelThingsFailed  LevelThingsKind = "failed"
)

// ThingGroup is a grouped list of thing RailRows.
type ThingGroup = GroupedRows[RailRow]

// LevelThings is a level's things for the rail.
type LevelThings struct {
	Kind       LevelThingsKind
	Here       []ThingGroup
	Above      []ThingGroup
	AboveCount int
	Hidden     []RailRow
	Error      error
}

// LevelModel holds a held level's sessions, older sessions, places, and things.
type LevelModel struct {
	Workspace string
	Sessions  []RailRow
	Older     []RailRow
	Places    []RailRow
	Things    *LevelThings
}

// RowIconKind distinguishes a kind's own icon from a custom CodingRailRows icon.
type RowIconKind string

const (
	RowIconRow         RowIconKind = "row"
	RowIconKindDefault RowIconKind = "kind"
)

// RowLook describes a row's icon and optional end line component.
type RowLook struct {
	IconKind RowIconKind
	Icon     ComponentRef
	Line     ComponentRef
}

// OpensInApp describes another registered app a row's tap opens.
type OpensInApp struct {
	App   string
	Title MessageData
	Icon  ComponentRef
}

// RowMenuKind distinguishes loading from ready row menus.
type RowMenuKind string

const (
	RowMenuLoading RowMenuKind = "loading"
	RowMenuReady   RowMenuKind = "ready"
)

// MenuItemKind distinguishes a runnable action from a dialog trigger.
type MenuItemKind string

const (
	MenuItemRun    MenuItemKind = "run"
	MenuItemDialog MenuItemKind = "dialog"
)

// MenuIconName is a base item's icon name.
type MenuIconName string

const (
	MenuIconNew      MenuIconName = "new"
	MenuIconSettings MenuIconName = "settings"
	MenuIconRename   MenuIconName = "rename"
	MenuIconLink     MenuIconName = "link"
	MenuIconShare    MenuIconName = "share"
	MenuIconMove     MenuIconName = "move"
	MenuIconArchive  MenuIconName = "archive"
	MenuIconRemove   MenuIconName = "remove"
	MenuIconHide     MenuIconName = "hide"
	MenuIconShow     MenuIconName = "show"
)

// RailDialogKind identifies which dialog a menu item opens.
type RailDialogKind string

const (
	DialogNew           RailDialogKind = "new"
	DialogRename        RailDialogKind = "rename"
	DialogRemove        RailDialogKind = "remove"
	DialogShare         RailDialogKind = "share"
	DialogMoveWorkspace RailDialogKind = "move-workspace"
	DialogMoveThing     RailDialogKind = "move-thing"
)

// RailDialog carries the parameters and completion callback for a row menu dialog.
type RailDialog struct {
	Kind          RailDialogKind
	Workspace     string
	Parent        string
	From          string
	Thing         string
	WorkspaceKind string
	Name          string
	Row           *RailRow
	Rename        func(ctx context.Context, name string) error
	Remove        func(ctx context.Context) error
}

// MenuItem is one entry in a row's menu.
type MenuItem struct {
	ID         string
	Title      MessageData
	IconName   MenuIconName // set for built-in icons
	CustomIcon ComponentRef // set for app/plugin icons
	Danger     bool
	Kind       MenuItemKind
	Run        func(ctx context.Context) error
	Dialog     *RailDialog
}

// RowMenu is a row's resolved menu state.
type RowMenu struct {
	Kind  RowMenuKind
	Items []MenuItem
}

// RailModel is the headless rail model computed by RailModelOf.
type RailModel struct {
	Root       string
	RootName   string
	Sections   []CodingRailSection
	ShowThings bool
	Selected   string

	inputs    RailInputs
	rootIndex int
}

// WeakMap-equivalent cache keyed on weak.Pointer[HeldLevel] so held levels are
// never kept alive by the cache once dropped by the frame (mirroring upstream
// `levelModels` WeakMap).
type cachedLevelEntry struct {
	showThings bool
	grouping   *KindGrouping
	level      *LevelModel
}

var (
	levelCacheMu sync.Mutex
	levelCache   = map[weak.Pointer[HeldLevel]]cachedLevelEntry{}
)

func getCachedLevel(held *HeldLevel, showThings bool, grouping *KindGrouping) (*LevelModel, bool) {
	wp := weak.Make(held)
	levelCacheMu.Lock()
	defer levelCacheMu.Unlock()
	entry, ok := levelCache[wp]
	if ok && entry.showThings == showThings && entry.grouping == grouping {
		return entry.level, true
	}
	return nil, false
}

func putCachedLevel(held *HeldLevel, showThings bool, grouping *KindGrouping, level *LevelModel) {
	wp := weak.Make(held)
	levelCacheMu.Lock()
	_, existed := levelCache[wp]
	levelCache[wp] = cachedLevelEntry{
		showThings: showThings,
		grouping:   grouping,
		level:      level,
	}
	levelCacheMu.Unlock()
	if !existed {
		runtime.AddCleanup(held, func(key weak.Pointer[HeldLevel]) {
			levelCacheMu.Lock()
			delete(levelCache, key)
			levelCacheMu.Unlock()
		}, wp)
	}
}

// RailModelOf computes the headless RailModel over inputs.
func RailModelOf(inputs RailInputs) *RailModel {
	rootLevel := inputs.Levels[inputs.Root]
	rootIndex := 0
	rootName := ""
	if rootLevel != nil {
		if len(rootLevel.Path) > 0 {
			rootIndex = len(rootLevel.Path) - 1
		}
		rootName = rootLevel.Name
	}
	return &RailModel{
		Root:       inputs.Root,
		RootName:   rootName,
		Sections:   inputs.Sections,
		ShowThings: inputs.Switches.ShowThings,
		Selected:   inputs.Selected,
		inputs:     inputs,
		rootIndex:  rootIndex,
	}
}

// SetShowThings updates the rail's things switch via RailActs.SetSwitches.
func (m *RailModel) SetShowThings(on bool) {
	if m.inputs.Act.SetSwitches != nil {
		m.inputs.Act.SetSwitches(RailSwitches{ShowThings: on})
	}
}

// Expanded reports whether workspace is expanded.
func (m *RailModel) Expanded(workspace string) bool {
	if m.inputs.Expanded == nil {
		return false
	}
	return m.inputs.Expanded(workspace)
}

// Toggle expands or collapses workspace via RailActs.Toggle.
func (m *RailModel) Toggle(workspace string, open bool) {
	if m.inputs.Act.Toggle != nil {
		m.inputs.Act.Toggle(workspace, open)
	}
}

// OpenMenu notifies the frame which row's menu is open.
func (m *RailModel) OpenMenu(row *RailRow) {
	if m.inputs.Act.OpenMenu != nil {
		m.inputs.Act.OpenMenu(row)
	}
}

func (m *RailModel) heldOf(workspace string) *HeldLevel {
	if h, ok := m.inputs.Levels[workspace]; ok && h != nil {
		return h
	}
	if h, ok := m.inputs.MenuLevels[workspace]; ok && h != nil {
		return h
	}
	return nil
}

// Level returns the LevelModel for a held workspace, or nil if not held.
// Cached per *HeldLevel (and ShowThings, *KindGrouping) so unchanged levels
// return the identical *LevelModel pointer.
func (m *RailModel) Level(workspace string) *LevelModel {
	held := m.inputs.Levels[workspace]
	if held == nil {
		return nil
	}
	if cached, ok := getCachedLevel(held, m.ShowThings, m.inputs.Grouping); ok {
		return cached
	}
	children := held.Children
	var sessions, places []ChildRow
	for _, c := range children {
		if c.Kind == SessionWorkspaceKind {
			sessions = append(sessions, c)
		} else {
			places = append(places, c)
		}
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return touchedAt(sessions[i]) > touchedAt(sessions[j])
	})
	sort.SliceStable(places, func(i, j int) bool {
		return things.CompareNames(places[i].Name, places[i].Workspace, places[j].Name, places[j].Workspace) < 0
	})

	rowOf := func(child ChildRow) RailRow {
		path := make([]string, len(held.Path)+1)
		copy(path, held.Path)
		path[len(held.Path)] = child.Workspace
		return RailRow{
			Kind:          RowKindWorkspace,
			Workspace:     child.Workspace,
			WorkspaceKind: child.Kind,
			Name:          child.Name,
			Path:          path,
			Presence:      child.Presence,
		}
	}

	recentCount := min(len(sessions), RecentSessions)
	recentRows := make([]RailRow, recentCount)
	for i := 0; i < recentCount; i++ {
		recentRows[i] = rowOf(sessions[i])
	}
	olderRows := make([]RailRow, len(sessions)-recentCount)
	for i := recentCount; i < len(sessions); i++ {
		olderRows[i-recentCount] = rowOf(sessions[i])
	}
	placeRows := make([]RailRow, len(places))
	for i, p := range places {
		placeRows[i] = rowOf(p)
	}

	var levelThings *LevelThings
	if m.ShowThings {
		levelThings = m.thingsOf(workspace, held)
	}

	lvl := &LevelModel{
		Workspace: workspace,
		Sessions:  recentRows,
		Older:     olderRows,
		Places:    placeRows,
		Things:    levelThings,
	}
	putCachedLevel(held, m.ShowThings, m.inputs.Grouping, lvl)
	return lvl
}

func touchedAt(row ChildRow) int64 {
	if row.Presence.Kind == PresencePresent {
		return row.Presence.TouchedAt
	}
	return 0
}

func (m *RailModel) thingsOf(workspace string, held *HeldLevel) *LevelThings {
	listed := held.Things
	grouping := m.inputs.Grouping
	if listed == nil || listed.Kind == WholeHoldLoading || grouping == nil {
		return &LevelThings{Kind: LevelThingsLoading}
	}
	if listed.Kind == WholeHoldFailed {
		return &LevelThings{Kind: LevelThingsFailed, Error: listed.Error}
	}
	var rows []ManagedRow
	if listed.Kind != WholeHoldDenied {
		rows = slices.Clone(listed.Rows)
		sort.SliceStable(rows, func(i, j int) bool {
			return things.CompareNames(rows[i].Name, rows[i].Thing, rows[j].Name, rows[j].Thing) < 0
		})
	}

	rowOf := func(row ManagedRow) RailRow {
		name := row.Name
		if m.inputs.ThingName != nil {
			name = m.inputs.ThingName(row.Kind, row.Name)
		}
		var fromCopy *string
		if row.From != nil {
			s := *row.From
			fromCopy = &s
		}
		return RailRow{
			Kind:      RowKindThing,
			Workspace: workspace,
			Thing:     row.Thing,
			ThingKind: row.Kind,
			Name:      name,
			From:      fromCopy,
			LetIn:     row.LetIn,
			Fixed:     row.Fixed,
			Hidden:    row.Hidden,
			Path:      slices.Clone(held.Path),
		}
	}

	hereRows := make([]RailRow, 0)
	aboveRows := make([]RailRow, 0)
	hiddenRows := make([]RailRow, 0)
	for _, r := range rows {
		if r.From == nil {
			hereRows = append(hereRows, rowOf(r))
		} else if !r.Hidden {
			aboveRows = append(aboveRows, rowOf(r))
		}
		if r.Hidden {
			hiddenRows = append(hiddenRows, rowOf(r))
		}
	}
	kindOf := func(r RailRow) string { return r.ThingKind }
	return &LevelThings{
		Kind:       LevelThingsReady,
		Here:       GroupRows(hereRows, kindOf, grouping),
		Above:      GroupRows(aboveRows, kindOf, grouping),
		AboveCount: len(aboveRows),
		Hidden:     hiddenRows,
	}
}

// Folds reports whether row has a fold toggle: a present place, or a present session with things on.
func (m *RailModel) Folds(row RailRow) bool {
	return row.Kind == RowKindWorkspace &&
		row.Presence.Kind == PresencePresent &&
		(row.WorkspaceKind != SessionWorkspaceKind || m.ShowThings)
}

// Look returns row's icon and optional end line component.
func (m *RailModel) Look(row RailRow) RowLook {
	kind := row.WorkspaceKind
	if row.Kind == RowKindThing {
		kind = row.ThingKind
	}
	if entry, ok := m.inputs.Rows[kind]; ok {
		if entry.Icon != "" {
			return RowLook{IconKind: RowIconRow, Icon: entry.Icon, Line: entry.Line}
		}
		var icon ComponentRef
		if m.inputs.IconOf != nil {
			icon = m.inputs.IconOf(kind)
		}
		return RowLook{IconKind: RowIconKindDefault, Icon: icon, Line: entry.Line}
	}
	var icon ComponentRef
	if m.inputs.IconOf != nil {
		icon = m.inputs.IconOf(kind)
	}
	return RowLook{IconKind: RowIconKindDefault, Icon: icon}
}

// HrefOf returns row's internal path, or ("", false) while the app it opens in is not known yet.
func (m *RailModel) HrefOf(row RailRow) (string, bool) {
	to, ok := m.tapOf(row)
	if !ok {
		return "", false
	}
	return hrefWith(row, to), true
}

// LinkOf returns HrefOf passed through LinkHref, or ("", false) when HrefOf is not known.
func (m *RailModel) LinkOf(row RailRow) (string, bool) {
	href, ok := m.HrefOf(row)
	if !ok {
		return "", false
	}
	if m.inputs.LinkHref != nil {
		return m.inputs.LinkHref(href), true
	}
	return href, true
}

// OpensIn returns the other registered app row's tap opens, or nil if it stays in Choice.
func (m *RailModel) OpensIn(row RailRow) *OpensInApp {
	to, ok := m.tapOf(row)
	if !ok || to.App == m.inputs.Choice.App {
		return nil
	}
	return m.appOf(to.App)
}

// OffersAny reports whether the reader may make anything at held level workspace.
func (m *RailModel) OffersAny(workspace string) bool {
	held := m.heldOf(workspace)
	return held != nil && len(held.Makes) > 0
}

// NewIn reports whether "+ New" is offered on row.
func (m *RailModel) NewIn(row RailRow) bool {
	return row.Kind == RowKindWorkspace &&
		row.Presence.Kind == PresencePresent &&
		m.OffersAny(row.Workspace)
}

// SettingsOf returns a present place's settings path in the coding app, or ("", false).
func (m *RailModel) SettingsOf(row RailRow) (string, bool) {
	if row.Kind == RowKindWorkspace && row.Presence.Kind == PresencePresent && row.WorkspaceKind != SessionWorkspaceKind {
		return settingsPath(row, m.inputs.Choice), true
	}
	return "", false
}

func (m *RailModel) tapOf(row RailRow) (AppChoice, bool) {
	if m.inputs.Apps == nil {
		return AppChoice{}, false
	}
	if row.Kind == RowKindThing || row.WorkspaceKind == SessionWorkspaceKind {
		return m.inputs.Choice, true
	}
	held := m.heldOf(row.Workspace)
	if held == nil {
		if m.treeHolds(row.Path, len(row.Path)-1) {
			return AppChoice{}, false
		}
		return m.inputs.Choice, true
	}
	if !held.OpensWithKnown {
		return AppChoice{}, false
	}
	if held.OpensWith != nil && held.OpensWith.Kind == OpensWithApp {
		if own, ok := m.inputs.Apps.ByID[held.OpensWith.App]; ok {
			return AppChoice{App: own.App}, true
		}
	}
	return m.inputs.Choice, true
}

func (m *RailModel) pathAppOf(row RailRow) (AppChoice, bool) {
	if m.inputs.Apps == nil {
		return AppChoice{}, false
	}
	own := len(row.Path) - 1
	if row.Kind == RowKindWorkspace && row.WorkspaceKind == SessionWorkspaceKind {
		own = len(row.Path) - 2
	}
	rows := make([]OpensWithRow, 0, max(0, own-m.rootIndex+1))
	for at := m.rootIndex; at <= own; at++ {
		if at < 0 || at >= len(row.Path) {
			continue
		}
		ws := row.Path[at]
		held := m.heldOf(ws)
		if held == nil {
			if at > m.rootIndex && isSessionChild(m.inputs.Levels[row.Path[at-1]], ws) {
				continue
			}
			if m.treeHolds(row.Path, at) {
				return AppChoice{}, false
			}
			continue
		}
		if held.Kind == SessionWorkspaceKind {
			continue
		}
		if !held.OpensWithKnown {
			return AppChoice{}, false
		}
		rows = append(rows, OpensWithRow{Workspace: ws, OpensWith: held.OpensWith})
	}
	return AppOfMove(m.inputs.Choice, rows, m.inputs.Apps), true
}

func isSessionChild(held *HeldLevel, workspace string) bool {
	if held == nil {
		return false
	}
	for _, c := range held.Children {
		if c.Kind == SessionWorkspaceKind && c.Workspace == workspace {
			return true
		}
	}
	return false
}

func (m *RailModel) treeHolds(path []string, at int) bool {
	for above := m.rootIndex; above < at; above++ {
		if above < 0 || above >= len(path) {
			return false
		}
		lvl := m.inputs.Levels[path[above]]
		if lvl == nil {
			return false
		}
		if above > m.rootIndex && lvl.Present && !m.Expanded(path[above]) {
			return false
		}
	}
	return true
}

func (m *RailModel) appOf(app string) *OpensInApp {
	if m.inputs.Apps == nil {
		return nil
	}
	found, ok := m.inputs.Apps.ByID[app]
	if !ok {
		return nil
	}
	return &OpensInApp{App: found.App, Title: found.Title, Icon: found.Icon}
}

func hrefWith(row RailRow, to AppChoice) string {
	if row.Kind == RowKindWorkspace {
		return TargetPath(row.Path, PathTarget{Kind: TargetWorkspace, Workspace: row.Workspace}, to.Face(), nil)
	}
	target := PathTarget{Kind: TargetThing, Workspace: row.Workspace, Thing: row.Thing}
	if row.LetIn {
		return TargetPath(row.Path, target, to.Face(), nil)
	}
	return TargetPath(row.Path, target, to.Face(), SettingsPiece)
}

func settingsPath(row RailRow, choice AppChoice) string {
	return TargetPath(row.Path, PathTarget{Kind: TargetWorkspace, Workspace: row.Workspace}, choice.Face(), SettingsPiece)
}

// Menu computes row's menu (loading until required ticks/apps are available).
func (m *RailModel) Menu(row RailRow) RowMenu {
	if row.Kind == RowKindWorkspace && row.Presence.Kind == PresenceInert {
		return RowMenu{Kind: RowMenuReady, Items: []MenuItem{}}
	}
	href, hrefOK := m.HrefOf(row)
	tap, tapOK := m.tapOf(row)
	pathApp, pathOK := m.pathAppOf(row)
	if !hrefOK || !tapOK || !pathOK {
		return RowMenu{Kind: RowMenuLoading}
	}

	act := m.inputs.Act
	base := make([]MenuItem, 0, 8)

	// One-shot "Open in <App>", only where it differs from the tap.
	var openIn *AppChoice
	if tap.App != m.inputs.Choice.App {
		c := m.inputs.Choice
		openIn = &c
	} else if pathApp.App != tap.App {
		c := pathApp
		openIn = &c
	}
	if openIn != nil {
		if shown := m.appOf(openIn.App); shown != nil {
			titleText := shown.Title.Key
			if m.inputs.AppTitle != nil {
				titleText = m.inputs.AppTitle(shown.Title)
			}
			targetChoice := *openIn
			base = append(base, MenuItem{
				ID:         "pi.coding.open-in",
				Title:      Message("openIn", titleText),
				CustomIcon: shown.Icon,
				Kind:       MenuItemRun,
				Run: func(context.Context) error {
					if act.Navigate != nil {
						act.Navigate(hrefWith(row, targetChoice))
					}
					return nil
				},
			})
		}
	}

	rowCopy := row
	makeRemove := func() MenuItem {
		return MenuItem{
			ID:       "pi.coding.remove",
			Title:    Message("remove"),
			IconName: MenuIconRemove,
			Danger:   true,
			Kind:     MenuItemDialog,
			Dialog: &RailDialog{
				Kind: DialogRemove,
				Row:  &rowCopy,
				Remove: func(ctx context.Context) error {
					if act.Remove != nil {
						return act.Remove(ctx, rowCopy)
					}
					return nil
				},
			},
		}
	}
	makeRename := func() MenuItem {
		return MenuItem{
			ID:       "pi.coding.rename",
			Title:    Message("rename"),
			IconName: MenuIconRename,
			Kind:     MenuItemDialog,
			Dialog: &RailDialog{
				Kind: DialogRename,
				Name: rowCopy.Name,
				Rename: func(ctx context.Context, name string) error {
					if act.Rename != nil {
						return act.Rename(ctx, rowCopy, name)
					}
					return nil
				},
			},
		}
	}

	var removeItem *MenuItem
	if row.Kind == RowKindWorkspace {
		isRoot := row.Workspace == m.Root
		own := m.heldOf(row.Workspace)
		var parent *HeldLevel
		var parentID string
		if !isRoot && len(row.Path) >= 2 {
			parentID = row.Path[len(row.Path)-2]
			parent = m.heldOf(parentID)
		}
		if own == nil || own.May == nil || !own.HasMakes {
			return RowMenu{Kind: RowMenuLoading}
		}
		if !isRoot && (parent == nil || parent.May == nil) {
			return RowMenu{Kind: RowMenuLoading}
		}
		if row.WorkspaceKind != SessionWorkspaceKind {
			if len(own.Makes) > 0 {
				base = append(base, MenuItem{
					ID:       "pi.coding.new",
					Title:    Message("newThing"),
					IconName: MenuIconNew,
					Kind:     MenuItemDialog,
					Dialog:   &RailDialog{Kind: DialogNew, Workspace: row.Workspace},
				})
			}
			base = append(base, MenuItem{
				ID:       "pi.coding.settings",
				Title:    Message("settings"),
				IconName: MenuIconSettings,
				Kind:     MenuItemRun,
				Run: func(context.Context) error {
					if act.Navigate != nil {
						act.Navigate(settingsPath(rowCopy, m.inputs.Choice))
					}
					return nil
				},
			})
		}
		if own.May.Rename && row.WorkspaceKind != PiWorkspaceKind {
			base = append(base, makeRename())
		}
		base = append(base, MenuItem{
			ID:       "pi.coding.copy-link",
			Title:    Message("copyLink"),
			IconName: MenuIconLink,
			Kind:     MenuItemRun,
			Run: func(context.Context) error {
				if act.CopyLink != nil {
					return act.CopyLink(href)
				}
				return nil
			},
		})
		if !isRoot && own.May.Share {
			base = append(base, MenuItem{
				ID:       "pi.coding.share",
				Title:    Message("share"),
				IconName: MenuIconShare,
				Kind:     MenuItemDialog,
				Dialog:   &RailDialog{Kind: DialogShare, Workspace: row.Workspace},
			})
		}
		if !isRoot && parent.May.Move {
			base = append(base, MenuItem{
				ID:       "pi.coding.move",
				Title:    Message("move"),
				IconName: MenuIconMove,
				Kind:     MenuItemDialog,
				Dialog: &RailDialog{
					Kind:          DialogMoveWorkspace,
					Parent:        parentID,
					Workspace:     row.Workspace,
					WorkspaceKind: row.WorkspaceKind,
					Name:          row.Name,
				},
			})
			base = append(base, MenuItem{
				ID:       "pi.coding.archive",
				Title:    Message("archive"),
				IconName: MenuIconArchive,
				Kind:     MenuItemRun,
				Run: func(ctx context.Context) error {
					if act.Archive != nil {
						return act.Archive(ctx, rowCopy)
					}
					return nil
				},
			})
			rm := makeRemove()
			removeItem = &rm
		}
	} else {
		lvl := m.heldOf(row.Workspace)
		if lvl == nil || lvl.May == nil {
			return RowMenu{Kind: RowMenuLoading}
		}
		may := lvl.May
		here := row.From == nil
		base = append(base, MenuItem{
			ID:       "pi.coding.settings",
			Title:    Message("openSettings"),
			IconName: MenuIconSettings,
			Kind:     MenuItemRun,
			Run: func(context.Context) error {
				if act.Navigate != nil {
					act.Navigate(TargetPath(
						rowCopy.Path,
						PathTarget{Kind: TargetThing, Workspace: rowCopy.Workspace, Thing: rowCopy.Thing},
						m.inputs.Choice.Face(),
						SettingsPiece,
					))
				}
				return nil
			},
		})
		if here && may.Rename {
			base = append(base, makeRename())
		}
		if here && may.Move && !row.Fixed && row.LetIn {
			base = append(base, MenuItem{
				ID:       "pi.coding.move",
				Title:    Message("move"),
				IconName: MenuIconMove,
				Kind:     MenuItemDialog,
				Dialog: &RailDialog{
					Kind:  DialogMoveThing,
					From:  row.Workspace,
					Thing: row.Thing,
					Name:  row.Name,
				},
			})
		}
		if !here && may.Hide {
			titleKey := "hide"
			iconName := MenuIconHide
			if row.Hidden {
				titleKey = "show"
				iconName = MenuIconShow
			}
			base = append(base, MenuItem{
				ID:       "pi.coding.hide",
				Title:    Message(titleKey),
				IconName: iconName,
				Kind:     MenuItemRun,
				Run: func(ctx context.Context) error {
					if act.Hide != nil {
						return act.Hide(ctx, rowCopy, rowCopy.Hidden)
					}
					return nil
				},
			})
		}
		if here && may.Move && !row.Fixed {
			rm := makeRemove()
			removeItem = &rm
		}
	}

	kind := row.WorkspaceKind
	if row.Kind == RowKindThing {
		kind = row.ThingKind
	}
	candidates := make([]RailAction, 0, len(m.inputs.Actions)+len(m.inputs.Rows[kind].Actions))
	if rowEntry, ok := m.inputs.Rows[kind]; ok {
		candidates = append(candidates, rowEntry.Actions...)
	}
	candidates = append(candidates, m.inputs.Actions...)

	applicable := make([]RailAction, 0, len(candidates))
	for _, action := range candidates {
		if action.AppliesTo == nil || action.AppliesTo(row) {
			applicable = append(applicable, action)
		}
	}
	sort.SliceStable(applicable, func(i, j int) bool {
		return applicable[i].Order < applicable[j].Order
	})

	items := make([]MenuItem, 0, len(base)+len(applicable)+1)
	items = append(items, base...)
	for _, action := range applicable {
		a := action
		items = append(items, MenuItem{
			ID:         a.ID,
			Title:      a.Title,
			CustomIcon: a.Icon,
			Kind:       MenuItemRun,
			Run: func(ctx context.Context) error {
				if a.Run != nil {
					return a.Run(ctx, rowCopy)
				}
				return nil
			},
		})
	}
	if removeItem != nil {
		items = append(items, *removeItem)
	}
	return RowMenu{Kind: RowMenuReady, Items: items}
}
