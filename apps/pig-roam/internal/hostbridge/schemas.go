package hostbridge

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
)

// Schema bounds from ERNDL-1474.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts.
const (
	// MaxLength is the upper bound for any viewport length or coordinate.
	MaxLength float64 = 100_000

	// MaxRegions is the maximum number of host-control regions in Values.
	MaxRegions = 16

	// MaxRegionID is the maximum code-point length of a region ID.
	MaxRegionID = 64

	// MaxLinkBase is the maximum code-point length of Values.LinkBase.
	MaxLinkBase = 2_048

	// KeyMax is the maximum code-point length of a route key.
	KeyMax = 2_048

	// TitleMax is the maximum code-point length of a route title.
	TitleMax = 256

	// DragFilesMax is the maximum number of files one drag offers the host.
	DragFilesMax = 100

	// MaxFileID is the maximum code-point length of a dragged file's opaque ID.
	MaxFileID = 64

	// MaxFileName is the maximum code-point length of a dragged file's name.
	MaxFileName = 255

	// MaxDownloadURL is the maximum code-point length of a download URL answer.
	MaxDownloadURL = 8_192
)

// Rect is a rectangle in the viewport.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Rect`).
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Point is a point in the viewport.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Point`).
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Insets represents safe-area insets on all four viewport edges.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Values.insets`).
type Insets struct {
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
}

// Region is an unusable area occupied by a host control, identified by ID.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Values.regions[i]`).
type Region struct {
	ID     string  `json:"id"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Values is what the host gives the page: safe-area insets, titlebar area, host-control regions,
// and an optional link base (Radius only).
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Values`).
type Values struct {
	Insets                 Insets   `json:"insets"`
	TitlebarArea           Rect     `json:"titlebarArea"`
	TitlebarAreaInsetRight *float64 `json:"titlebarAreaInsetRight,omitempty"`
	Regions                []Region `json:"regions"`
	LinkBase               *string  `json:"linkBase,omitempty"`
}

// Appearance is the page's light or dark preference.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Appearance`).
type Appearance string

const (
	AppearanceSystem Appearance = "system"
	AppearanceLight  Appearance = "light"
	AppearanceDark   Appearance = "dark"
)

// IsValidAppearance reports whether a is one of system, light, dark.
func IsValidAppearance(a string) bool {
	return a == string(AppearanceSystem) || a == string(AppearanceLight) || a == string(AppearanceDark)
}

// RouteEntry describes how a move changed the page's history.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`RouteEntry`).
type RouteEntry string

const (
	RouteEntryPush    RouteEntry = "push"
	RouteEntryReplace RouteEntry = "replace"
)

// IsValidRouteEntry reports whether e is push or replace.
func IsValidRouteEntry(e string) bool {
	return e == string(RouteEntryPush) || e == string(RouteEntryReplace)
}

// Capability names a bridge capability spoken by the page.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Capability`).
type Capability string

const (
	CapabilityPointer  Capability = "pointer"
	CapabilityRoute    Capability = "route"
	CapabilitySignIn   Capability = "signIn"
	CapabilityFileDrag Capability = "fileDrag"
)

// DragFile identifies a single file offered by the page during a drag starting in the document.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`PageMessage` `drag.files[i]`).
type DragFile struct {
	File string `json:"file"`
	Name string `json:"name"`
}

// HostMessage is a message sent from the host to the page.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`HostMessage`).
type HostMessage struct {
	Kind         string     `json:"kind"`
	Version      int        `json:"version"`
	Sequence     int64      `json:"sequence,omitempty"`
	Values       *Values    `json:"values,omitempty"`
	Capabilities []string   `json:"capabilities,omitempty"`
	Ask          int64      `json:"ask,omitempty"`
	At           *Point     `json:"at,omitempty"`
	Key          string     `json:"key,omitempty"`
	Entry        RouteEntry `json:"entry,omitempty"`
	File         string     `json:"file,omitempty"`
}

// PageMessage is a message sent from the page to the host.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`PageMessage`).
type PageMessage struct {
	Kind       string     `json:"kind"`
	Version    int        `json:"version"`
	Appearance Appearance `json:"appearance,omitempty"`
	Preference Appearance `json:"preference,omitempty"`
	Sequence   int64      `json:"sequence,omitempty"`
	Ask        int64      `json:"ask,omitempty"`
	Control    *Rect      `json:"control,omitempty"`
	Key        string     `json:"key,omitempty"`
	Title      string     `json:"title,omitempty"`
	Entry      RouteEntry `json:"entry,omitempty"`
	Files      []DragFile `json:"files,omitempty"`
	URL        *string    `json:"url,omitempty"`
}

// ReadingKind describes how a side takes a message sent by the other side.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Reading`).
type ReadingKind string

const (
	ReadingTake    ReadingKind = "take"
	ReadingIgnore  ReadingKind = "ignore"
	ReadingReport  ReadingKind = "report"
	ReadingForeign ReadingKind = "foreign"
)

// Reading is the trust-boundary classification of an incoming message.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`Reading<T>`).
type Reading[T any] struct {
	Kind    ReadingKind
	Message T
	Why     string
	Version int64
}

var hostKinds = map[string]bool{
	"hello":    true,
	"values":   true,
	"pointer":  true,
	"navigate": true,
	"download": true,
	"over":     true,
	"drop":     true,
}

var pageKinds = map[string]bool{
	"hello":      true,
	"ready":      true,
	"appearance": true,
	"bye":        true,
	"pointer":    true,
	"route":      true,
	"signedOut":  true,
	"drag":       true,
	"download":   true,
}

// IsValidFileName reports whether name is a safe dragged file name: 1 to 255 code points, no `/` or
// NUL byte, and never `.` or `..`.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`FileName`).
func IsValidFileName(name string) bool {
	if _, ok := parseBoundedString(name, 1, MaxFileName); !ok {
		return false
	}
	if name == "." || name == ".." {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] == '/' || name[i] == 0 {
			return false
		}
	}
	return true
}

// IsRouteKey reports whether key is a route of the page's own that a host may name: a plain
// absolute path with an optional query, at most 2,048 code points, no `//` prefix, no backslash,
// ASCII control character, or fragment, and no `.` or `..` path segment (also percent-encoded).
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`isRouteKey`).
func IsRouteKey(key string) bool {
	if key == "" || CodePointsEnd(key, KeyMax) < len(key) {
		return false
	}
	if !strings.HasPrefix(key, "/") || strings.HasPrefix(key, "//") {
		return false
	}
	for i := 0; i < len(key); i++ {
		b := key[i]
		if b == '\\' || b == '#' || b < 0x20 || b == 0x7f {
			return false
		}
	}
	pathPart := key
	if idx := strings.IndexByte(key, '?'); idx >= 0 {
		pathPart = key[:idx]
	}
	for _, segment := range strings.Split(pathPart, "/") {
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return false
		}
		if decoded == "." || decoded == ".." || strings.ContainsRune(decoded, '\\') {
			return false
		}
	}
	return true
}

// CheckValues validates value against the Values schema. It returns an empty string if valid, or a
// diagnostic reason string if malformed.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`checkValue(Values, value)`).
func CheckValues(value any) string {
	_, why := parseValues(value, "")
	return why
}

// ReadHostMessage parses and validates value, whatever the host sent, at the page's trust boundary.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`readHostMessage`).
func ReadHostMessage(value any) Reading[HostMessage] {
	if !InThisVersion(value) {
		return Reading[HostMessage]{Kind: ReadingIgnore}
	}
	m := value.(map[string]any)
	kind, ok := m["kind"].(string)
	if !ok || !hostKinds[kind] {
		return Reading[HostMessage]{Kind: ReadingIgnore}
	}

	msg := HostMessage{Kind: kind, Version: Version}
	switch kind {
	case "hello":
		if why := checkExactKeys(m, "kind", "version", "sequence", "values", "capabilities"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		seq, ok := parseSequence(m["sequence"])
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/sequence: expected integer in [1, 2^53 - 1]"}
		}
		vals, why := parseValues(m["values"], "/values")
		if why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		caps, why := parseCapabilities(m["capabilities"], "/capabilities")
		if why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		if dup := repeatedRegion(vals); dup != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: fmt.Sprintf("/values/regions: the id %s repeats", dup)}
		}
		msg.Sequence = seq
		msg.Values = &vals
		msg.Capabilities = caps

	case "values":
		if why := checkExactKeys(m, "kind", "version", "sequence", "values"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		seq, ok := parseSequence(m["sequence"])
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/sequence: expected integer in [1, 2^53 - 1]"}
		}
		vals, why := parseValues(m["values"], "/values")
		if why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		if dup := repeatedRegion(vals); dup != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: fmt.Sprintf("/values/regions: the id %s repeats", dup)}
		}
		msg.Sequence = seq
		msg.Values = &vals

	case "pointer":
		if why := checkExactKeys(m, "kind", "version", "ask", "at"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		ask, ok := parseSequence(m["ask"])
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/ask: expected integer in [1, 2^53 - 1]"}
		}
		atRaw := m["at"]
		if atRaw != nil {
			pt, why := parsePoint(atRaw, "/at")
			if why != "" {
				return Reading[HostMessage]{Kind: ReadingReport, Why: why}
			}
			msg.At = &pt
		}
		msg.Ask = ask

	case "navigate":
		if why := checkExactKeys(m, "kind", "version", "key", "entry"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		key, ok := parseBoundedString(m["key"], 1, KeyMax)
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/key: expected string of 1 to 2048 code points"}
		}
		entry, ok := m["entry"].(string)
		if !ok || !IsValidRouteEntry(entry) {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/entry: expected push or replace"}
		}
		msg.Key = key
		msg.Entry = RouteEntry(entry)

	case "download":
		if why := checkExactKeys(m, "kind", "version", "ask", "file"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		ask, ok := parseSequence(m["ask"])
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/ask: expected integer in [1, 2^53 - 1]"}
		}
		fileID, ok := parseBoundedString(m["file"], 1, MaxFileID)
		if !ok {
			return Reading[HostMessage]{Kind: ReadingReport, Why: "/file: expected string of 1 to 64 code points"}
		}
		msg.Ask = ask
		msg.File = fileID

	case "over":
		if why := checkExactKeys(m, "kind", "version", "at"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		if atRaw := m["at"]; atRaw != nil {
			pt, why := parsePoint(atRaw, "/at")
			if why != "" {
				return Reading[HostMessage]{Kind: ReadingReport, Why: why}
			}
			msg.At = &pt
		}

	case "drop":
		if why := checkExactKeys(m, "kind", "version", "at"); why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		pt, why := parsePoint(m["at"], "/at")
		if why != "" {
			return Reading[HostMessage]{Kind: ReadingReport, Why: why}
		}
		msg.At = &pt
	}

	return Reading[HostMessage]{Kind: ReadingTake, Message: msg}
}

// ReadPageMessage parses and validates value, whatever the page sent, at a host's trust boundary.
// Upstream: apps/p4/plugins/host-bridge/spec/schemas.ts (`readPageMessage`).
func ReadPageMessage(value any) Reading[PageMessage] {
	if !InThisVersion(value) {
		if m, ok := value.(map[string]any); ok && m != nil {
			if k, _ := m["kind"].(string); k == "hello" {
				if ver, okVer := isSafeJSInt(m["version"]); okVer {
					return Reading[PageMessage]{Kind: ReadingForeign, Version: ver}
				}
			}
		}
		return Reading[PageMessage]{Kind: ReadingIgnore}
	}
	m := value.(map[string]any)
	kind, ok := m["kind"].(string)
	if !ok || !pageKinds[kind] {
		return Reading[PageMessage]{Kind: ReadingIgnore}
	}

	msg := PageMessage{Kind: kind, Version: Version}
	switch kind {
	case "hello":
		if why := checkExactKeys(m, "kind", "version", "appearance"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		app, ok := m["appearance"].(string)
		if !ok || !IsValidAppearance(app) {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/appearance: expected system, light, or dark"}
		}
		msg.Appearance = Appearance(app)

	case "ready", "signedOut":
		if why := checkExactKeys(m, "kind", "version", "sequence"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		seq, ok := parseSequence(m["sequence"])
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/sequence: expected integer in [1, 2^53 - 1]"}
		}
		msg.Sequence = seq

	case "appearance":
		if why := checkExactKeys(m, "kind", "version", "preference"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		pref, ok := m["preference"].(string)
		if !ok || !IsValidAppearance(pref) {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/preference: expected system, light, or dark"}
		}
		msg.Preference = Appearance(pref)

	case "bye":
		if why := checkExactKeys(m, "kind", "version"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}

	case "pointer":
		if why := checkExactKeys(m, "kind", "version", "sequence", "ask", "control"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		seq, ok := parseSequence(m["sequence"])
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/sequence: expected integer in [1, 2^53 - 1]"}
		}
		ask, ok := parseSequence(m["ask"])
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/ask: expected integer in [1, 2^53 - 1]"}
		}
		ctrlRaw := m["control"]
		if ctrlRaw != nil {
			r, why := parseRect(ctrlRaw, "/control")
			if why != "" {
				return Reading[PageMessage]{Kind: ReadingReport, Why: why}
			}
			msg.Control = &r
		}
		msg.Sequence = seq
		msg.Ask = ask

	case "route":
		if why := checkExactKeys(m, "kind", "version", "key", "title", "entry"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		key, ok := parseBoundedString(m["key"], 1, KeyMax)
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/key: expected string of 1 to 2048 code points"}
		}
		title, ok := parseBoundedString(m["title"], 0, TitleMax)
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/title: expected string of at most 256 code points"}
		}
		entry, ok := m["entry"].(string)
		if !ok || !IsValidRouteEntry(entry) {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/entry: expected push or replace"}
		}
		msg.Key = key
		msg.Title = title
		msg.Entry = RouteEntry(entry)

	case "drag":
		if why := checkExactKeys(m, "kind", "version", "files"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		files, why := parseDragFiles(m["files"], "/files")
		if why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		msg.Files = files

	case "download":
		if why := checkExactKeys(m, "kind", "version", "ask", "url"); why != "" {
			return Reading[PageMessage]{Kind: ReadingReport, Why: why}
		}
		ask, ok := parseSequence(m["ask"])
		if !ok {
			return Reading[PageMessage]{Kind: ReadingReport, Why: "/ask: expected integer in [1, 2^53 - 1]"}
		}
		if urlRaw := m["url"]; urlRaw != nil {
			u, ok := parseBoundedString(urlRaw, 1, MaxDownloadURL)
			if !ok {
				return Reading[PageMessage]{Kind: ReadingReport, Why: "/url: expected string of 1 to 8192 code points"}
			}
			msg.URL = &u
		}
		msg.Ask = ask
	}

	return Reading[PageMessage]{Kind: ReadingTake, Message: msg}
}

func repeatedRegion(values Values) string {
	seen := make(map[string]struct{}, len(values.Regions))
	for _, r := range values.Regions {
		if _, exists := seen[r.ID]; exists {
			return r.ID
		}
		seen[r.ID] = struct{}{}
	}
	return ""
}

func checkExactKeys(m map[string]any, allowed ...string) string {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, k := range allowed {
		allowedSet[k] = struct{}{}
		if _, ok := m[k]; !ok {
			return fmt.Sprintf("/%s: missing required property", k)
		}
	}
	for k := range m {
		if _, ok := allowedSet[k]; !ok {
			return fmt.Sprintf("/%s: unexpected property", k)
		}
	}
	return ""
}

func parseSequence(v any) (int64, bool) {
	n, ok := asExactInt64(v)
	if !ok || n < 1 || n > MaxSequence {
		return 0, false
	}
	return n, true
}

func parseDragFiles(v any, path string) ([]DragFile, string) {
	raw, ok := asAnySlice(v)
	if !ok {
		return nil, path + ": expected array"
	}
	if len(raw) < 1 || len(raw) > DragFilesMax {
		return nil, fmt.Sprintf("%s: expected 1 to %d items", path, DragFilesMax)
	}
	out := make([]DragFile, len(raw))
	for i, item := range raw {
		itemPath := fmt.Sprintf("%s/%d", path, i)
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			return nil, itemPath + ": expected object"
		}
		if why := checkExactKeys(m, "file", "name"); why != "" {
			return nil, itemPath + why
		}
		fileID, ok := parseBoundedString(m["file"], 1, MaxFileID)
		if !ok {
			return nil, itemPath + "/file: expected string of 1 to 64 code points"
		}
		name, ok := m["name"].(string)
		if !ok || !IsValidFileName(name) {
			return nil, itemPath + "/name: expected valid file name of 1 to 255 code points"
		}
		out[i] = DragFile{File: fileID, Name: name}
	}
	return out, ""
}

func parseLength(v any) (float64, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		f = float64(n)
	case int8:
		f = float64(n)
	case int16:
		f = float64(n)
	case int32:
		f = float64(n)
	case int64:
		f = float64(n)
	case uint:
		f = float64(n)
	case uint8:
		f = float64(n)
	case uint16:
		f = float64(n)
	case uint32:
		f = float64(n)
	case uint64:
		f = float64(n)
	case json.Number:
		parsed, err := n.Float64()
		if err != nil {
			return 0, false
		}
		f = parsed
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > MaxLength {
		return 0, false
	}
	return f, true
}

func parseBoundedString(v any, minCP, maxCP int) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	if minCP > 0 && len(s) == 0 {
		return "", false
	}
	if CodePointsEnd(s, maxCP) < len(s) {
		return "", false
	}
	if minCP > 0 && CountCodePoints(s) < minCP {
		return "", false
	}
	return s, true
}

func parsePoint(v any, path string) (Point, string) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return Point{}, path + ": expected object"
	}
	if why := checkExactKeys(m, "x", "y"); why != "" {
		return Point{}, path + why
	}
	x, okX := parseLength(m["x"])
	if !okX {
		return Point{}, path + "/x: expected length in [0, 100000]"
	}
	y, okY := parseLength(m["y"])
	if !okY {
		return Point{}, path + "/y: expected length in [0, 100000]"
	}
	return Point{X: x, Y: y}, ""
}

func parseRect(v any, path string) (Rect, string) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return Rect{}, path + ": expected object"
	}
	if why := checkExactKeys(m, "x", "y", "width", "height"); why != "" {
		return Rect{}, path + why
	}
	x, ok := parseLength(m["x"])
	if !ok {
		return Rect{}, path + "/x: expected length in [0, 100000]"
	}
	y, ok := parseLength(m["y"])
	if !ok {
		return Rect{}, path + "/y: expected length in [0, 100000]"
	}
	w, ok := parseLength(m["width"])
	if !ok {
		return Rect{}, path + "/width: expected length in [0, 100000]"
	}
	h, ok := parseLength(m["height"])
	if !ok {
		return Rect{}, path + "/height: expected length in [0, 100000]"
	}
	return Rect{X: x, Y: y, Width: w, Height: h}, ""
}

func parseInsets(v any, path string) (Insets, string) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return Insets{}, path + ": expected object"
	}
	if why := checkExactKeys(m, "top", "right", "bottom", "left"); why != "" {
		return Insets{}, path + why
	}
	top, ok := parseLength(m["top"])
	if !ok {
		return Insets{}, path + "/top: expected length in [0, 100000]"
	}
	right, ok := parseLength(m["right"])
	if !ok {
		return Insets{}, path + "/right: expected length in [0, 100000]"
	}
	bottom, ok := parseLength(m["bottom"])
	if !ok {
		return Insets{}, path + "/bottom: expected length in [0, 100000]"
	}
	left, ok := parseLength(m["left"])
	if !ok {
		return Insets{}, path + "/left: expected length in [0, 100000]"
	}
	return Insets{Top: top, Right: right, Bottom: bottom, Left: left}, ""
}

func parseRegion(v any, path string) (Region, string) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return Region{}, path + ": expected object"
	}
	if why := checkExactKeys(m, "id", "x", "y", "width", "height"); why != "" {
		return Region{}, path + why
	}
	id, ok := parseBoundedString(m["id"], 1, MaxRegionID)
	if !ok {
		return Region{}, path + "/id: expected string of 1 to 64 code points"
	}
	x, ok := parseLength(m["x"])
	if !ok {
		return Region{}, path + "/x: expected length in [0, 100000]"
	}
	y, ok := parseLength(m["y"])
	if !ok {
		return Region{}, path + "/y: expected length in [0, 100000]"
	}
	w, ok := parseLength(m["width"])
	if !ok {
		return Region{}, path + "/width: expected length in [0, 100000]"
	}
	h, ok := parseLength(m["height"])
	if !ok {
		return Region{}, path + "/height: expected length in [0, 100000]"
	}
	return Region{ID: id, X: x, Y: y, Width: w, Height: h}, ""
}

func parseValues(v any, path string) (Values, string) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return Values{}, path + ": expected object"
	}
	required := map[string]bool{"insets": true, "titlebarArea": true, "regions": true}
	for k := range required {
		if _, exists := m[k]; !exists {
			return Values{}, fmt.Sprintf("%s/%s: missing required property", path, k)
		}
	}
	for k := range m {
		if !required[k] && k != "linkBase" && k != "titlebarAreaInsetRight" {
			return Values{}, fmt.Sprintf("%s/%s: unexpected property", path, k)
		}
	}
	insets, why := parseInsets(m["insets"], path+"/insets")
	if why != "" {
		return Values{}, why
	}
	titlebar, why := parseRect(m["titlebarArea"], path+"/titlebarArea")
	if why != "" {
		return Values{}, why
	}
	regionsRaw, ok := asAnySlice(m["regions"])
	if !ok {
		return Values{}, path + "/regions: expected array"
	}
	if len(regionsRaw) > MaxRegions {
		return Values{}, fmt.Sprintf("%s/regions: at most %d items allowed", path, MaxRegions)
	}
	regions := make([]Region, len(regionsRaw))
	for i, item := range regionsRaw {
		r, rWhy := parseRegion(item, fmt.Sprintf("%s/regions/%d", path, i))
		if rWhy != "" {
			return Values{}, rWhy
		}
		regions[i] = r
	}
	vals := Values{
		Insets:       insets,
		TitlebarArea: titlebar,
		Regions:      regions,
	}
	if irRaw, exists := m["titlebarAreaInsetRight"]; exists {
		ir, ok := parseLength(irRaw)
		if !ok {
			return Values{}, path + "/titlebarAreaInsetRight: expected length in [0, 100000]"
		}
		vals.TitlebarAreaInsetRight = &ir
	}
	if lbRaw, exists := m["linkBase"]; exists {
		lb, ok := parseBoundedString(lbRaw, 1, MaxLinkBase)
		if !ok {
			return Values{}, path + "/linkBase: expected string of 1 to 2048 code points"
		}
		vals.LinkBase = &lb
	}
	return vals, ""
}

func parseCapabilities(v any, path string) ([]string, string) {
	raw, ok := asAnySlice(v)
	if !ok {
		return nil, path + ": expected array"
	}
	if len(raw) > CapabilitiesMax {
		return nil, fmt.Sprintf("%s: at most %d items allowed", path, CapabilitiesMax)
	}
	caps := make([]string, len(raw))
	for i, item := range raw {
		s, ok := parseBoundedString(item, 1, CapabilityNameMax)
		if !ok {
			return nil, fmt.Sprintf("%s/%d: expected string of 1 to %d code points", path, i, CapabilityNameMax)
		}
		caps[i] = s
	}
	return caps, ""
}

func asAnySlice(v any) ([]any, bool) {
	switch s := v.(type) {
	case []any:
		if s == nil {
			return nil, false
		}
		return s, true
	case []string:
		if s == nil {
			return nil, false
		}
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out, true
	case []map[string]any:
		if s == nil {
			return nil, false
		}
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out, true
	default:
		return nil, false
	}
}
