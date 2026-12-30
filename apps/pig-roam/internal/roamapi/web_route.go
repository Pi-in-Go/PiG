package roamapi

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Page address routing, formatting, and screen keying
// (apps/p4/src/api/v1/web/route.ts).

// PieceSegment is the path segment after which the hosted app/view's piece starts.
const PieceSegment = "-"

// ViewIDRegex validates ?view= and ?app= values.
var ViewIDRegex = regexp.MustCompile(ViewIDPattern)

// ReservedSegments are path segments reserved by the base after workspace IDs.
var ReservedSegments = map[string]bool{
	"t":          true,
	"p":          true,
	"g":          true,
	"settings":   true,
	PieceSegment: true,
}

// TargetKind identifies what a route displays.
type TargetKind string

const (
	TargetWorkspace TargetKind = "workspace"
	TargetThing     TargetKind = "thing"
	TargetPerson    TargetKind = "person"
	TargetGroup     TargetKind = "group"
)

// Target identifies a workspace, or a thing/person/group seen from a workspace.
type Target struct {
	Kind      TargetKind  `json:"kind"`
	Workspace WorkspaceID `json:"workspace"`
	Thing     ThingID     `json:"thing,omitempty"`
	Person    PersonID    `json:"person,omitempty"`
	Group     GroupID     `json:"group,omitempty"`
}

// FaceKind identifies how a target is displayed.
type FaceKind string

const (
	FaceSettings FaceKind = "settings"
	FaceApp      FaceKind = "app"
	FaceView     FaceKind = "view"
	FaceNone     FaceKind = "none"
)

// Face describes the target face: settings, app, view, or none.
type Face struct {
	Kind FaceKind `json:"kind"`
	App  ViewID   `json:"app,omitempty"`
	View ViewID   `json:"view,omitempty"`
}

// AppChoice is a Face choosing an app (?app=).
type AppChoice struct {
	App ViewID `json:"app"`
}

// RouteKind identifies the top-level kind of a parsed Route.
type RouteKind string

const (
	RouteHome    RouteKind = "home"
	RouteMe      RouteKind = "me"
	RouteTarget  RouteKind = "target"
	RouteUnknown RouteKind = "unknown"
)

// Route is the parsed representation of a page URL path + query.
type Route struct {
	Kind   RouteKind     `json:"kind"`
	App    *AppChoice    `json:"app,omitempty"`
	Path   []WorkspaceID `json:"path,omitempty"`
	Target Target        `json:"target,omitempty"`
	Face   Face          `json:"face,omitempty"`
	Piece  []string      `json:"piece,omitempty"`
	Stray  bool          `json:"stray,omitempty"`
}

// OnPiece records a hosted part's piece change ("push" or "replace").
type OnPiece func(piece []string, how string)

// ViewRoute is the piece route handed to a view or app by its host.
type ViewRoute[R any] struct {
	Value   R
	Inner   []string
	Go      func(value R, inner ...string)
	Replace func(value R, inner ...string)
}

// RouteShape defines parsing and formatting for a view or app's piece.
type RouteShape[R any] struct {
	Parse  func(segments []string) (value R, inner []string, ok bool)
	Format func(value R) []string
}

// RouteOf parses a path and optional query string into a Route.
func RouteOf(at string) Route {
	u, err := url.Parse(at)
	if err != nil {
		return Route{Kind: RouteUnknown}
	}
	segments, ok := segmentsOf(u.EscapedPath())
	if !ok {
		return Route{Kind: RouteUnknown}
	}
	q := u.Query()
	hasApp := q.Has("app")
	hasView := q.Has("view")
	if hasApp && hasView {
		return Route{Kind: RouteUnknown}
	}
	var appChoice *AppChoice
	if hasApp {
		if id, valid := choiceOf(q.Get("app")); valid {
			appChoice = &AppChoice{App: id}
		}
	}
	var viewID ViewID
	hasValidView := false
	if hasView {
		viewID, hasValidView = choiceOf(q.Get("view"))
	}

	if len(segments) == 0 {
		return Route{Kind: RouteHome, App: appChoice, Piece: []string{}}
	}
	first := segments[0]
	after := segments[1:]
	if first == "me" {
		if len(segments) == 1 {
			return Route{Kind: RouteMe}
		}
		return Route{Kind: RouteUnknown}
	}
	if first == PieceSegment {
		return Route{Kind: RouteHome, App: appChoice, Piece: after}
	}
	if first != "w" {
		return Route{Kind: RouteUnknown}
	}

	reservedIdx := -1
	for i, seg := range after {
		if ReservedSegments[seg] {
			reservedIdx = i
			break
		}
	}
	rawPath := after
	if reservedIdx >= 0 {
		rawPath = after[:reservedIdx]
	}
	if len(rawPath) == 0 {
		return Route{Kind: RouteUnknown}
	}
	path := make([]WorkspaceID, len(rawPath))
	for i, seg := range rawPath {
		path[i] = WorkspaceID(seg)
	}
	ws := path[len(path)-1]
	rest := after[len(path):]
	target := Target{Kind: TargetWorkspace, Workspace: ws}

	if len(rest) > 0 && (rest[0] == "t" || rest[0] == "p" || rest[0] == "g") {
		if len(rest) < 2 || ReservedSegments[rest[1]] {
			return Route{Kind: RouteUnknown}
		}
		target = innerTarget(ws, rest[0], rest[1])
		rest = rest[2:]
	}
	settings := len(rest) > 0 && rest[0] == "settings"
	if settings && (target.Kind == TargetPerson || target.Kind == TargetGroup) {
		return Route{Kind: RouteUnknown}
	}
	if settings {
		rest = rest[1:]
	}
	if len(rest) > 0 && rest[0] != PieceSegment {
		return Route{Kind: RouteUnknown}
	}
	piece := []string{}
	if len(rest) > 1 {
		piece = slices.Clone(rest[1:])
	}

	named := hasApp || hasView
	var face Face
	switch {
	case settings:
		face = Face{Kind: FaceSettings}
	case appChoice != nil:
		face = Face{Kind: FaceApp, App: appChoice.App}
	case hasValidView:
		face = Face{Kind: FaceView, View: viewID}
	default:
		face = Face{Kind: FaceNone}
	}
	return Route{
		Kind:   RouteTarget,
		Path:   path,
		Target: target,
		Face:   face,
		Piece:  piece,
		Stray:  settings && named,
	}
}

// TargetPath formats a target at path in face with optional piece segments.
func TargetPath(path []WorkspaceID, target Target, face Face, piece ...string) string {
	if face.Kind == "" {
		face.Kind = FaceNone
	}
	segments := make([]string, 0, 1+len(path)+4+len(piece))
	segments = append(segments, "w")
	for _, id := range path {
		segments = append(segments, string(id))
	}
	switch target.Kind {
	case TargetThing:
		segments = append(segments, "t", string(target.Thing))
	case TargetPerson:
		segments = append(segments, "p", string(target.Person))
	case TargetGroup:
		segments = append(segments, "g", string(target.Group))
	}
	if face.Kind == FaceSettings {
		segments = append(segments, "settings")
	}
	if len(piece) > 0 {
		segments = append(segments, PieceSegment)
		segments = append(segments, piece...)
	}
	return withChoice(formatPathSegments(segments), face)
}

// HomePath formats home with piece and optional app choice.
func HomePath(piece []string, app *AppChoice) string {
	path := "/"
	if len(piece) > 0 {
		segs := append([]string{PieceSegment}, piece...)
		path = formatPathSegments(segs)
	}
	face := Face{Kind: FaceNone}
	if app != nil {
		face = Face{Kind: FaceApp, App: app.App}
	}
	return withChoice(path, face)
}

func segmentsOf(escapedPath string) ([]string, bool) {
	if escapedPath == "" {
		return []string{}, true
	}
	raw := strings.Split(escapedPath, "/")
	out := make([]string, 0, len(raw))
	for _, seg := range raw {
		if seg == "" {
			continue
		}
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return nil, false
		}
		out = append(out, decoded)
	}
	return out, true
}

func choiceOf(value string) (ViewID, bool) {
	if IsValidViewID(value) {
		return ViewID(value), true
	}
	return "", false
}

func innerTarget(ws WorkspaceID, kind, id string) Target {
	switch kind {
	case "t":
		return Target{Kind: TargetThing, Workspace: ws, Thing: ThingID(id)}
	case "p":
		return Target{Kind: TargetPerson, Workspace: ws, Person: PersonID(id)}
	case "g":
		return Target{Kind: TargetGroup, Workspace: ws, Group: GroupID(id)}
	default:
		return Target{Kind: TargetWorkspace, Workspace: ws}
	}
}

func withChoice(path string, face Face) string {
	switch face.Kind {
	case FaceApp:
		return path + "?app=" + string(face.App)
	case FaceView:
		return path + "?view=" + string(face.View)
	default:
		return path
	}
}

func formatPathSegments(segments []string) string {
	if len(segments) == 0 {
		return "/"
	}
	encoded := make([]string, len(segments))
	for i, seg := range segments {
		// Go's url.PathEscape preserves ':' and encodes '@', '/', ' ', etc.
		// Still normalize any %3A back to ':' and encode '@' just like JS encodeURIComponent.
		e := url.QueryEscape(seg)
		e = strings.ReplaceAll(e, "+", "%20")
		e = strings.ReplaceAll(e, "%3A", ":")
		encoded[i] = e
	}
	return "/" + strings.Join(encoded, "/")
}

const entryStateField = "p4entry"

// EntryKeyOf extracts the p4entry screen key from a history entry state map.
func EntryKeyOf(state any) string {
	m, ok := state.(map[string]any)
	if !ok || m == nil {
		return ""
	}
	k, _ := m[entryStateField].(string)
	return k
}

// KeyedState returns a copy of state carrying its existing p4entry key, or a new UUID key.
func KeyedState(state any) map[string]any {
	out := make(map[string]any)
	if m, ok := state.(map[string]any); ok && m != nil {
		for k, v := range m {
			out[k] = v
		}
	}
	if EntryKeyOf(out) == "" {
		out[entryStateField] = uuid.NewString()
	}
	return out
}

// StartHistoryOf initializes the SheetCoordinator and ensures the settled entry
// carries a p4entry screen key (apps/p4/src/api/v1/web/route.ts:201).
func StartHistoryOf(win HistoryWindow) *SheetCoordinator {
	sheets := SheetsOf(win)
	HistoryOf(win).Replace("", func(state any) (map[string]any, bool) {
		if EntryKeyOf(state) == "" {
			return KeyedState(state), true
		}
		return nil, false
	})
	return sheets
}
