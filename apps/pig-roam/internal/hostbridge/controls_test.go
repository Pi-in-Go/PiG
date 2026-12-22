package hostbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type fakeHitTester struct {
	width       float64
	height      float64
	hitAt       func(x, y float64) *DOMNode
	regionReads map[*DOMNode]int
}

func (f *fakeHitTester) ElementFromPoint(x, y float64) *DOMNode {
	if f.hitAt == nil {
		return nil
	}
	return f.hitAt(x, y)
}

func (f *fakeHitTester) ViewportSize() (float64, float64) {
	return f.width, f.height
}

func (f *fakeHitTester) AppRegion(node *DOMNode) string {
	if f.regionReads == nil {
		f.regionReads = make(map[*DOMNode]int)
	}
	f.regionReads[node]++
	return InheritedAppRegion(node)
}

type fakeScheduler struct {
	nextID int
	queue  map[int]func()
	order  []int
}

func newFakeScheduler() *fakeScheduler {
	return &fakeScheduler{queue: make(map[int]func())}
}

func (s *fakeScheduler) RequestAnimationFrame(cb func()) int {
	s.nextID++
	id := s.nextID
	s.queue[id] = cb
	s.order = append(s.order, id)
	return id
}

func (s *fakeScheduler) CancelAnimationFrame(id int) {
	delete(s.queue, id)
}

func (s *fakeScheduler) tick() int {
	ids := append([]int(nil), s.order...)
	s.order = nil
	ran := 0
	for _, id := range ids {
		cb, ok := s.queue[id]
		if !ok {
			continue
		}
		delete(s.queue, id)
		cb()
		ran++
	}
	return ran
}

func (s *fakeScheduler) pending() int {
	return len(s.queue)
}

func TestControlAtInteractiveAndMarkedRegions(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/controls.test.ts
	dragBar := &DOMNode{Tag: "header", AppRegion: "drag", Rect: Rect{X: 0, Y: 0, Width: 1280, Height: 44}}
	link := &DOMNode{Tag: "a", HasHref: true, Parent: dragBar, Rect: Rect{X: 400, Y: 0, Width: 40, Height: 30}}
	roleBtn := &DOMNode{Tag: "div", Role: "Button", HasTabIndex: true, TabIndex: "-1", Parent: dragBar, Rect: Rect{X: 460, Y: 0, Width: 40, Height: 30}}
	multiRole := &DOMNode{Tag: "div", Role: "switch checkbox", HasTabIndex: true, TabIndex: "-1", Parent: dragBar, Rect: Rect{X: 1195, Y: 0, Width: 30, Height: 30}}
	noDragOuter := &DOMNode{Tag: "div", AppRegion: "no-drag", Parent: dragBar, Rect: Rect{X: 520, Y: 0, Width: 60, Height: 30}}
	noDragChild := &DOMNode{Tag: "span", Parent: noDragOuter, Rect: Rect{X: 520, Y: 0, Width: 20, Height: 20}}
	dragInsideNoDrag := &DOMNode{Tag: "div", AppRegion: "drag", Parent: noDragOuter, Rect: Rect{X: 550, Y: 0, Width: 20, Height: 20}}
	plainInDrag := &DOMNode{Tag: "div", Parent: dragBar, Rect: Rect{X: 600, Y: 0, Width: 40, Height: 30}}
	editable := &DOMNode{Tag: "div", HasContentEdit: true, ContentEditable: "plaintext-only", Parent: dragBar, Rect: Rect{X: 660, Y: 0, Width: 60, Height: 30}}
	editableSpan := &DOMNode{Tag: "span", Parent: editable, Rect: Rect{X: 665, Y: 5, Width: 20, Height: 10}}
	editableFalse := &DOMNode{Tag: "div", HasContentEdit: true, ContentEditable: "FALSE", Parent: dragBar, Rect: Rect{X: 730, Y: 0, Width: 40, Height: 30}}
	unmarkedPlain := &DOMNode{Tag: "div", Rect: Rect{X: 800, Y: 0, Width: 40, Height: 30}}
	contentsLink := &DOMNode{Tag: "a", HasHref: true, Parent: dragBar, Rect: Rect{X: 0, Y: 0, Width: 0, Height: 0}}
	contentsSpan := &DOMNode{Tag: "span", Parent: contentsLink, Rect: Rect{X: 900.2, Y: 4.1, Width: 39.4, Height: 23.6}}

	nodes := map[float64]*DOMNode{
		410:  link,
		470:  roleBtn,
		1200: multiRole,
		525:  noDragChild,
		555:  dragInsideNoDrag,
		610:  plainInDrag,
		670:  editableSpan,
		740:  editableFalse,
		810:  unmarkedPlain,
		910:  contentsSpan,
		1300: nil, // scrollbar outside viewport
	}

	tester := &fakeHitTester{
		width:  1280,
		height: 800,
		hitAt:  func(x, _ float64) *DOMNode { return nodes[x] },
	}

	cases := []struct {
		name string
		at   Point
		want *Rect
	}{
		{"link", Point{X: 410, Y: 10}, &Rect{X: 400, Y: 0, Width: 40, Height: 30}},
		{"case-insensitive role", Point{X: 470, Y: 10}, &Rect{X: 460, Y: 0, Width: 40, Height: 30}},
		{"multi-token role", Point{X: 1200, Y: 10}, &Rect{X: 1195, Y: 0, Width: 30, Height: 30}},
		{"outermost no-drag container", Point{X: 525, Y: 10}, &Rect{X: 520, Y: 0, Width: 60, Height: 30}},
		{"drag inside no-drag", Point{X: 555, Y: 10}, nil},
		{"plain element inside drag", Point{X: 610, Y: 10}, nil},
		{"plaintext-only contenteditable child", Point{X: 670, Y: 10}, &Rect{X: 660, Y: 0, Width: 60, Height: 30}},
		{"contenteditable=false in drag", Point{X: 740, Y: 10}, nil},
		{"unmarked plain element", Point{X: 810, Y: 10}, &Rect{X: 800, Y: 0, Width: 40, Height: 30}},
		{"display:contents falls back to hit box rounded outward", Point{X: 910, Y: 10}, &Rect{X: 900, Y: 4, Width: 40, Height: 24}},
		{"nil hit returns 1x1 dot", Point{X: 1300, Y: 20}, &Rect{X: 1300, Y: 20, Width: 1, Height: 1}},
	}

	for _, tc := range cases {
		got := ControlAt(tester, tc.at)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: ControlAt(%+v) = %+v, want %+v", tc.name, tc.at, got, tc.want)
		}
	}
}

func TestRegionReadCountOnceForMarkedNoneForControl(t *testing.T) {
	// Mirrors controls.test.ts: "reads a point's mark once a look, and none for a control"
	marked := &DOMNode{Tag: "div", AppRegion: "no-drag", Rect: Rect{X: 400, Y: 0, Width: 100, Height: 30}}
	btn := &DOMNode{Tag: "button", AppRegion: "no-drag", Rect: Rect{X: 520, Y: 0, Width: 40, Height: 30}}

	tester := &fakeHitTester{
		width:  1280,
		height: 800,
		hitAt: func(x, _ float64) *DOMNode {
			if x < 500 {
				return marked
			}
			return btn
		},
	}

	_ = ControlAt(tester, Point{X: 410, Y: 15})
	_ = ControlAt(tester, Point{X: 530, Y: 15})

	if got := tester.regionReads[marked]; got != 1 {
		t.Fatalf("marked region reads = %d, want 1", got)
	}
	if got := tester.regionReads[btn]; got != 0 {
		t.Fatalf("button region reads = %d, want 0", got)
	}
}

func TestTitlebarControlsRestingPointerAndStop(t *testing.T) {
	dragBar := &DOMNode{Tag: "header", AppRegion: "drag", Rect: Rect{X: 0, Y: 0, Width: 1280, Height: 44}}
	var activeNode *DOMNode = dragBar

	tester := &fakeHitTester{
		width:  1280,
		height: 800,
		hitAt:  func(_, _ float64) *DOMNode { return activeNode },
	}
	sched := newFakeScheduler()

	type answer struct {
		ask     int64
		control *Rect
	}
	var got []answer
	tc := NewTitlebarControls(tester, sched, func(ask int64, control *Rect) {
		var cp *Rect
		if control != nil {
			r := *control
			cp = &r
		}
		got = append(got, answer{ask: ask, control: cp})
	})

	// Pointer enters over empty drag region: immediate nil report + 1 frame scheduled.
	p1 := Point{X: 420, Y: 16}
	tc.Pointer(1, &p1)
	if len(got) != 1 || got[0].ask != 1 || got[0].control != nil {
		t.Fatalf("after enter: got %#v", got)
	}
	if sched.pending() != 1 {
		t.Fatalf("pending frames = %d, want 1", sched.pending())
	}

	// Next frames with no DOM change report nothing further.
	sched.tick()
	sched.tick()
	if len(got) != 1 {
		t.Fatalf("unchanged frames reported extra answers: %#v", got)
	}

	// Control appears under resting pointer: next frame reports its box.
	activeNode = &DOMNode{Tag: "button", Parent: dragBar, Rect: Rect{X: 400, Y: 4, Width: 50, Height: 24}}
	sched.tick()
	if len(got) != 2 || got[1].control == nil || *got[1].control != (Rect{X: 400, Y: 4, Width: 50, Height: 24}) {
		t.Fatalf("after button appeared: got %#v", got)
	}

	// Control disappears under resting pointer: next frame reports nil.
	activeNode = dragBar
	sched.tick()
	if len(got) != 3 || got[2].control != nil {
		t.Fatalf("after button removed: got %#v", got)
	}

	// New pointer ask at another free point still reports even though last answer was also nil.
	p2 := Point{X: 420, Y: 17}
	tc.Pointer(2, &p2)
	if len(got) != 4 || got[3].ask != 2 || got[3].control != nil {
		t.Fatalf("after second free pointer ask: got %#v", got)
	}

	// Pointer leaves: cancels pending frame, no more ticks run.
	tc.Pointer(3, nil)
	if sched.pending() != 0 {
		t.Fatalf("pending frames after leave = %d, want 0", sched.pending())
	}
	if ran := sched.tick(); ran != 0 {
		t.Fatalf("ran %d callbacks after leave, want 0", ran)
	}

	// Stop also cancels pending frame.
	tc.Pointer(4, &p1)
	tc.Stop()
	if sched.pending() != 0 {
		t.Fatalf("pending frames after Stop = %d, want 0", sched.pending())
	}
}

func TestFileDragOfferAskAndStop(t *testing.T) {
	var mu sync.Mutex
	var sent []FileDragMessage
	snapshot := func() []FileDragMessage {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]FileDragMessage, len(sent))
		copy(cp, sent)
		return cp
	}
	fd := NewFileDrag(func(msg FileDragMessage) {
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
	})

	// Invalid names are dropped; offering only invalid names sends nothing.
	if fd.Offer([]OfferedFile{{Name: "../escape"}, {Name: ".."}, {Name: "a/b"}}) {
		t.Fatal("expected Offer with only invalid names to return false")
	}
	if s := snapshot(); len(s) != 0 {
		t.Fatalf("expected no messages sent, got %#v", s)
	}

	// Mixed valid/invalid names offer only valid ones and cap at DragFilesMax.
	calls := 0
	files := make([]OfferedFile, 0, DragFilesMax+5)
	files = append(files, OfferedFile{Name: "."})
	for i := 0; i < DragFilesMax+2; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		url := fmt.Sprintf("http://127.0.0.1:4000/dl/%d", i)
		files = append(files, OfferedFile{
			Name: name,
			URL: func() (string, error) {
				calls++
				return url, nil
			},
		})
	}
	if !fd.Offer(files) {
		t.Fatal("expected Offer to return true")
	}
	s := snapshot()
	if len(s) != 1 || s[0].Kind != "drag" || len(s[0].Files) != DragFilesMax {
		t.Fatalf("unexpected drag message: %#v", s)
	}
	// URLs must be resolved lazily only when Ask is called.
	if calls != 0 {
		t.Fatalf("expected 0 lazy URL calls on Offer, got %d", calls)
	}
	if s[0].Files[0].File != "2.1" || s[0].Files[0].Name != "f0.txt" {
		t.Fatalf("unexpected first file entry: %+v", s[0].Files[0])
	}

	// Ask resolves a known file URL.
	fd.Ask(1, "2.1")
	s = snapshot()
	if calls != 1 {
		t.Fatalf("expected 1 URL call, got %d", calls)
	}
	if len(s) != 2 || s[1].Kind != "download" || s[1].Ask != 1 || s[1].URL == nil || *s[1].URL != "http://127.0.0.1:4000/dl/0" {
		t.Fatalf("unexpected download reply: %#v", s)
	}

	// Ask for unknown / stale drag id replies with nil URL and marshals `"url":null`.
	fd.Ask(2, "1.1")
	s = snapshot()
	if len(s) != 3 || s[2].Kind != "download" || s[2].Ask != 2 || s[2].URL != nil {
		t.Fatalf("expected nil URL for stale drag id, got %#v", s)
	}
	dragJSON, err := json.Marshal(s[0])
	if err != nil || strings.Contains(string(dragJSON), `"url"`) {
		t.Fatalf("expected drag JSON without url field, got %s (err=%v)", string(dragJSON), err)
	}
	dlNilJSON, err := json.Marshal(s[2])
	if err != nil || !strings.Contains(string(dlNilJSON), `"url":null`) {
		t.Fatalf("expected download JSON with explicit url:null, got %s (err=%v)", string(dlNilJSON), err)
	}

	// Failing URL provider replies with nil URL.
	fd.Offer([]OfferedFile{{Name: "fail.txt", URL: func() (string, error) { return "", errors.New("revoked") }}})
	fd.Ask(3, "3.1")
	s = snapshot()
	if len(s) != 5 || s[4].Kind != "download" || s[4].Ask != 3 || s[4].URL != nil {
		t.Fatalf("expected nil URL on error, got %#v", s)
	}

	// Stop forgets current files and suppresses answers produced after Stop.
	entered := make(chan struct{})
	release := make(chan struct{})
	fd.Offer([]OfferedFile{{Name: "slow.txt", URL: func() (string, error) {
		close(entered)
		<-release
		return "http://127.0.0.1:4000/dl/slow", nil
	}}})
	before := len(snapshot())
	done := make(chan struct{})
	go func() {
		defer close(done)
		fd.Ask(4, "4.1")
	}()
	<-entered
	fd.Stop()
	close(release)
	<-done
	if s := snapshot(); len(s) != before {
		t.Fatalf("expected answer after Stop to be dropped, got %#v", s[before:])
	}
	fd.Ask(5, "4.1")
	if s := snapshot(); len(s) != before+1 || s[before].URL != nil {
		t.Fatalf("expected nil URL after Stop, got %#v", s[before:])
	}
}

func TestResolveTitlebarActionDragAndDoubleClickZoom(t *testing.T) {
	dragBar := &DOMNode{Tag: "header", AppRegion: "drag", Rect: Rect{X: 0, Y: 0, Width: 1280, Height: 44}}
	btn := &DOMNode{Tag: "button", Parent: dragBar, Rect: Rect{X: 120, Y: 6, Width: 60, Height: 30}}
	roleBtn := &DOMNode{Tag: "div", Role: "button", Parent: dragBar, Rect: Rect{X: 200, Y: 6, Width: 40, Height: 30}}
	noDrag := &DOMNode{Tag: "div", AppRegion: "no-drag", Parent: dragBar, Rect: Rect{X: 300, Y: 0, Width: 80, Height: 44}}
	plainInDrag := &DOMNode{Tag: "span", Parent: dragBar, Rect: Rect{X: 500, Y: 10, Width: 120, Height: 20}}

	tester := &fakeHitTester{
		width:  1280,
		height: 800,
		hitAt: func(x, _ float64) *DOMNode {
			switch {
			case x >= 120 && x < 180:
				return btn
			case x >= 200 && x < 240:
				return roleBtn
			case x >= 300 && x < 380:
				return noDrag
			case x >= 500 && x < 620:
				return plainInDrag
			default:
				return dragBar
			}
		},
	}

	if got := ResolveTitlebarAction(tester, Point{X: 520, Y: 18}, 0, 1); got != TitlebarActionDrag {
		t.Fatalf("single click on drag region = %q, want %q", got, TitlebarActionDrag)
	}
	if got := ResolveTitlebarAction(tester, Point{X: 520, Y: 18}, 0, 2); got != TitlebarActionZoom {
		t.Fatalf("double click on drag region = %q, want %q", got, TitlebarActionZoom)
	}
	if got := ResolveTitlebarAction(tester, Point{X: 520, Y: 18}, 2, 1); got != TitlebarActionNone {
		t.Fatalf("right click on drag region = %q, want %q", got, TitlebarActionNone)
	}
	if got := ResolveTitlebarAction(tester, Point{X: 140, Y: 18}, 0, 2); got != TitlebarActionNone {
		t.Fatalf("double click on button = %q, want %q", got, TitlebarActionNone)
	}
	if got := ResolveTitlebarAction(tester, Point{X: 215, Y: 18}, 0, 1); got != TitlebarActionNone {
		t.Fatalf("click on role=button = %q, want %q", got, TitlebarActionNone)
	}
	if got := ResolveTitlebarAction(tester, Point{X: 330, Y: 18}, 0, 2); got != TitlebarActionNone {
		t.Fatalf("double click on no-drag = %q, want %q", got, TitlebarActionNone)
	}
}
