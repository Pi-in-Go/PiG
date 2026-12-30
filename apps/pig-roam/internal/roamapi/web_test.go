package roamapi_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestComposedComponents(t *testing.T) {
	token, err := roamapi.MustWebPlugin("p4-test-owner").Component("token")
	if err != nil {
		t.Fatal(err)
	}
	owned := "owned"
	swapped := "swapped"
	other := "other"

	table := func(rows ...struct {
		plugin string
		items  []roamapi.ComponentEntry
	}) registries.RegistryTable[[]roamapi.ComponentEntry] {
		out := make(registries.RegistryTable[[]roamapi.ComponentEntry], len(rows))
		for i, r := range rows {
			out[i] = registries.RegistryEntry[[]roamapi.ComponentEntry]{
				Plugin:  r.plugin,
				Version: 1,
				Value:   r.items,
			}
		}
		return out
	}

	compose := func(rows registries.RegistryTable[[]roamapi.ComponentEntry]) (registries.TableItem[roamapi.ComponentEntry], bool, []registries.RegistryConflict) {
		var reports []registries.RegistryConflict
		composed := roamapi.ComposedComponents(rows, func(c registries.RegistryConflict) {
			reports = append(reports, c)
		})
		item, ok := composed[token.Name]
		return item, ok, reports
	}

	// Override after owner wins with no report
	item, ok, reports := compose(table(
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"owner", []roamapi.ComponentEntry{roamapi.ComponentOf(token, owned)}},
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"zz-terse", []roamapi.ComponentEntry{roamapi.ComponentOf(token, swapped, true)}},
	))
	if !ok || item.Value.Component != swapped || item.Plugin != "zz-terse" || len(reports) != 0 {
		t.Fatalf("override case failed: ok=%v item=%+v reports=%+v", ok, item, reports)
	}

	// Second override reported, first kept
	item, ok, reports = compose(table(
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"a-terse", []roamapi.ComponentEntry{roamapi.ComponentOf(token, swapped, true)}},
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"owner", []roamapi.ComponentEntry{roamapi.ComponentOf(token, owned)}},
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"b-terse", []roamapi.ComponentEntry{roamapi.ComponentOf(token, other, true)}},
	))
	if !ok || item.Value.Component != swapped || len(reports) != 1 || len(reports[0].Plugins) != 2 {
		t.Fatalf("duplicate override case failed: ok=%v item=%+v reports=%+v", ok, item, reports)
	}

	// Duplicate plain entry reported, first kept
	item, ok, reports = compose(table(
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"a-plain", []roamapi.ComponentEntry{roamapi.ComponentOf(token, owned)}},
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"b-plain", []roamapi.ComponentEntry{roamapi.ComponentOf(token, other)}},
	))
	if !ok || item.Value.Component != owned || len(reports) != 1 {
		t.Fatalf("duplicate plain case failed: ok=%v item=%+v reports=%+v", ok, item, reports)
	}

	// Fallback when override removed
	rows := table(
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"owner", []roamapi.ComponentEntry{roamapi.ComponentOf(token, owned)}},
		struct {
			plugin string
			items  []roamapi.ComponentEntry
		}{"zz-terse", []roamapi.ComponentEntry{roamapi.ComponentOf(token, swapped, true)}},
	)
	item, _, reports = compose(rows[:1])
	if item.Value.Component != owned || len(reports) != 0 {
		t.Fatalf("fallback failed: item=%+v reports=%+v", item, reports)
	}
}

func TestAnswerCache(t *testing.T) {
	type list struct {
		name string
	}
	type ans struct {
		list *list
		gen  int
	}
	builds := 0
	cache := roamapi.NewAnswerCache(func(src *list, inputs ...any) *ans {
		builds++
		return &ans{list: src, gen: builds}
	})
	a := &list{name: "a"}
	b := &list{name: "b"}
	g1 := "read"
	first := cache.Get(a, g1)
	if cache.Get(a, g1) != first || builds != 1 {
		t.Fatalf("expected cache hit on identical source and inputs")
	}
	if second := cache.Get(a, "write"); second == first || builds != 2 {
		t.Fatalf("expected rebuild on input change")
	}
	if third := cache.Get(b, g1); third == first || builds != 3 {
		t.Fatalf("expected rebuild on different source")
	}
	cache.Forget(a)
	if fourth := cache.Get(a, "write"); fourth == first || builds != 4 {
		t.Fatalf("expected rebuild after Forget")
	}

	type nestedSlice struct {
		items []int
	}
	type wrappedAny struct {
		val any
	}
	uncomparable := []any{
		[]int{1},
		map[string]int{"a": 1},
		nestedSlice{items: []int{1}},
		wrappedAny{val: []int{1}},
	}
	for i, input := range uncomparable {
		prevBuilds := builds
		ans1 := cache.Get(a, input)
		ans2 := cache.Get(a, input)
		if ans1 == ans2 || builds != prevBuilds+2 {
			t.Fatalf("case %d: expected rebuild without panic for uncomparable %T, builds=%d want=%d", i, input, builds, prevBuilds+2)
		}
	}
}

func TestLinksOwnAddress(t *testing.T) {
	const origin = "http://pi.test:4100"
	const base = "https://shell.test/pi/acme/p1"
	cases := []struct {
		name     string
		url      string
		base     string
		expected string
		ok       bool
	}{
		{"home on origin", origin + "/", "", "/", true},
		{"path on origin with base", origin + "/me", base, "/me", true},
		{"path and query fragment dropped", origin + "/w/pi/ws?app=pi.coding.app#top", "", "/w/pi/ws?app=pi.coding.app", true},
		{"home piece on origin", origin + "/-/~plugins?app=pi.coding.app", base, "/-/~plugins?app=pi.coding.app", true},
		{"base is home", base, base, "/", true},
		{"base with slash is home", base + "/", base, "/", true},
		{"address under base", base + "/me", base, "/me", true},
		{"path and query under base", base + "/w/pi/ws?app=pi.coding.app#x", base, "/w/pi/ws?app=pi.coding.app", true},
		{"query right after base", base + "?app=pi.home.app", base, "/?app=pi.home.app", true},
		{"no segment boundary", base + "x/me", base, "", false},
		{"beside base", "https://shell.test/pi/acme/me", base, "", false},
		{"wrong scheme", "http://shell.test/pi/acme/p1/me", base, "", false},
		{"another origin", "https://other.example/me", base, "", false},
		{"base url with no base", base + "/me", "", "", false},
		{"another port", "http://pi.test:4101/me", "", "", false},
		{"unparseable url", "http://[not a host/me", base, "", false},
		{"double slash origin", origin + "//host/me", base, "", false},
		{"double slash base", base + "//host/me", base, "", false},
		{"blob url", "blob:" + origin + "/me", base, "", false},
		{"javascript url", "javascript:void(0)", base, "", false},
		{"plugin route origin", origin + "/x/pi.notes/export", base, "", false},
		{"plugin route base", base + "/x/pi.notes/export", base, "", false},
		{"base route origin", origin + "/_p4/signed-in", base, "", false},
		{"font origin", origin + "/fonts/elanor/niphra-sans.css", base, "", false},
		{"below /me origin", origin + "/me/more", base, "", false},
		{"below /me base", base + "/me/more", base, "", false},
		{"bare origin base home", "https://shell.test/", "https://shell.test", "/", true},
		{"bare origin base path", "https://shell.test/me", "https://shell.test", "/me", true},
	}
	for _, tc := range cases {
		got, ok := roamapi.OwnAddress(tc.url, origin, tc.base)
		if ok != tc.ok || got != tc.expected {
			t.Fatalf("%s: OwnAddress(%q) = (%q, %v), want (%q, %v)", tc.name, tc.url, got, ok, tc.expected, tc.ok)
		}
	}
	if roamapi.LinkHref(base, "/") != base || roamapi.LinkHref(base, "/me") != base+"/me" || roamapi.LinkHref("", "/me") != "/me" {
		t.Fatalf("LinkHref mismatch")
	}
	if !roamapi.SameDocument("http://a/x#top", "http://a/x#old") || roamapi.SameDocument("http://a/y#top", "http://a/x") {
		t.Fatalf("SameDocument mismatch")
	}
}

func TestNamedContexts(t *testing.T) {
	first := roamapi.GetNamedContext("test.named.first", "fallback")
	if got := roamapi.GetNamedContext("test.named.first", "another"); got != first {
		t.Fatalf("expected identical context for same name")
	}
	if first.DisplayName != "test.named.first" || first.Fallback != "fallback" {
		t.Fatalf("unexpected context fields: %+v", first)
	}
	if second := roamapi.GetNamedContext("test.named.second", "fallback"); second == first {
		t.Fatalf("expected distinct context for different name")
	}
}

func TestRouteParsingAndFormatting(t *testing.T) {
	r := roamapi.RouteOf("/")
	if r.Kind != roamapi.RouteHome || r.App != nil || len(r.Piece) != 0 {
		t.Fatalf("/ -> %+v", r)
	}
	r = roamapi.RouteOf("/?app=acme.board.app")
	if r.Kind != roamapi.RouteHome || r.App == nil || r.App.App != "acme.board.app" {
		t.Fatalf("/?app= -> %+v", r)
	}
	r = roamapi.RouteOf("/-/w.coding~v.notes.notes/n1?app=acme.board.app")
	if r.Kind != roamapi.RouteHome || len(r.Piece) != 2 || r.Piece[0] != "w.coding~v.notes.notes" {
		t.Fatalf("home piece -> %+v", r)
	}
	r = roamapi.RouteOf("/-/x?pick=pi.coding.app")
	if r.Kind != roamapi.RouteHome || r.App != nil || len(r.Piece) != 1 || r.Piece[0] != "x" {
		t.Fatalf("legacy pick -> %+v", r)
	}

	for _, unk := range []string{"/x", "/me/x", "/w", "/w/t/x", "/w/pi/t", "/w/pi/t/settings", "/w/pi/t/n/x", "/w/pi/settings/x", "/w/pi/f/p/leo/settings", "/w/pi/f/g/kids/settings", "/w/%E0%A4%A"} {
		if got := roamapi.RouteOf(unk); got.Kind != roamapi.RouteUnknown {
			t.Fatalf("RouteOf(%q) = %+v, want unknown", unk, got)
		}
	}
	for _, prefix := range []string{"/w/pi/f", "/", "/-/x", "/me"} {
		for _, q := range []string{"app=a&view=b", "view=b&app=a", "app=flowers&view="} {
			if got := roamapi.RouteOf(prefix + "?" + q); got.Kind != roamapi.RouteUnknown {
				t.Fatalf("RouteOf(%q) should be unknown", prefix+"?"+q)
			}
		}
	}

	stray := roamapi.RouteOf("/w/pi/f/t/n/settings/-/x?app=a")
	if stray.Kind != roamapi.RouteTarget || stray.Face.Kind != roamapi.FaceSettings || !stray.Stray || len(stray.Piece) != 1 || stray.Piece[0] != "x" {
		t.Fatalf("stray settings -> %+v", stray)
	}
	if roamapi.RouteOf("/w/pi/settings?view=").Stray != true {
		t.Fatalf("malformed choice on settings should be stray")
	}
	if roamapi.RouteOf("/w/pi/f/settings?utm=x").Stray {
		t.Fatalf("non-choice query on settings should not be stray")
	}

	roundTrips := []string{
		"/",
		"/?app=acme.board.app",
		"/-/w.coding~v.pi.notes.notes?app=acme.board.app",
		"/me",
		"/w/pi?app=acme.board.app",
		"/w/pi/coding/p3/deploy-fix?app=pi.coding.app",
		"/w/pi/coding/p3/deploy-fix/-/checklist/item-4?app=pi.coding.app",
		"/w/pi/f/settings",
		"/w/pi/f/t/n?view=pi.notes.notes",
		"/w/pi/f/t/n/settings",
		"/w/pi/f/p/leo?view=test.person",
		"/w/pi/a%2Fb/x%20y?view=test.app",
		"/w/pi/f/-/a:b/c%40d",
	}
	for _, path := range roundTrips {
		parsed := roamapi.RouteOf(path)
		var out string
		switch parsed.Kind {
		case roamapi.RouteHome:
			out = roamapi.HomePath(parsed.Piece, parsed.App)
		case roamapi.RouteMe:
			out = "/me"
		case roamapi.RouteTarget:
			out = roamapi.TargetPath(parsed.Path, parsed.Target, parsed.Face, parsed.Piece...)
		}
		if out != path {
			t.Fatalf("roundtrip %q -> %q", path, out)
		}
	}
}

// recordedWindow is an in-memory HistoryWindow test double mirroring upstream RecordedWindow.
type recordedWindow struct {
	mu           sync.Mutex
	entries      []roamapi.HistoryEntry
	index        int
	activation   *int
	calls        []string
	navListeners []func(roamapi.NavigationEvent)
	chgListeners []func(roamapi.EntryChange)
	pendingCh    []chan error
	refuseNext   bool
	navGen       uint64
}

func newRecordedWindow(urls []string, at ...int) *recordedWindow {
	entries := make([]roamapi.HistoryEntry, len(urls))
	for i, u := range urls {
		entries[i] = roamapi.HistoryEntry{
			Key:   "e" + itoa(i),
			Index: i,
			URL:   u,
			State: map[string]any{},
		}
	}
	idx := len(entries) - 1
	if len(at) > 0 {
		idx = at[0]
	}
	return &recordedWindow{entries: entries, index: idx}
}

func newRecordedWindowEntries(entries []roamapi.HistoryEntry, idx int, activation *int) *recordedWindow {
	cp := make([]roamapi.HistoryEntry, len(entries))
	for i, e := range entries {
		e.Index = i
		if e.Key == "" {
			e.Key = "e" + itoa(i)
		}
		cp[i] = e
	}
	return &recordedWindow{entries: cp, index: idx, activation: activation}
}

func (w *recordedWindow) History() roamapi.HistoryAPI           { return w }
func (w *recordedWindow) Navigation() roamapi.HistoryNavigation { return w }

func (w *recordedWindow) State() any {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.entries[w.index].State
}

func (w *recordedWindow) PushState(state any, rawURL string) error {
	w.mu.Lock()
	if w.refuseNext {
		w.refuseNext = false
		w.mu.Unlock()
		return errors.New("SecurityError: history.pushState refused")
	}
	w.calls = append(w.calls, "pushState")
	u := rawURL
	if u == "" {
		u = w.entries[w.index].URL
	}
	from := w.index
	w.entries = append(w.entries[:w.index+1], roamapi.HistoryEntry{
		Key:   "e" + itoa(len(w.entries)+len(w.calls)),
		Index: w.index + 1,
		URL:   u,
		State: state,
	})
	w.index++
	w.navGen++
	chgs := append([]func(roamapi.EntryChange){}, w.chgListeners...)
	w.mu.Unlock()

	for _, fn := range chgs {
		fn(roamapi.EntryChange{NavigationType: "push", FromIndex: from, HasFrom: true})
	}
	return nil
}

func (w *recordedWindow) ReplaceState(state any, rawURL string) error {
	w.mu.Lock()
	if w.refuseNext {
		w.refuseNext = false
		w.mu.Unlock()
		return errors.New("SecurityError: history.replaceState refused")
	}
	w.calls = append(w.calls, "replaceState")
	if rawURL != "" {
		w.entries[w.index].URL = rawURL
	}
	w.entries[w.index].State = state
	w.navGen++
	from := w.index
	chgs := append([]func(roamapi.EntryChange){}, w.chgListeners...)
	w.mu.Unlock()

	for _, fn := range chgs {
		fn(roamapi.EntryChange{NavigationType: "replace", FromIndex: from, HasFrom: true})
	}
	return nil
}

func (w *recordedWindow) CurrentEntry() *roamapi.HistoryEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := w.entries[w.index]
	return &e
}

func (w *recordedWindow) Entries() []roamapi.HistoryEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]roamapi.HistoryEntry(nil), w.entries...)
}

func (w *recordedWindow) ActivationFromIndex() (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.activation == nil {
		return 0, false
	}
	return *w.activation, true
}

func (w *recordedWindow) TraverseTo(key string, info any) roamapi.TraverseResult {
	w.mu.Lock()
	w.calls = append(w.calls, "traverseTo "+key)
	w.navGen++
	gen := w.navGen
	ch := make(chan error, 1)
	w.pendingCh = append(w.pendingCh, ch)
	navs := append([]func(roamapi.NavigationEvent){}, w.navListeners...)
	w.mu.Unlock()

	for _, fn := range navs {
		fn(roamapi.NavigationEvent{NavigationType: "traverse", Info: info})
	}

	go func() {
		time.Sleep(5 * time.Millisecond)
		w.mu.Lock()
		if w.navGen != gen {
			w.mu.Unlock()
			ch <- errors.New("AbortError: traversal aborted")
			return
		}
		from := w.index
		targetIdx := -1
		for i, e := range w.entries {
			if e.Key == key {
				targetIdx = i
				break
			}
		}
		if targetIdx >= 0 {
			w.index = targetIdx
		}
		chgs := append([]func(roamapi.EntryChange){}, w.chgListeners...)
		w.mu.Unlock()

		for _, fn := range chgs {
			fn(roamapi.EntryChange{NavigationType: "traverse", FromIndex: from, HasFrom: true})
		}
		ch <- nil
	}()
	return roamapi.TraverseResult{Committed: ch}
}

func (w *recordedWindow) TraverseUser(delta int) {
	w.mu.Lock()
	w.navGen++
	from := w.index
	next := from + delta
	if next < 0 {
		next = 0
	}
	if next >= len(w.entries) {
		next = len(w.entries) - 1
	}
	navs := append([]func(roamapi.NavigationEvent){}, w.navListeners...)
	w.mu.Unlock()

	for _, fn := range navs {
		fn(roamapi.NavigationEvent{NavigationType: "traverse", Info: nil})
	}
	w.mu.Lock()
	w.index = next
	chgs := append([]func(roamapi.EntryChange){}, w.chgListeners...)
	w.mu.Unlock()
	for _, fn := range chgs {
		fn(roamapi.EntryChange{NavigationType: "traverse", FromIndex: from, HasFrom: true})
	}
}

func (w *recordedWindow) UpdateNavigationState() {
	w.mu.Lock()
	from := w.index
	chgs := append([]func(roamapi.EntryChange){}, w.chgListeners...)
	w.mu.Unlock()
	for _, fn := range chgs {
		fn(roamapi.EntryChange{NavigationType: "", FromIndex: from, HasFrom: true})
	}
}

func (w *recordedWindow) AddNavigateListener(fn func(roamapi.NavigationEvent)) func() {
	w.mu.Lock()
	w.navListeners = append(w.navListeners, fn)
	w.mu.Unlock()
	return func() {}
}

func (w *recordedWindow) AddEntryChangeListener(fn func(roamapi.EntryChange)) func() {
	w.mu.Lock()
	w.chgListeners = append(w.chgListeners, fn)
	w.mu.Unlock()
	return func() {}
}

func (w *recordedWindow) URLs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, len(w.entries))
	for i, e := range w.entries {
		out[i] = e.URL
	}
	return out
}

func (w *recordedWindow) CurrentIndex() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.index
}

func (w *recordedWindow) CurrentURL() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.entries[w.index].URL
}

func (w *recordedWindow) OnStack() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	m, ok := w.entries[w.index].State.(map[string]any)
	return ok && m[roamapi.SheetStateKey] != nil
}

func drainTraversals() {
	time.Sleep(45 * time.Millisecond)
}

func TestPageHistory(t *testing.T) {
	plain := func(any) map[string]any { return map[string]any{} }

	// Idle push & replace
	w1 := newRecordedWindow([]string{"/a"})
	h1 := roamapi.NewPageHistory(w1)
	h1.Push("/b", plain)
	h1.Replace("/c", func(any) (map[string]any, bool) { return map[string]any{}, true })
	if urls := w1.URLs(); len(urls) != 2 || urls[0] != "/a" || urls[1] != "/c" {
		t.Fatalf("idle push/replace urls = %v", urls)
	}

	// Traversal queues moves until committed; replaces ahead of waiting pushes
	w2 := newRecordedWindow([]string{"/a", "/a", "/a"})
	h2 := roamapi.NewPageHistory(w2)
	h2.Traverse("e1")
	h2.Traverse("e0")
	h2.Push("/b", plain)
	h2.Replace("/a?v=1", func(any) (map[string]any, bool) { return map[string]any{}, true })
	h2.Replace("/a?v=2", func(any) (map[string]any, bool) { return map[string]any{}, true })
	drainTraversals()
	if urls := w2.URLs(); len(urls) != 2 || urls[0] != "/a?v=2" || urls[1] != "/b" {
		t.Fatalf("ordered replace+push urls = %v", urls)
	}

	// User traversal drops waiting moves and tells pushStack notMade
	w3 := newRecordedWindow([]string{"/w", "/home", "/sheet"})
	h3 := roamapi.NewPageHistory(w3)
	dropped := 0
	h3.Traverse("e1")
	h3.Push("/me", plain)
	h3.PushStack(plain, roamapi.Told{NotMade: func() { dropped++ }})
	w3.TraverseUser(-2)
	drainTraversals()
	if w3.CurrentIndex() != 0 || dropped != 1 {
		t.Fatalf("user traverse index=%d dropped=%d", w3.CurrentIndex(), dropped)
	}

	// Refused history write calls NotMade without panicking
	w4 := newRecordedWindow([]string{"/a"})
	h4 := roamapi.NewPageHistory(w4)
	w4.refuseNext = true
	var seen []string
	h4.PushStack(plain, roamapi.Told{
		Made:    func() { seen = append(seen, "made") },
		NotMade: func() { seen = append(seen, "not made") },
	})
	if len(seen) != 1 || seen[0] != "not made" || len(w4.URLs()) != 1 {
		t.Fatalf("refused write seen=%v urls=%v", seen, w4.URLs())
	}

	// Same address push renews in place; replace matching below traverses back
	w5 := newRecordedWindow([]string{"/a", "/w/s?app=x"})
	h5 := roamapi.NewPageHistory(w5)
	h5.Push("/w/s?app=x", func(any) map[string]any { return map[string]any{"key": "new"} })
	if len(w5.URLs()) != 2 {
		t.Fatalf("same address push should not add entry: %v", w5.URLs())
	}
	w6 := newRecordedWindow([]string{"/w/s", "/w/s/-/~side/files"})
	h6 := roamapi.NewPageHistory(w6)
	h6.Replace("/w/s", func(any) (map[string]any, bool) { return map[string]any{}, true })
	drainTraversals()
	if w6.CurrentIndex() != 0 {
		t.Fatalf("replace matching entry below should traverse back to index 0, got %d", w6.CurrentIndex())
	}

	if roamapi.HistoryOf(w1) != roamapi.HistoryOf(w1) {
		t.Fatalf("HistoryOf should return same instance per window")
	}
}

func TestSheetCoordinator(t *testing.T) {
	// First sheet pushes stack entry, second pushes nothing; inner close vs last close
	w1 := newRecordedWindow([]string{"/w/a"})
	s1 := roamapi.SheetsOf(w1)
	s1.Open("p:confirm")
	if !s1.IsOpen("p:confirm") || len(w1.URLs()) != 2 || !w1.OnStack() {
		t.Fatalf("first sheet open failed: stack=%v urls=%v", s1.Stack(), w1.URLs())
	}
	s1.Open("q:picker")
	if len(s1.Stack()) != 2 || len(w1.URLs()) != 2 {
		t.Fatalf("second sheet open failed")
	}
	s1.Close("q")
	if len(s1.Stack()) != 1 || s1.Stack()[0] != "p:confirm" {
		t.Fatalf("inner close failed: %v", s1.Stack())
	}
	s1.Close("p")
	drainTraversals()
	if len(s1.Stack()) != 0 || w1.CurrentIndex() != 0 || w1.OnStack() {
		t.Fatalf("last close failed: stack=%v idx=%d onStack=%v", s1.Stack(), w1.CurrentIndex(), w1.OnStack())
	}

	// Back off stack closes whole stack and notifies every opener
	w2 := newRecordedWindow([]string{"/w/a"})
	s2 := roamapi.SheetsOf(w2)
	var ended []string
	s2.Open("p:confirm", func() { ended = append(ended, "confirm") })
	s2.Open("q:picker", func() { ended = append(ended, "picker") })
	w2.TraverseUser(-1)
	if len(s2.Stack()) != 0 || len(ended) != 2 {
		t.Fatalf("back off stack: stack=%v ended=%v", s2.Stack(), ended)
	}

	// Navigation with sheets open replaces stack's entry
	w3 := newRecordedWindow([]string{"/w/previous", "/w/a"})
	s3 := roamapi.SheetsOf(w3)
	s3.Open("p:confirm")
	s3.Open("q:picker")
	roamapi.HistoryOf(w3).Push("/w/b", func(any) map[string]any { return map[string]any{} })
	if urls := w3.URLs(); len(urls) != 3 || urls[2] != "/w/b" || len(s3.Stack()) != 0 {
		t.Fatalf("navigation over stack: urls=%v stack=%v", urls, s3.Stack())
	}

	// Navigation to page under stack closes stack instead of pushing
	w4 := newRecordedWindow([]string{"/w/previous", "/w/a"})
	s4 := roamapi.SheetsOf(w4)
	drawerEnded := 0
	s4.Open("p:drawer", func() { drawerEnded++ })
	roamapi.HistoryOf(w4).Push("/w/a", func(any) map[string]any { return map[string]any{} })
	drainTraversals()
	if w4.CurrentIndex() != 1 || len(s4.Stack()) != 0 || drawerEnded != 1 {
		t.Fatalf("navigation to same url under stack: idx=%d stack=%v ended=%d", w4.CurrentIndex(), s4.Stack(), drawerEnded)
	}

	// Forward jump load onto a stack entry passes to entry after it; reload goes to base
	from0 := 0
	w5 := newRecordedWindowEntries([]roamapi.HistoryEntry{
		{URL: "/w/x", State: map[string]any{}},
		{URL: "/w/a", State: map[string]any{}},
		{URL: "/w/a", State: map[string]any{roamapi.SheetStateKey: map[string]any{"base": "e1"}}},
		{URL: "/w/b", State: map[string]any{}},
	}, 2, &from0)
	roamapi.SheetsOf(w5)
	drainTraversals()
	if w5.CurrentURL() != "/w/b" {
		t.Fatalf("forward load onto stack entry landed at %q, want /w/b", w5.CurrentURL())
	}

	from2 := 2
	w6 := newRecordedWindowEntries([]roamapi.HistoryEntry{
		{URL: "/w/x", State: map[string]any{}},
		{URL: "/w/a", State: map[string]any{}},
		{URL: "/w/a", State: map[string]any{roamapi.SheetStateKey: map[string]any{"base": "e1"}}},
		{URL: "/w/b", State: map[string]any{}},
	}, 2, &from2)
	roamapi.SheetsOf(w6)
	drainTraversals()
	if w6.CurrentURL() != "/w/a" || w6.CurrentIndex() != 1 {
		t.Fatalf("reload on stack entry landed at idx=%d url=%q, want 1 /w/a", w6.CurrentIndex(), w6.CurrentURL())
	}

	// StartHistoryOf keys base entry under stack entry
	w7 := newRecordedWindowEntries([]roamapi.HistoryEntry{
		{URL: "/w/a", State: map[string]any{}},
		{URL: "/w/a", State: map[string]any{"p4entry": "kept", roamapi.SheetStateKey: map[string]any{"base": "e0"}}},
	}, 1, nil)
	roamapi.StartHistoryOf(w7)
	drainTraversals()
	if w7.CurrentIndex() != 0 || roamapi.EntryKeyOf(w7.State()) == "" {
		t.Fatalf("StartHistoryOf idx=%d key=%q", w7.CurrentIndex(), roamapi.EntryKeyOf(w7.State()))
	}
}

func TestHeldStore(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")
	countedContract, err := testNames.Remote("counted", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("id", contracts.Str())},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return roamapi.ServerAddress(), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("made", contracts.Int()),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	srvAddr := roamapi.ServerAddress()
	madeCount := 0
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: baseServerPrincipal(),
		OnError:   func(host.HostError) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	facet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(countedContract, host.RemoteFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			madeCount++
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"made": host.Expose(state.NewConstant(madeCount)),
				},
			}, nil
		}), host.ServeOptions{})
	})
	if _, err := h.Load([]host.HostFacet{{Name: "counted", Facet: facet}}, ctx); err != nil {
		t.Fatal(err)
	}

	store := roamapi.NewHeldStore(h, roamapi.HeldOptions{Linger: 80 * time.Millisecond, Cap: 3})
	take := func(id string) roamapi.Taken {
		t.Helper()
		tk := store.Take(countedContract, delta.JsonObjectOf("id", id), id, nil)
		if tk.Kind != roamapi.HeldOutcomeHeld {
			t.Fatalf("Take(%q) refused: %v", id, tk.Error)
		}
		soon, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := roamapi.Until(soon, tk.Ref.State(), func(s *host.RefState) bool {
			return s != nil && s.Kind == host.RefStateLive
		}); err != nil {
			t.Fatalf("Until live(%q): %v", id, err)
		}
		return tk
	}

	// Share one reference between two takes
	a := take("x")
	b := take("x")
	if a.Ref != b.Ref || madeCount != 1 {
		t.Fatalf("expected shared ref and madeCount=1, got %v %v %d", a.Ref, b.Ref, madeCount)
	}
	a.Give()
	if store.Lingering() != 0 || store.Peek(countedContract, "x") != a.Ref {
		t.Fatalf("should still be in use")
	}
	b.Give()
	a.Give() // idempotent second give
	if store.Lingering() != 1 {
		t.Fatalf("expected lingering=1, got %d", store.Lingering())
	}

	// Reuse inside linger
	again := take("x")
	if again.Ref != a.Ref || madeCount != 1 || store.Lingering() != 0 {
		t.Fatalf("expected reuse inside linger")
	}
	again.Give()
	// Wait past linger
	time.Sleep(130 * time.Millisecond)
	if again.Ref.State().Value().Kind != host.RefStateEnded || store.Peek(countedContract, "x") != nil || store.Lingering() != 0 {
		t.Fatalf("expected release after linger")
	}

	// Cap eviction: 4 lingering items with cap=3 evicts oldest ("n0")
	var taken []roamapi.Taken
	for i := 0; i < 4; i++ {
		taken = append(taken, take("n"+itoa(i)))
	}
	for _, tk := range taken {
		tk.Give()
	}
	if store.Lingering() != 3 || taken[0].Ref.State().Value().Kind != host.RefStateEnded {
		t.Fatalf("cap eviction failed: lingering=%d n0=%v", store.Lingering(), taken[0].Ref.State().Value().Kind)
	}
	store.Drain()
	if store.Lingering() != 0 {
		t.Fatalf("Drain should empty lingering")
	}

	// Refusal sharing
	bad1 := store.Take(countedContract, delta.JsonObjectOf("id", 1), "bad", nil)
	bad2 := store.Take(countedContract, delta.JsonObjectOf("id", 1), "bad", nil)
	if bad1.Kind != roamapi.HeldOutcomeRefused || !bad1.Fresh || bad2.Kind != roamapi.HeldOutcomeRefused || bad2.Fresh {
		t.Fatalf("expected fresh=true then fresh=false for shared refusal: %+v %+v", bad1, bad2)
	}
	bad1.Give()
	bad2.Give()
	bad3 := store.Take(countedContract, delta.JsonObjectOf("id", 1), "bad", nil)
	if bad3.Kind != roamapi.HeldOutcomeRefused || !bad3.Fresh {
		t.Fatalf("expected fresh refusal after all readers left")
	}
	bad3.Give()

	// Follow union over linked hosts
	cHost, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cHost.Close(ctx) }()
	up, down := link.MemoryLinkPair()
	_ = h.Accept(down, host.LinkOptions{Principal: roamapi.PersonPrincipal("anna", "Anna", "")}, ctx)
	_ = cHost.Connect(up, host.LinkOptions{Principal: baseServerPrincipal()}, ctx)
	_, _ = cHost.Load(nil, ctx)
	if roamapi.HeldStoreOf(cHost) != roamapi.HeldStoreOf(cHost) {
		t.Fatalf("HeldStoreOf should return singleton per host")
	}
}

func baseServerPrincipal() data.Principal {
	return delta.JsonObjectOf("kind", "server")
}
