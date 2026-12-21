package things

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Incremental Selection engine, index query planner, adaptive settle, view sharing,
// and commit-driven invalidation (apps/p4/plugins/things/selection-spec.ts, world-view.ts, world-views.ts).

// SelectionCondition is one predicate in a SelectionWhere expression (selection-spec.ts:52).
type SelectionCondition struct {
	Op     string      `json:"op"`               // "within" | "attention" | "mine" | "before"
	Field  string      `json:"field,omitempty"`  // "touchedAt" | "madeAt" | "summary.<field>"
	Ms     int64       `json:"ms,omitempty"`     // for "within"
	Values []Attention `json:"values,omitempty"` // for "attention"
	Mark   string      `json:"mark,omitempty"`   // for "mine" | "before"
	Value  any         `json:"value,omitempty"`  // for "mine"
}

// SelectionWhere is a single condition or one-level "and"/"or" combinator (selection-spec.ts:73).
type SelectionWhere struct {
	Op         string               `json:"op"` // "within" | "attention" | "mine" | "before" | "and" | "or"
	Field      string               `json:"field,omitempty"`
	Ms         int64                `json:"ms,omitempty"`
	Values     []Attention          `json:"values,omitempty"`
	Mark       string               `json:"mark,omitempty"`
	Value      any                  `json:"value,omitempty"`
	Conditions []SelectionCondition `json:"conditions,omitempty"`
}

// SelectionSortKey is one sort key (selection-spec.ts:86).
// Up to 2 numeric/mark/summary keys (asc|desc, missing last) + 1 trailing text key (name|kind|where, asc).
type SelectionSortKey struct {
	By    string `json:"by"`              // "touchedAt" | "madeAt" | "summary" | "mark" | "name" | "kind" | "where"
	Field string `json:"field,omitempty"` // for "summary"
	Mark  string `json:"mark,omitempty"`  // for "mark"
	Dir   string `json:"dir"`             // "asc" | "desc"
}

// SelectionRowsSelector selects which rows a Selection includes (selection-spec.ts:112).
type SelectionRowsSelector struct {
	Kind      string   `json:"kind"`                // "kinds" | "interface" | "all" | "lines"
	Kinds     []string `json:"kinds,omitempty"`     // when Kind == "kinds"
	Interface string   `json:"interface,omitempty"` // when Kind == "interface"
}

// SelectionRow is a lazily projected row from a SelectionView window (selection-spec.ts).
type SelectionRow struct {
	Key        string         `json:"key"`
	Table      string         `json:"table"` // "line" | "link"
	Workspace  string         `json:"workspace"`
	Thing      string         `json:"thing,omitempty"`
	Kind       string         `json:"kind"`
	Implements string         `json:"implements,omitempty"`
	Name       string         `json:"name"`
	View       string         `json:"view,omitempty"`
	TouchedAt  int64          `json:"touchedAt"`
	MadeAt     int64          `json:"madeAt"`
	Attention  Attention      `json:"attention"`
	Summary    any            `json:"summary,omitempty"`
	Marks      map[string]any `json:"marks,omitempty"`
	GroupKey   string         `json:"g,omitempty"`
}

// ViewCandidate identifies one candidate row in a SelectionView (world-view.ts).
type ViewCandidate struct {
	Table     string // "line" | "link"
	Workspace string
	Thing     string // non-empty for "link"
}

func (c ViewCandidate) Key() string {
	if c.Table == "link" {
		return "link:" + c.Workspace + ":" + c.Thing
	}
	return "line:" + c.Workspace
}

// ViewRef is a lightweight pointer held inside a SelectionView before lazy projection.
type ViewRef struct {
	Candidate ViewCandidate
	Key       string
	Kind      string
	Name      string
	SortName  string
	TouchedAt int64
	MadeAt    int64
	Attention Attention
	Summary   any
	GroupKey  string
	SortKeys  []sortVal
}

type sortVal struct {
	missing bool
	isText  bool
	num     float64
	text    string
	dir     string
}

// ViewStats records diagnostic counters for tests (passes vs one-by-one settles, planned queries).
type ViewStats struct {
	Builds      int
	Passes      int
	OneByOne    int
	PlanHits    int
	ExpiryFires int
}

// ValidateSortKeys validates the upstream Selection sort rule (selection-spec.ts:244):
// at most 2 numeric/mark/summary keys, followed by at most 1 text key (name|kind|where, asc).
func ValidateSortKeys(keys []SelectionSortKey) error {
	if len(keys) > 3 {
		return InvalidArgs("selection sort allows at most 3 keys")
	}
	numCount := 0
	textCount := 0
	for _, k := range keys {
		switch k.By {
		case "touchedAt", "madeAt", "summary", "mark":
			if textCount > 0 {
				return InvalidArgs("numeric/mark sort keys must precede text sort key")
			}
			if k.Dir != "asc" && k.Dir != "desc" {
				return InvalidArgs("sort direction must be asc or desc")
			}
			numCount++
			if numCount > 2 {
				return InvalidArgs("at most 2 numeric/mark/summary sort keys allowed")
			}
		case "name", "kind", "where":
			if k.Dir != "" && k.Dir != "asc" {
				return InvalidArgs("text sort key must be ascending")
			}
			textCount++
			if textCount > 1 {
				return InvalidArgs("at most 1 text sort key allowed")
			}
		default:
			return InvalidArgs("unknown sort key: " + k.By)
		}
	}
	return nil
}

// SelectionView is a shared, incrementally maintained live view for (spec, viewer, workspace).
type SelectionView struct {
	id        string
	world     *World
	spec      *SelectionSpec
	viewer    Caller
	workspace string

	mu        sync.Mutex
	refs      int
	rows      []*ViewRef
	touched   map[string]ViewCandidate
	stats     ViewStats
	observers []func()
	closed    bool
}

// ID returns the canonical sharing key of this view.
func (v *SelectionView) ID() string { return v.id }

// Stats returns diagnostic counters for this view.
func (v *SelectionView) Stats() ViewStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.stats
}

// Len returns the current number of matching rows in the view.
func (v *SelectionView) Len() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.rows)
}

// Window lazily projects [offset, offset+limit) into SelectionRow structs (world-views.ts / selection-list.ts).
func (v *SelectionView) Window(offset, limit int) ([]SelectionRow, bool) {
	v.mu.Lock()
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	total := len(v.rows)
	if offset >= total {
		v.mu.Unlock()
		return []SelectionRow{}, false
	}
	end := offset + limit
	hasMore := end < total
	if end > total {
		end = total
	}
	slice := make([]*ViewRef, end-offset)
	copy(slice, v.rows[offset:end])
	v.mu.Unlock()

	v.world.mu.RLock()
	defer v.world.mu.RUnlock()

	out := make([]SelectionRow, 0, len(slice))
	for _, ref := range slice {
		out = append(out, v.world.projectViewRefLocked(ref, v.viewer))
	}
	return out, hasMore
}

// SelectionViewHold is a handle returned by OpenSelectionView; call Release when the screen closes.
type SelectionViewHold struct {
	View *SelectionView
	once sync.Once
}

// Release decrements the shared view's reference count and closes it when zero.
func (h *SelectionViewHold) Release() {
	if h == nil || h.View == nil {
		return
	}
	h.once.Do(func() {
		h.View.world.releaseSelectionView(h.View)
	})
}

func selectionViewKey(spec *SelectionSpec, viewer Caller, workspace string) string {
	b, _ := json.Marshal(struct {
		Spec      *SelectionSpec `json:"s"`
		Viewer    Caller         `json:"v"`
		Workspace string         `json:"w"`
	}{spec, viewer, workspace})
	return string(b)
}

// OpenSelectionView opens (or shares an existing) live SelectionView for (spec, viewer, workspace).
func (w *World) OpenSelectionView(caller Caller, workspace, selectionName string) (*SelectionViewHold, error) {
	w.mu.Lock()
	spec := w.selections[selectionName]
	if spec == nil {
		w.mu.Unlock()
		return nil, Denied("things: unknown selection", Message(MsgSelectionUnknown))
	}
	if caller.Kind != "server" {
		if !w.isPresentLocked(workspace, caller) {
			w.mu.Unlock()
			return nil, Denied("things: not present", Message(MsgNotGiven))
		}
		if spec.OwnersOnly {
			if caller.Kind != "person" || w.persons[caller.Person] == nil || !w.persons[caller.Person].Owner {
				w.mu.Unlock()
				return nil, Denied("things: owners only", Message(MsgSelectionOwners))
			}
		}
	}
	if w.workspaces[workspace] == nil {
		w.mu.Unlock()
		return nil, Denied("things: workspace unavailable", Message(MsgNotGiven))
	}
	if err := ValidateSortKeys(spec.Sort); err != nil {
		w.mu.Unlock()
		return nil, err
	}

	key := selectionViewKey(spec, caller, workspace)
	if existing := w.openViews[key]; existing != nil {
		existing.mu.Lock()
		existing.refs++
		existing.mu.Unlock()
		w.mu.Unlock()
		return &SelectionViewHold{View: existing}, nil
	}

	view := &SelectionView{
		id:        key,
		world:     w,
		spec:      spec,
		viewer:    caller,
		workspace: workspace,
		refs:      1,
		touched:   make(map[string]ViewCandidate),
	}
	w.openViews[key] = view
	w.buildViewLocked(view)
	w.mu.Unlock()
	return &SelectionViewHold{View: view}, nil
}

func (w *World) releaseSelectionView(view *SelectionView) {
	w.mu.Lock()
	defer w.mu.Unlock()
	view.mu.Lock()
	view.refs--
	shouldClose := view.refs <= 0
	if shouldClose {
		view.closed = true
	}
	view.mu.Unlock()
	if shouldClose {
		delete(w.openViews, view.id)
		if w.expiries != nil {
			w.expiries.DropOwner(view.id)
		}
	}
}

// SelectionListPaged returns a paged window of SelectionRow for a registered SelectionSpec
// (apps/p4/plugins/things/lists.ts:315-321, selection-list.ts).
func (w *World) SelectionListPaged(caller Caller, workspace, selectionName string, limit int) ([]SelectionRow, bool, error) {
	hold, err := w.OpenSelectionView(caller, workspace, selectionName)
	if err != nil {
		return nil, false, err
	}
	defer hold.Release()
	rows, hasMore := hold.View.Window(0, limit)
	return rows, hasMore, nil
}

// buildViewLocked builds a SelectionView from scratch, using the index planner when possible.
func (w *World) buildViewLocked(view *SelectionView) {
	if w.expiries != nil {
		w.expiries.DropOwner(view.id)
	}
	now := w.now()
	candidates, planned := w.planCandidatesLocked(view, now)

	var built []*ViewRef
	if w.expiries != nil {
		w.expiries.Batch(func() {
			for _, cand := range candidates {
				if ref, expAt := w.evaluateCandidateLocked(view, cand, now); ref != nil {
					built = append(built, ref)
					if expAt != nil {
						w.expiries.Set(view.id, cand.Key(), cand, expAt)
					}
				}
			}
		})
	} else {
		for _, cand := range candidates {
			if ref, _ := w.evaluateCandidateLocked(view, cand, now); ref != nil {
				built = append(built, ref)
			}
		}
	}

	slices.SortFunc(built, compareViewRefs)

	view.mu.Lock()
	view.rows = built
	view.stats.Builds++
	if planned {
		view.stats.PlanHits++
	}
	clear(view.touched)
	view.mu.Unlock()
}

// planCandidatesLocked implements the index query planner (world-view.ts:389-442).
// For depth="here" workspace-line views with plannable where predicates, narrows candidates
// directly from in-memory indexes (`recent`, `attentive`, viewer marks map).
func (w *World) planCandidatesLocked(view *SelectionView, now int64) ([]ViewCandidate, bool) {
	spec := view.spec
	selectsThings, selectsLines := w.specSelectsTargetsLocked(spec)

	// Try index planner for depth=="here" line-only views with a where clause.
	if (spec.Depth == "here" || spec.Depth == "") && !selectsThings && selectsLines && spec.Where != nil {
		if ids, ok := w.planWhereLocked(view, spec.Where, now); ok {
			out := make([]ViewCandidate, 0, len(ids))
			for id := range ids {
				out = append(out, ViewCandidate{Table: "line", Workspace: id})
			}
			return out, true
		}
	}

	// Full scope scan according to Depth ("here" | "below" | "everything").
	scope := w.workspaces[view.workspace]
	if scope == nil {
		return nil, false
	}
	depth := spec.Depth
	if depth == "" {
		depth = "here"
	}

	var out []ViewCandidate
	var places []*WorkspaceRow
	if depth == "here" {
		places = []*WorkspaceRow{scope}
		if selectsLines {
			for _, ws := range w.workspaces {
				if ws.Parent == scope.Workspace {
					out = append(out, ViewCandidate{Table: "line", Workspace: ws.Workspace})
				}
			}
		}
	} else {
		for _, ws := range w.workspaces {
			if !strings.HasPrefix(ws.PathText, scope.PathText) {
				continue
			}
			if depth == "below" && ws.Workspace != scope.Workspace && w.insideLeafBelowLocked(ws, scope.Workspace) {
				continue
			}
			places = append(places, ws)
			if selectsLines && ws.Workspace != scope.Workspace {
				out = append(out, ViewCandidate{Table: "line", Workspace: ws.Workspace})
			}
		}
	}

	if selectsThings {
		for _, place := range places {
			if depth == "below" {
				if wk := w.workspaceKinds[place.Kind]; wk != nil && wk.Leaf {
					continue
				}
			}
			for thingID := range w.links[place.Workspace] {
				out = append(out, ViewCandidate{Table: "link", Workspace: place.Workspace, Thing: thingID})
			}
		}
	}
	return out, false
}

func (w *World) planWhereLocked(view *SelectionView, where *SelectionWhere, now int64) (map[string]bool, bool) {
	if where == nil {
		return nil, false
	}
	switch where.Op {
	case "and":
		// An `and` plans through any single plannable branch.
		for _, cond := range where.Conditions {
			ids := make(map[string]bool)
			if w.planConditionLocked(view, cond, now, ids) {
				return ids, true
			}
		}
		return nil, false
	case "or":
		ids := make(map[string]bool)
		for _, cond := range where.Conditions {
			if !w.planConditionLocked(view, cond, now, ids) {
				return nil, false
			}
		}
		return ids, true
	default:
		ids := make(map[string]bool)
		cond := SelectionCondition{
			Op:     where.Op,
			Field:  where.Field,
			Ms:     where.Ms,
			Values: where.Values,
			Mark:   where.Mark,
			Value:  where.Value,
		}
		if w.planConditionLocked(view, cond, now, ids) {
			return ids, true
		}
		return nil, false
	}
}

func (w *World) planConditionLocked(view *SelectionView, cond SelectionCondition, now int64, ids map[string]bool) bool {
	under := view.workspace
	switch cond.Op {
	case "within":
		if cond.Field != "touchedAt" || cond.Ms <= 0 {
			return false
		}
		// Walk children ordered by touchedAt descending (recent index).
		children := w.childrenByRecentLocked(under)
		cutoff := now - cond.Ms
		for _, row := range children {
			if row.TouchedAt <= cutoff {
				break
			}
			ids[row.Workspace] = true
		}
		return true
	case "attention":
		want := make(map[Attention]bool, len(cond.Values))
		for _, a := range cond.Values {
			want[a] = true
		}
		for _, row := range w.workspaces {
			if row.Parent == under && want[row.Attention] {
				ids[row.Workspace] = true
			}
		}
		return true
	case "mine":
		spec := w.marks[cond.Mark]
		if spec == nil || fmt.Sprint(cond.Value) == fmt.Sprint(spec.Fallback) {
			return false
		}
		if view.viewer.Kind == "person" {
			for rowID, byMark := range w.markRows[view.viewer.Person] {
				if _, ok := byMark[cond.Mark]; ok {
					if ws := w.workspaces[rowID]; ws != nil && ws.Parent == under {
						ids[ws.Workspace] = true
					}
				}
			}
		}
		return true
	case "before":
		if view.viewer.Kind == "person" {
			for rowID, byMark := range w.markRows[view.viewer.Person] {
				if _, ok := byMark[cond.Mark]; ok {
					if ws := w.workspaces[rowID]; ws != nil && ws.Parent == under {
						ids[ws.Workspace] = true
					}
				}
			}
		}
		return true
	default:
		return false
	}
}

func (w *World) childrenByRecentLocked(parent string) []*WorkspaceRow {
	var list []*WorkspaceRow
	for _, ws := range w.workspaces {
		if ws.Parent == parent {
			list = append(list, ws)
		}
	}
	slices.SortFunc(list, func(a, b *WorkspaceRow) int {
		if a.TouchedAt != b.TouchedAt {
			if a.TouchedAt > b.TouchedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(b.Workspace, a.Workspace)
	})
	return list
}

func (w *World) specSelectsTargetsLocked(spec *SelectionSpec) (selectsThings bool, selectsLines bool) {
	if spec.Rows != nil {
		switch spec.Rows.Kind {
		case "lines":
			return false, true
		case "all":
			return true, true
		case "interface":
			return true, false
		case "kinds":
			for _, k := range spec.Rows.Kinds {
				if w.workspaceKinds[k] != nil {
					selectsLines = true
				} else {
					selectsThings = true
				}
			}
			return selectsThings, selectsLines
		}
	}
	// Legacy SelectionSpec fields (ThingKinds / Interface).
	if spec.Interface != "" {
		return true, false
	}
	if len(spec.ThingKinds) > 0 {
		for _, k := range spec.ThingKinds {
			if w.workspaceKinds[k] != nil {
				selectsLines = true
			} else {
				selectsThings = true
			}
		}
		return selectsThings, selectsLines
	}
	return true, false
}

func (w *World) specMatchesKindLocked(spec *SelectionSpec, kind string, isLine bool) bool {
	if spec.Rows != nil {
		switch spec.Rows.Kind {
		case "lines":
			return isLine
		case "all":
			return true
		case "interface":
			return !isLine && w.lookup.InterfaceOf(kind) == spec.Rows.Interface
		case "kinds":
			return slices.Contains(spec.Rows.Kinds, kind)
		}
	}
	if isLine {
		return len(spec.ThingKinds) > 0 && slices.Contains(spec.ThingKinds, kind)
	}
	if spec.Interface != "" {
		return w.lookup.InterfaceOf(kind) == spec.Interface
	}
	if len(spec.ThingKinds) > 0 {
		return slices.Contains(spec.ThingKinds, kind)
	}
	return true
}

func (w *World) evaluateCandidateLocked(view *SelectionView, cand ViewCandidate, now int64) (*ViewRef, *int64) {
	var (
		rowID     string
		kind      string
		name      string
		sortName  string
		touchedAt int64
		madeAt    int64
		attention Attention
		summary   any
		placeWS   string
	)
	if cand.Table == "line" {
		ws := w.workspaces[cand.Workspace]
		if ws == nil || !w.specMatchesKindLocked(view.spec, ws.Kind, true) {
			return nil, nil
		}
		if view.viewer.Kind != "server" && !w.isPresentLocked(ws.Workspace, view.viewer) {
			return nil, nil
		}
		rowID = ws.Workspace
		kind = ws.Kind
		name = ws.Name
		sortName = ws.Sort
		touchedAt = ws.TouchedAt
		madeAt = ws.MadeAt
		attention = ws.Attention
		summary = w.readSummaryLocked(ws.Kind, ws.Summary, int(ws.SummaryVersion))
		placeWS = ws.Parent
	} else {
		lk := w.links[cand.Workspace][cand.Thing]
		th := w.things[cand.Thing]
		if lk == nil || th == nil || !w.specMatchesKindLocked(view.spec, th.Kind, false) {
			return nil, nil
		}
		if view.viewer.Kind != "server" {
			ans := w.answersLocked(cand.Workspace, view.viewer)[cand.Thing]
			if ans == nil {
				return nil, nil
			}
		}
		rowID = th.Thing
		kind = th.Kind
		name = th.Name
		sortName = FoldName(th.Name)
		touchedAt = th.TouchedAt
		madeAt = th.MadeAt
		attention = th.Attention
		summary = w.readSummaryLocked(th.Kind, th.Summary, int(th.SummaryVersion))
		placeWS = cand.Workspace
	}

	// Evaluate where predicate and compute earliest expiry timestamp for `within` windows.
	ok, expAt := w.evalWhereLocked(view.spec.Where, view.viewer, rowID, touchedAt, madeAt, attention, summary, now)
	if !ok {
		return nil, nil
	}

	groupKey := ""
	switch view.spec.Group {
	case "kind":
		groupKey = kind
	case "where":
		groupKey = w.whereGroupKeyLocked(placeWS, view.viewer)
	}

	sortVals := make([]sortVal, len(view.spec.Sort))
	for i, sk := range view.spec.Sort {
		sortVals[i] = w.evalSortKeyLocked(sk, view.viewer, rowID, kind, sortName, placeWS, touchedAt, madeAt, summary)
	}

	return &ViewRef{
		Candidate: cand,
		Key:       cand.Key(),
		Kind:      kind,
		Name:      name,
		SortName:  sortName,
		TouchedAt: touchedAt,
		MadeAt:    madeAt,
		Attention: attention,
		Summary:   summary,
		GroupKey:  groupKey,
		SortKeys:  sortVals,
	}, expAt
}

func (w *World) evalWhereLocked(where *SelectionWhere, viewer Caller, rowID string, touchedAt, madeAt int64, attention Attention, summary any, now int64) (bool, *int64) {
	if where == nil {
		return true, nil
	}
	switch where.Op {
	case "and":
		var earliest *int64
		for _, c := range where.Conditions {
			ok, exp := w.evalConditionLocked(c, viewer, rowID, touchedAt, madeAt, attention, summary, now)
			if !ok {
				return false, nil
			}
			if exp != nil && (earliest == nil || *exp < *earliest) {
				v := *exp
				earliest = &v
			}
		}
		return true, earliest
	case "or":
		matched := false
		var latest *int64
		hasNonExpiring := false
		for _, c := range where.Conditions {
			ok, exp := w.evalConditionLocked(c, viewer, rowID, touchedAt, madeAt, attention, summary, now)
			if !ok {
				continue
			}
			matched = true
			if exp == nil {
				hasNonExpiring = true
			} else if latest == nil || *exp > *latest {
				v := *exp
				latest = &v
			}
		}
		if !matched {
			return false, nil
		}
		if hasNonExpiring {
			return true, nil
		}
		return true, latest
	default:
		return w.evalConditionLocked(SelectionCondition{
			Op:     where.Op,
			Field:  where.Field,
			Ms:     where.Ms,
			Values: where.Values,
			Mark:   where.Mark,
			Value:  where.Value,
		}, viewer, rowID, touchedAt, madeAt, attention, summary, now)
	}
}

func (w *World) evalConditionLocked(c SelectionCondition, viewer Caller, rowID string, touchedAt, madeAt int64, attention Attention, summary any, now int64) (bool, *int64) {
	switch c.Op {
	case "within":
		val, ok := numberFieldOf(c.Field, touchedAt, madeAt, summary)
		if !ok || val <= 0 {
			return false, nil
		}
		expAt := int64(val) + c.Ms
		if int64(val) <= now-c.Ms {
			return false, nil
		}
		return true, &expAt
	case "attention":
		return slices.Contains(c.Values, attention), nil
	case "mine":
		mv := w.viewerMarkValueLocked(viewer, rowID, c.Mark)
		return fmt.Sprint(mv) == fmt.Sprint(c.Value), nil
	case "before":
		mv := w.viewerMarkValueLocked(viewer, rowID, c.Mark)
		mNum, ok1 := asFloat(mv)
		fNum, ok2 := numberFieldOf(c.Field, touchedAt, madeAt, summary)
		if !ok1 || !ok2 {
			return false, nil
		}
		return mNum < fNum, nil
	default:
		return false, nil
	}
}

func (w *World) viewerMarkValueLocked(viewer Caller, rowID, markName string) any {
	if viewer.Kind == "person" {
		if byRow := w.markRows[viewer.Person]; byRow != nil {
			if mr := byRow[rowID][markName]; mr != nil {
				return mr.Value
			}
		}
	}
	if spec := w.marks[markName]; spec != nil {
		return spec.Fallback
	}
	return nil
}

func numberFieldOf(field string, touchedAt, madeAt int64, summary any) (float64, bool) {
	switch field {
	case "touchedAt":
		if touchedAt == 0 {
			return 0, false
		}
		return float64(touchedAt), true
	case "madeAt":
		if madeAt == 0 {
			return 0, false
		}
		return float64(madeAt), true
	default:
		if strings.HasPrefix(field, "summary.") {
			key := strings.TrimPrefix(field, "summary.")
			if m, ok := summary.(map[string]any); ok {
				return asFloat(m[key])
			}
		}
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func (w *World) whereGroupKeyLocked(wsID string, viewer Caller) string {
	if wsID == "" || wsID == NoParent {
		return ""
	}
	var parts []string
	for cur := wsID; cur != NoParent; {
		ws := w.workspaces[cur]
		if ws == nil {
			break
		}
		// Hidden-names rule: use folded name if caller is on-path, else workspace ID fallback.
		if viewer.Kind == "server" || w.onPathLocked(cur, viewer) {
			parts = append(parts, ws.Sort)
		} else {
			parts = append(parts, cur)
		}
		cur = ws.Parent
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}

func (w *World) evalSortKeyLocked(sk SelectionSortKey, viewer Caller, rowID, kind, sortName, placeWS string, touchedAt, madeAt int64, summary any) sortVal {
	dir := sk.Dir
	if dir == "" {
		dir = "asc"
	}
	switch sk.By {
	case "touchedAt":
		if touchedAt == 0 {
			return sortVal{missing: true, dir: dir}
		}
		return sortVal{num: float64(touchedAt), dir: dir}
	case "madeAt":
		if madeAt == 0 {
			return sortVal{missing: true, dir: dir}
		}
		return sortVal{num: float64(madeAt), dir: dir}
	case "summary":
		m, ok := summary.(map[string]any)
		if !ok {
			return sortVal{missing: true, dir: dir}
		}
		val, exists := m[sk.Field]
		if !exists || val == nil {
			return sortVal{missing: true, dir: dir}
		}
		if f, ok := asFloat(val); ok {
			return sortVal{num: f, dir: dir}
		}
		if s, ok := val.(string); ok {
			return sortVal{isText: true, text: FoldName(s), dir: dir}
		}
		return sortVal{missing: true, dir: dir}
	case "mark":
		mv := w.viewerMarkValueLocked(viewer, rowID, sk.Mark)
		if mv == nil {
			return sortVal{missing: true, dir: dir}
		}
		if f, ok := asFloat(mv); ok {
			return sortVal{num: f, dir: dir}
		}
		if b, ok := mv.(bool); ok {
			n := 0.0
			if b {
				n = 1.0
			}
			return sortVal{num: n, dir: dir}
		}
		if s, ok := mv.(string); ok {
			return sortVal{isText: true, text: FoldName(s), dir: dir}
		}
		return sortVal{missing: true, dir: dir}
	case "name":
		return sortVal{isText: true, text: sortName, dir: "asc"}
	case "kind":
		return sortVal{isText: true, text: kind, dir: "asc"}
	case "where":
		return sortVal{isText: true, text: w.whereGroupKeyLocked(placeWS, viewer), dir: "asc"}
	default:
		return sortVal{missing: true, dir: dir}
	}
}

func compareViewRefs(a, b *ViewRef) int {
	if a.GroupKey != b.GroupKey {
		return strings.Compare(a.GroupKey, b.GroupKey)
	}
	n := min(len(a.SortKeys), len(b.SortKeys))
	for i := 0; i < n; i++ {
		ak, bk := a.SortKeys[i], b.SortKeys[i]
		// Missing values always sort last regardless of direction.
		if ak.missing != bk.missing {
			if ak.missing {
				return 1
			}
			return -1
		}
		if ak.missing {
			continue
		}
		var cmp int
		if ak.isText || bk.isText {
			cmp = strings.Compare(ak.text, bk.text)
		} else if ak.num < bk.num {
			cmp = -1
		} else if ak.num > bk.num {
			cmp = 1
		}
		if cmp != 0 {
			if ak.dir == "desc" {
				return -cmp
			}
			return cmp
		}
	}
	return strings.Compare(a.Key, b.Key)
}

// settleViewLocked applies touched candidates using adaptive settle (world-view.ts:515-611):
// chooses O(k log n) binary-search one-by-one updates vs O(n) single-pass merge when k*log2(n+1) > n.
func (w *World) settleViewLocked(view *SelectionView, candidates []ViewCandidate) {
	k := len(candidates)
	if k == 0 {
		return
	}
	now := w.now()

	view.mu.Lock()
	if view.closed {
		view.mu.Unlock()
		return
	}
	curRows := view.rows
	view.mu.Unlock()

	n := len(curRows) + k
	usePass := float64(k)*math.Log2(float64(n+1)) > float64(n)

	if usePass {
		touchedKeys := make(map[string]bool, k)
		for _, c := range candidates {
			touchedKeys[c.Key()] = true
		}
		kept := make([]*ViewRef, 0, len(curRows))
		for _, ref := range curRows {
			if !touchedKeys[ref.Key] {
				kept = append(kept, ref)
			}
		}
		var added []*ViewRef
		for _, cand := range candidates {
			ref, expAt := w.evaluateCandidateLocked(view, cand, now)
			if w.expiries != nil {
				w.expiries.Set(view.id, cand.Key(), cand, expAt)
			}
			if ref != nil {
				added = append(added, ref)
			}
		}
		slices.SortFunc(added, compareViewRefs)

		// O(n) single-pass merge of kept + added.
		merged := make([]*ViewRef, 0, len(kept)+len(added))
		i, j := 0, 0
		for i < len(kept) && j < len(added) {
			if compareViewRefs(kept[i], added[j]) <= 0 {
				merged = append(merged, kept[i])
				i++
			} else {
				merged = append(merged, added[j])
				j++
			}
		}
		merged = append(merged, kept[i:]...)
		merged = append(merged, added[j:]...)

		view.mu.Lock()
		view.rows = merged
		view.stats.Passes++
		view.mu.Unlock()
		return
	}

	// O(k log n) one-by-one binary-search splice updates.
	rows := make([]*ViewRef, len(curRows))
	copy(rows, curRows)
	for _, cand := range candidates {
		key := cand.Key()
		oldIdx := -1
		for idx, r := range rows {
			if r.Key == key {
				oldIdx = idx
				break
			}
		}
		next, expAt := w.evaluateCandidateLocked(view, cand, now)
		if w.expiries != nil {
			w.expiries.Set(view.id, key, cand, expAt)
		}
		if oldIdx < 0 && next == nil {
			continue
		}
		if oldIdx >= 0 && next != nil && compareViewRefs(rows[oldIdx], next) == 0 {
			rows[oldIdx] = next
			continue
		}
		if oldIdx >= 0 {
			rows = append(rows[:oldIdx], rows[oldIdx+1:]...)
		}
		if next != nil {
			pos := sort.Search(len(rows), func(i int) bool {
				return compareViewRefs(rows[i], next) >= 0
			})
			rows = append(rows, nil)
			copy(rows[pos+1:], rows[pos:])
			rows[pos] = next
		}
	}

	view.mu.Lock()
	view.rows = rows
	view.stats.OneByOne++
	view.mu.Unlock()
}

func (w *World) handleExpiredCandidates(due []Expiry[string, ViewCandidate]) {
	byView := make(map[string][]ViewCandidate)
	for _, item := range due {
		byView[item.Owner] = append(byView[item.Owner], item.Value)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for viewID, cands := range byView {
		view := w.openViews[viewID]
		if view == nil {
			continue
		}
		w.settleViewLocked(view, cands)
		view.mu.Lock()
		view.stats.ExpiryFires++
		view.mu.Unlock()
	}
}

func (w *World) refreshOpenViewsLocked() {
	for _, view := range w.openViews {
		w.buildViewLocked(view)
	}
}

func (w *World) projectViewRefLocked(ref *ViewRef, viewer Caller) SelectionRow {
	row := SelectionRow{
		Key:       ref.Key,
		Table:     ref.Candidate.Table,
		Workspace: ref.Candidate.Workspace,
		Thing:     ref.Candidate.Thing,
		Kind:      ref.Kind,
		Name:      ref.Name,
		TouchedAt: ref.TouchedAt,
		MadeAt:    ref.MadeAt,
		Attention: ref.Attention,
		Summary:   ref.Summary,
		GroupKey:  ref.GroupKey,
	}
	if ref.Candidate.Table == "line" {
		if ws := w.workspaces[ref.Candidate.Workspace]; ws != nil {
			row.View = ws.View
		}
	} else {
		if th := w.things[ref.Candidate.Thing]; th != nil {
			row.View = th.View
			row.Implements = w.lookup.InterfaceOf(th.Kind)
		}
	}
	if viewer.Kind == "person" {
		targetID := ref.Candidate.Workspace
		if ref.Candidate.Table == "link" {
			targetID = ref.Candidate.Thing
		}
		if byMark := w.markRows[viewer.Person][targetID]; len(byMark) > 0 {
			marks := make(map[string]any, len(byMark))
			for mName, mr := range byMark {
				marks[mName] = mr.Value
			}
			row.Marks = marks
		}
	}
	return row
}
