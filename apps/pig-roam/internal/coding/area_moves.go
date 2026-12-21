package coding

import "slices"

// Upstream apps/p4/plugins/coding/area-moves.ts: the moves of a session's area:
// the stored area (`area_grid.go`) with the address's focused view in it, and
// every move that opens, focuses, arranges, closes or moves inside a view.

// AreaRouteController abstracts the page's route operations (`ViewRoute<CodingRoute>`).
type AreaRouteController interface {
	Value() CodingRoute
	Inner() []string
	Go(route CodingRoute, inner []string)
	Replace(route CodingRoute, inner []string)
}

// SideOpenOptions configures SessionSide.OpenPart / OpenThing.
type SideOpenOptions struct {
	// Focus defaults to true when nil.
	Focus *bool
}

// PieceMoveHow is how an inner view move updates browser history ("push" or "replace").
type PieceMoveHow string

const (
	PiecePush    PieceMoveHow = "push"
	PieceReplace PieceMoveHow = "replace"
)

// AreaMovesState is the headless controller implementing upstream `useAreaMoves`
// without React hooks.
type AreaMovesState struct {
	route        AreaRouteController
	conversation string
	entries      []SessionPart
	stored       AreaGrid
	setStored    func(AreaGrid)
	narrow       bool

	grid    AreaGrid
	focused PaneID
}

// NewAreaMovesState initializes an AreaMovesState and synchronizes it with the
// current route (replacing malformed/missing side parts with the transcript and
// persisting any focus changes to stored).
func NewAreaMovesState(
	route AreaRouteController,
	conversation string,
	entries []SessionPart,
	stored AreaGrid,
	setStored func(AreaGrid),
	narrow bool,
) *AreaMovesState {
	s := &AreaMovesState{
		route:        route,
		conversation: conversation,
		entries:      slices.Clone(entries),
		stored:       stored,
		setStored:    setStored,
		narrow:       narrow,
	}
	s.Sync()
	return s
}

// Sync reconciles stored grid and route (mirroring the render + effects of `useAreaMoves`).
func (s *AreaMovesState) Sync() {
	asked := FocusOfRoute(s.route.Value(), s.route.Inner())
	missing := false
	if asked.Kind == AreaFocusView && asked.View.Kind == AreaViewPart {
		missing = !s.hasEntry(asked.View.Part)
	}
	focus := asked
	if missing {
		focus = TranscriptFocus
	}
	grid, changed := WithFocused(s.stored, focus, PlacementOf(s.entries, focus))
	s.grid = grid
	if focus.Kind == AreaFocusTranscript {
		s.focused = TranscriptPane
	} else {
		s.focused = PaneOfView(focus.View)
	}
	if missing {
		s.route.Replace(TranscriptRoute(s.conversation), nil)
	}
	if changed {
		s.stored = grid
		if s.setStored != nil {
			s.setStored(grid)
		}
	}
}

// SetNarrow updates whether one view shows at a time (phone vs desktop).
func (s *AreaMovesState) SetNarrow(narrow bool) { s.narrow = narrow }

// Narrow reports whether one view shows at a time.
func (s *AreaMovesState) Narrow() bool { return s.narrow }

// Focused returns the currently focused pane id.
func (s *AreaMovesState) Focused() PaneID { return s.focused }

// ShownGrid returns the area as shown: stored with the focused view in it,
// hiding panes for side parts missing from the registry while keeping them stored.
func (s *AreaMovesState) ShownGrid() AreaGrid {
	tree, ok := KeepPanes(s.grid.Tree, func(pane PaneID) bool {
		if pane == TranscriptPane {
			return true
		}
		view, exists := s.grid.Views[pane]
		if !exists {
			return false
		}
		return view.Kind == AreaViewThing || s.hasEntry(view.Part)
	})
	if !ok {
		return s.grid
	}
	out := s.grid
	out.Tree = tree
	return out
}

// OpenParts returns the set of side part names currently open in the area.
func (s *AreaMovesState) OpenParts() map[string]bool {
	out := map[string]bool{}
	for _, view := range s.grid.Views {
		if view.Kind == AreaViewPart {
			out[view.Part] = true
		}
	}
	return out
}

// Focus focuses pane (a tab, bar, chip, or the transcript).
func (s *AreaMovesState) Focus(pane PaneID) {
	if pane == s.focused {
		return
	}
	if pane == TranscriptPane {
		s.show(nil)
		return
	}
	if view, ok := s.grid.Views[pane]; ok {
		s.show(&view)
	} else {
		s.show(nil)
	}
}

// Close closes panes; when the focus moves, the address is replaced (no Back step).
func (s *AreaMovesState) Close(panes []PaneID) {
	closedGrid, nextFocus := CloseViews(s.grid, panes, s.focused)
	s.write(closedGrid)
	if nextFocus == s.focused {
		return
	}
	if nextFocus == TranscriptPane || s.narrow {
		s.route.Replace(TranscriptRoute(s.conversation), nil)
		return
	}
	if view, ok := closedGrid.Views[nextFocus]; ok {
		s.route.Replace(RouteOfView(view, s.conversation), view.Piece)
	} else {
		s.route.Replace(TranscriptRoute(s.conversation), nil)
	}
}

// Arrange records a user drag/split/resize arrangement (area only, never focus).
func (s *AreaMovesState) Arrange(tree PaneNode) {
	s.write(Arranged(s.grid, tree))
}

// Piece updates the inner piece of pane ("push" or "replace").
func (s *AreaMovesState) Piece(pane PaneID, piece []string, how PieceMoveHow) {
	view, ok := s.grid.Views[pane]
	if !ok {
		return
	}
	if pane != s.focused {
		if how == PiecePush {
			v := view
			v.Piece = slices.Clone(piece)
			s.show(&v)
		} else if next, changed := WithPiece(s.grid, pane, piece); changed {
			s.write(next)
		}
		return
	}
	if how == PiecePush && !s.narrow {
		s.route.Go(RouteOfView(view, s.conversation), piece)
	} else {
		s.route.Replace(RouteOfView(view, s.conversation), piece)
	}
}

// MarkSeen marks pane as shown (no longer unseen).
func (s *AreaMovesState) MarkSeen(pane PaneID) {
	if next, changed := Seen(s.grid, pane); changed {
		s.write(next)
	}
}

// Toggle opens part with focus if closed, or closes it if already open.
func (s *AreaMovesState) Toggle(part string) {
	pane := PaneOfView(AreaView{Kind: AreaViewPart, Part: part})
	if _, open := s.grid.Views[pane]; open {
		s.Close([]PaneID{pane})
	} else {
		v := AreaView{Kind: AreaViewPart, Part: part, Piece: []string{}}
		s.show(&v)
	}
}

// Conversation switches to the area of conversation ("" = main) with its transcript focused.
func (s *AreaMovesState) Conversation(conversation string) {
	if s.focused == TranscriptPane && s.conversation == conversation {
		return
	}
	if conversation == "" {
		s.route.Replace(MainRoute, nil)
	} else {
		s.route.Go(CodingRoute{Kind: RouteConversation, Conversation: conversation}, nil)
	}
}

// OpenPart implements `useSessionSide().open(token, value, options)`.
func (s *AreaMovesState) OpenPart(part string, value any, hasValue bool, opts *SideOpenOptions) {
	entry, ok := s.findEntry(part)
	if !ok {
		return
	}
	pane := PaneOfView(AreaView{Kind: AreaViewPart, Part: part})
	piece := []string{}
	if existing, ok := s.grid.Views[pane]; ok {
		piece = slices.Clone(existing.Piece)
	}
	if hasValue && entry.PieceOf != nil {
		piece = entry.PieceOf(value)
	}
	s.openViewInternal(AreaView{Kind: AreaViewPart, Part: part, Piece: piece}, entry.Placement, opts)
}

// OpenThing implements `useSessionSide().open(thing, options)`.
func (s *AreaMovesState) OpenThing(thing string, opts *SideOpenOptions) {
	pane := PaneOfView(AreaView{Kind: AreaViewThing, Thing: thing})
	piece := []string{}
	if existing, ok := s.grid.Views[pane]; ok {
		piece = slices.Clone(existing.Piece)
	}
	s.openViewInternal(AreaView{Kind: AreaViewThing, Thing: thing, Piece: piece}, "", opts)
}

func (s *AreaMovesState) openViewInternal(view AreaView, placement SidePlacement, opts *SideOpenOptions) {
	focus := true
	if opts != nil && opts.Focus != nil {
		focus = *opts.Focus
	}
	if focus {
		s.show(&view)
		return
	}
	var focusedGroup PaneGroupID
	if g, ok := GroupOf(s.grid.Tree, s.focused); ok {
		focusedGroup = g.PaneGroup
	}
	next := OpenView(s.grid, view, OpenViewOptions{
		Focus:        false,
		FocusedGroup: focusedGroup,
		Placement:    placement,
	})
	s.write(next)
}

func (s *AreaMovesState) show(view *AreaView) {
	pane := TranscriptPane
	if view != nil {
		pane = PaneOfView(*view)
	}
	if pane == s.focused && (view == nil || SamePiece(view.Piece, s.route.Inner())) {
		return
	}
	between := s.narrow && s.focused != TranscriptPane && view != nil
	if view == nil {
		s.route.Go(TranscriptRoute(s.conversation), nil)
	} else if between {
		s.route.Replace(RouteOfView(*view, s.conversation), view.Piece)
	} else {
		s.route.Go(RouteOfView(*view, s.conversation), view.Piece)
	}
}

func (s *AreaMovesState) write(next AreaGrid) {
	s.grid = next
	s.stored = next
	if s.setStored != nil {
		s.setStored(next)
	}
}

func (s *AreaMovesState) findEntry(part string) (SessionPart, bool) {
	for _, e := range s.entries {
		if e.Part == part {
			return e, true
		}
	}
	return SessionPart{}, false
}

func (s *AreaMovesState) hasEntry(part string) bool {
	_, ok := s.findEntry(part)
	return ok
}

// FocusOfRoute returns what the app's route focuses: a view at inner, or the transcript.
func FocusOfRoute(value CodingRoute, inner []string) AreaFocus {
	piece := slices.Clone(inner)
	if piece == nil {
		piece = []string{}
	}
	switch value.Kind {
	case RouteSide:
		return AreaFocus{Kind: AreaFocusView, View: AreaView{Kind: AreaViewPart, Part: value.Part, Piece: piece}}
	case RouteThing:
		return AreaFocus{Kind: AreaFocusView, View: AreaView{Kind: AreaViewThing, Thing: value.Thing, Piece: piece}}
	default:
		return TranscriptFocus
	}
}

// PlacementOf returns where focus opens the first time: its side entry's placement, or "".
func PlacementOf(entries []SessionPart, focus AreaFocus) SidePlacement {
	if focus.Kind == AreaFocusTranscript || focus.View.Kind != AreaViewPart {
		return ""
	}
	for _, entry := range entries {
		if entry.Part == focus.View.Part {
			return entry.Placement
		}
	}
	return ""
}

// TranscriptRoute returns the app's route focusing the transcript of conversation's area.
func TranscriptRoute(conversation string) CodingRoute {
	if conversation == "" {
		return MainRoute
	}
	return CodingRoute{Kind: RouteConversation, Conversation: conversation}
}

// RouteOfView returns the app's route naming view in conversation's area.
func RouteOfView(view AreaView, conversation string) CodingRoute {
	if view.Kind == AreaViewPart {
		return CodingRoute{Kind: RouteSide, Part: view.Part, Conversation: conversation}
	}
	return CodingRoute{Kind: RouteThing, Thing: view.Thing, Conversation: conversation}
}
