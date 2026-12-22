package hostbridge

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
)

// InteractiveSelectors lists the exact CSS selectors from upstream controls.ts that mark an
// element (or any descendant of it) as an interactive control.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`INTERACTIVE`).
var InteractiveSelectors = []string{
	":any-link",
	"button",
	"input",
	"textarea",
	"select",
	"summary",
	"label",
	`[role~="button" i]`,
	`[role~="link" i]`,
	`[role~="tab" i]`,
	`[role~="menuitem" i]`,
	`[role~="menuitemcheckbox" i]`,
	`[role~="menuitemradio" i]`,
	`[role~="option" i]`,
	`[role~="treeitem" i]`,
	`[role~="checkbox" i]`,
	`[role~="radio" i]`,
	`[role~="switch" i]`,
	`[role~="slider" i]`,
	`[role~="combobox" i]`,
	`[role~="textbox" i]`,
	`[role~="searchbox" i]`,
	`[role~="spinbutton" i]`,
	`[tabindex]:not([tabindex="-1"])`,
	`[contenteditable]:not([contenteditable="false" i])`,
	"iframe",
	"video",
	"audio",
}

// InteractiveSelector is the comma-joined CSS selector string matching INTERACTIVE in controls.ts.
var InteractiveSelector = strings.Join(InteractiveSelectors, ", ")

var interactiveTags = map[string]bool{
	"button":   true,
	"input":    true,
	"textarea": true,
	"select":   true,
	"summary":  true,
	"label":    true,
	"iframe":   true,
	"video":    true,
	"audio":    true,
}

var interactiveRoles = map[string]bool{
	"button":           true,
	"link":             true,
	"tab":              true,
	"menuitem":         true,
	"menuitemcheckbox": true,
	"menuitemradio":    true,
	"option":           true,
	"treeitem":         true,
	"checkbox":         true,
	"radio":            true,
	"switch":           true,
	"slider":           true,
	"combobox":         true,
	"textbox":          true,
	"searchbox":        true,
	"spinbutton":       true,
}

// DOMNode models a DOM element for titlebar hit-testing and `--app-region` inheritance.
type DOMNode struct {
	Tag             string
	HasHref         bool // matches :any-link for <a> and <area>
	Role            string
	HasTabIndex     bool
	TabIndex        string
	HasContentEdit  bool
	ContentEditable string
	AppRegion       string // own `--app-region` ("drag", "no-drag", or "" to inherit)
	Rect            Rect
	Parent          *DOMNode
}

// HitTester provides viewport geometry, hit-testing, and computed `--app-region` lookup.
type HitTester interface {
	ElementFromPoint(x, y float64) *DOMNode
	ViewportSize() (width, height float64)
	AppRegion(node *DOMNode) string
}

// FrameScheduler abstracts requestAnimationFrame / cancelAnimationFrame.
type FrameScheduler interface {
	RequestAnimationFrame(cb func()) int
	CancelAnimationFrame(id int)
}

// InheritedAppRegion resolves a node's inherited `--app-region` CSS custom property, trimmed.
func InheritedAppRegion(node *DOMNode) string {
	for cur := node; cur != nil; cur = cur.Parent {
		if r := strings.TrimSpace(cur.AppRegion); r != "" {
			return r
		}
	}
	return ""
}

// IsInteractive reports whether node matches INTERACTIVE from controls.ts.
func IsInteractive(node *DOMNode) bool {
	if node == nil {
		return false
	}
	tag := strings.ToLower(node.Tag)
	if interactiveTags[tag] {
		return true
	}
	// :any-link matches <a> and <area> elements with an href attribute.
	if (tag == "a" || tag == "area") && node.HasHref {
		return true
	}
	if node.Role != "" {
		for _, tok := range strings.Fields(node.Role) {
			if interactiveRoles[strings.ToLower(tok)] {
				return true
			}
		}
	}
	if node.HasTabIndex && node.TabIndex != "-1" {
		return true
	}
	if node.HasContentEdit && !strings.EqualFold(node.ContentEditable, "false") {
		return true
	}
	return false
}

// ClosestInteractive walks node and its ancestors returning the nearest interactive element.
func ClosestInteractive(node *DOMNode) *DOMNode {
	for cur := node; cur != nil; cur = cur.Parent {
		if IsInteractive(cur) {
			return cur
		}
	}
	return nil
}

// Marked resolves a non-interactive hit element's `--app-region` mark: returns nil in a region
// marked "drag", the outermost ancestor marked "no-drag", or hit itself if unmarked.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`marked`).
func Marked(hit *DOMNode, regionFn func(*DOMNode) string) *DOMNode {
	if hit == nil {
		return nil
	}
	switch strings.TrimSpace(regionFn(hit)) {
	case "drag":
		return nil
	case "no-drag":
		outer := hit
		for outer.Parent != nil && strings.TrimSpace(regionFn(outer.Parent)) == "no-drag" {
			outer = outer.Parent
		}
		return outer
	default:
		return hit
	}
}

// ControlAt computes the bounding box of the control at point at, or nil when the window may drag
// from at. Returns a 1x1 dot when nothing is hit (e.g. document scrollbar) or neither the control
// nor the hit box holds the point (e.g. transformed element).
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`controlAt`).
func ControlAt(tester HitTester, at Point) *Rect {
	hit := tester.ElementFromPoint(at.xOrZero(), at.yOrZero())
	if hit == nil {
		d := Dot(at)
		return &d
	}
	control := ClosestInteractive(hit)
	if control == nil {
		control = Marked(hit, tester.AppRegion)
	}
	if control == nil {
		return nil
	}
	vw, vh := tester.ViewportSize()
	viewport := Rect{X: 0, Y: 0, Width: vw, Height: vh}
	for _, el := range []*DOMNode{control, hit} {
		if box, ok := Clipped(el.Rect, viewport); ok && Holds(box, at) {
			return &box
		}
	}
	d := Dot(at)
	return &d
}

// TitlebarPointerAction describes the host window action triggered by a pointer click in the
// titlebar area under ERNDL-1209 `--app-region: drag` rules.
type TitlebarPointerAction string

const (
	TitlebarActionNone TitlebarPointerAction = "none"
	TitlebarActionDrag TitlebarPointerAction = "drag"
	TitlebarActionZoom TitlebarPointerAction = "zoom"
)

// CanDragAt reports whether point at lies in a non-interactive `--app-region: drag` region.
func CanDragAt(tester HitTester, at Point) bool {
	if tester == nil {
		return false
	}
	return ControlAt(tester, at) == nil
}

// ResolveTitlebarAction determines whether a pointer press at point at with mouse button (0 = primary)
// and clickCount (1 = single click, 2 = double click) should drag the window, toggle window zoom,
// or pass through to page controls.
func ResolveTitlebarAction(tester HitTester, at Point, button int, clickCount int) TitlebarPointerAction {
	if button != 0 || clickCount < 1 || !CanDragAt(tester, at) {
		return TitlebarActionNone
	}
	if clickCount >= 2 {
		return TitlebarActionZoom
	}
	return TitlebarActionDrag
}

func (p Point) xOrZero() float64 { return p.X }
func (p Point) yOrZero() float64 { return p.Y }

// Dot returns a 1x1 pixel box anchored at floor(at).
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`dot`).
func Dot(at Point) Rect {
	return Rect{
		X:      math.Floor(at.X),
		Y:      math.Floor(at.Y),
		Width:  1,
		Height: 1,
	}
}

// SameRect reports whether a and b have identical coordinates and dimensions.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`sameRect`).
func SameRect(a, b Rect) bool {
	return a.X == b.X && a.Y == b.Y && a.Width == b.Width && a.Height == b.Height
}

// Holds reports whether box contains point at (half-open on right and bottom edges).
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`holds`).
func Holds(box Rect, at Point) bool {
	return at.X >= box.X && at.X < box.X+box.Width && at.Y >= box.Y && at.Y < box.Y+box.Height
}

// Clipped intersects box with area and rounds edges outwards to whole pixels. Returns false when
// box and area do not overlap.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`clipped`).
func Clipped(box, area Rect) (Rect, bool) {
	left := math.Max(box.X, area.X)
	top := math.Max(box.Y, area.Y)
	right := math.Min(box.X+box.Width, area.X+area.Width)
	bottom := math.Min(box.Y+box.Height, area.Y+area.Height)
	if right <= left || bottom <= top {
		return Rect{}, false
	}
	x := math.Floor(left)
	y := math.Floor(top)
	return Rect{
		X:      x,
		Y:      y,
		Width:  math.Ceil(right) - x,
		Height: math.Ceil(bottom) - y,
	}, true
}

type pointerState struct {
	point Point
	ask   int64
}

// TitlebarControls answers the app's pointer in the titlebar area with the control under it,
// immediately upon pointer arrival and then once per animation frame while the pointer rests.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`TitlebarControls`).
type TitlebarControls struct {
	tester    HitTester
	scheduler FrameScheduler
	report    func(ask int64, control *Rect)

	at      *pointerState
	hasLast bool
	last    *Rect
	frame   int
}

// NewTitlebarControls constructs a TitlebarControls controller wired to tester, scheduler, and report.
func NewTitlebarControls(tester HitTester, scheduler FrameScheduler, report func(ask int64, control *Rect)) *TitlebarControls {
	return &TitlebarControls{
		tester:    tester,
		scheduler: scheduler,
		report:    report,
	}
}

// Pointer records the app's pointer numbered ask at point at, or left the titlebar area (at == nil).
// Answers immediately and schedules frame-by-frame tracking while at != nil.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`TitlebarControls.pointer`).
func (tc *TitlebarControls) Pointer(ask int64, at *Point) {
	tc.cancelFrame()
	if at == nil {
		tc.at = nil
	} else {
		p := *at
		tc.at = &pointerState{point: p, ask: ask}
	}
	tc.hasLast = false
	tc.last = nil
	tc.answer()
}

// Stop stops frame-by-frame tracking.
// Upstream: apps/p4/plugins/host-bridge/controls.ts (`TitlebarControls.stop`).
func (tc *TitlebarControls) Stop() {
	tc.cancelFrame()
}

func (tc *TitlebarControls) cancelFrame() {
	if tc.frame != 0 && tc.scheduler != nil {
		tc.scheduler.CancelAnimationFrame(tc.frame)
	}
	tc.frame = 0
}

func (tc *TitlebarControls) answer() {
	at := tc.at
	if at == nil {
		return
	}
	control := ControlAt(tc.tester, at.point)
	changed := !tc.hasLast
	if !changed {
		if tc.last == nil || control == nil {
			changed = tc.last != control
		} else {
			changed = !SameRect(*tc.last, *control)
		}
	}
	if changed {
		tc.hasLast = true
		if control == nil {
			tc.last = nil
		} else {
			cp := *control
			tc.last = &cp
		}
		if tc.report != nil {
			tc.report(at.ask, control)
		}
	}
	if tc.scheduler != nil {
		tc.frame = tc.scheduler.RequestAnimationFrame(func() {
			tc.answer()
		})
	}
}

// OfferedFile is a file offered by a drag starting on the page. Download URLs are created lazily
// only when the host asks.
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`OfferedFile`).
type OfferedFile struct {
	Name string
	URL  func() (string, error)
}

// FileDragMessage is a `drag` or `download` message emitted by FileDrag (without the bridge version
// header, which the caller attaches on send).
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`FileDragMessage`).
type FileDragMessage struct {
	Kind  string     `json:"kind"` // "drag" or "download"
	Files []DragFile `json:"files,omitempty"`
	Ask   int64      `json:"ask,omitempty"`
	URL   *string    `json:"url,omitempty"`
}

// MarshalJSON guarantees "download" frames emit explicit `"url": null` when URL is nil
// (matching host-bridge schema checkExactKeys) while "drag" frames emit `{ kind, files }`.
func (m FileDragMessage) MarshalJSON() ([]byte, error) {
	if m.Kind == "download" {
		return json.Marshal(struct {
			Kind string  `json:"kind"`
			Ask  int64   `json:"ask"`
			URL  *string `json:"url"`
		}{
			Kind: m.Kind,
			Ask:  m.Ask,
			URL:  m.URL,
		})
	}
	return json.Marshal(struct {
		Kind  string     `json:"kind"`
		Files []DragFile `json:"files,omitempty"`
	}{
		Kind:  m.Kind,
		Files: m.Files,
	})
}

// FileDrag implements the page side of the `fileDrag` capability: it tracks the latest drag's
// offered files, answers host `download` asks lazily, and ignores stale asks after a newer drag or
// Stop.
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`FileDrag`).
type FileDrag struct {
	mu    sync.Mutex
	send  func(FileDragMessage)
	files map[string]OfferedFile
	drags int64
	stops int64
}

// NewFileDrag constructs a FileDrag coordinator wired to send.
func NewFileDrag(send func(FileDragMessage)) *FileDrag {
	return &FileDrag{
		send:  send,
		files: make(map[string]OfferedFile),
	}
}

// Offer records the first DragFilesMax valid files for the drag starting now and sends a `drag`
// message if any remain. Returns true if at least one file was offered.
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`FileDrag.offer`).
func (fd *FileDrag) Offer(files []OfferedFile) bool {
	fd.mu.Lock()
	fd.drags++
	dragNum := fd.drags
	next := make(map[string]OfferedFile)
	dragFiles := make([]DragFile, 0, len(files))
	for _, f := range files {
		if !IsValidFileName(f.Name) {
			continue
		}
		if len(dragFiles) >= DragFilesMax {
			break
		}
		id := fmt.Sprintf("%d.%d", dragNum, len(dragFiles)+1)
		next[id] = f
		dragFiles = append(dragFiles, DragFile{File: id, Name: f.Name})
	}
	fd.files = next
	send := fd.send
	fd.mu.Unlock()

	if len(dragFiles) == 0 {
		return false
	}
	if send != nil {
		send(FileDragMessage{Kind: "drag", Files: dragFiles})
	}
	return true
}

// Ask resolves the download URL for file in the latest drag and replies with a `download` message
// carrying ask and the URL (or nil when unknown, refused, or errored). Answers produced after Stop
// are dropped silently.
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`FileDrag.ask`).
func (fd *FileDrag) Ask(ask int64, file string) {
	fd.mu.Lock()
	offered, ok := fd.files[file]
	stops := fd.stops
	send := fd.send
	fd.mu.Unlock()

	if !ok || offered.URL == nil {
		if send != nil {
			send(FileDragMessage{Kind: "download", Ask: ask, URL: nil})
		}
		return
	}

	var urlPtr *string
	if u, err := offered.URL(); err == nil && u != "" {
		urlCopy := u
		urlPtr = &urlCopy
	}

	fd.mu.Lock()
	stopped := fd.stops != stops
	fd.mu.Unlock()
	if stopped || send == nil {
		return
	}
	send(FileDragMessage{Kind: "download", Ask: ask, URL: urlPtr})
}

// Stop forgets the latest drag's files so subsequent or in-flight asks do not send stale URLs.
// Upstream: apps/p4/plugins/host-bridge/file-drag.ts (`FileDrag.stop`).
func (fd *FileDrag) Stop() {
	fd.mu.Lock()
	fd.files = make(map[string]OfferedFile)
	fd.stops++
	fd.mu.Unlock()
}
