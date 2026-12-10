package host

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/internal/nexttest"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/sqlite"
)

// Ports packages/chord/test/host/reference.test.ts: references (§7): hydrated when got, released once, cycles (Q5),
// GC, release, remote references and keyed state members (slice 6a §12). The type-level cases (`expectTypeOf`) are
// designed out to Go tests that name the mechanism: Reference.Variant reports bound and the variant.

var (
	refDoc     = kmDefine("doc", documents.DocumentOptions{})
	refCounter = mustContract(contracts.Local("app.counter", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1, Members: []contracts.LocalEntry{contracts.Mem("doc", kmSchema), contracts.Mem("bump", contracts.NewMethod())},
	}))
	refViewer = mustContract(contracts.Local("app.viewer", contracts.LocalDeclaration{
		Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())},
		Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int())},
	}))
)

func refConstant(value any) chord.Watchable[delta.JsonValue] { return Expose(state.NewConstant(value)) }

// refServeCounter is Pi's `serveCounter`: one document, exposed, and a method that increments it.
func refServeCounter(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
	doc := self.Document(refDoc).(*documents.Singleton)
	return contracts.MembersImplementation{
		State: map[string]chord.Watchable[delta.JsonValue]{"doc": Expose(doc)},
		Methods: map[string]contracts.MethodFunction{"bump": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
			_, err := doc.Change(ctx, func(draft *delta.Object) (any, error) {
				return nil, draft.Set("n", draft.Get("n").(float64)+1)
			})
			return nil, err
		}},
	}, nil
}

func refLoadCounter(t *testing.T) Host {
	t.Helper()
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error { return h.Serve(refCounter, refServeCounter, ServeOptions{}) }, loadedOptions{})
	return host
}

func refGet(t testing.TB, host Host, typ *contracts.Contract, params *delta.JsonObject) *Reference {
	t.Helper()
	ref, err := host.Get(background, typ, params, GetOptions{})
	must(t, err)
	return ref
}

// refReason is `code/reason` of a rejection, `undefined` for no reason.
func refReason(err error) string {
	chordErr, ok := data.IsChordError(err)
	if !ok {
		return fmt.Sprintf("not a ChordError: %v", err)
	}
	reason := string(chordErr.Reason)
	if reason == "" {
		reason = "undefined"
	}
	return string(chordErr.Code) + "/" + reason
}

func refKind(ref *Reference) RefStateKind { return ref.State().Value().Kind }

// settledHeap is the live heap after collections have run.
func settledHeap() uint64 {
	var stats runtime.MemStats
	for range 4 {
		runtime.GC()
	}
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

// reference.test.ts › references › are hydrated when got; their state members are watchables.
func TestReferencesAreHydratedWhenGotTheirStateMembersAreWatchables(t *testing.T) {
	t.Parallel()
	host := refLoadCounter(t)
	counter := refGet(t, host, refCounter, jsonObject())
	nexttest.RequireJSONEqual(t, kmMember(t, counter, "doc"), kmN(0))
	watch, err := counter.Member("doc").Watch(background)
	must(t, err)
	frames := nexttest.FramesOf(watch)
	_, err = counter.Call("bump", nil, background)
	must(t, err)
	deliveredOn(host)
	got := frames.Items()
	nexttest.RequireJSONEqual(t, valuesOfFrames(got), []any{kmN(1)})
	nexttest.RequireJSONEqual(t, opsOf(got), []any{[]any{[]any{"s", []any{"n"}, float64(1)}}})
	nexttest.RequireJSONEqual(t, kmMember(t, counter, "doc"), kmN(1))
}

// reference.test.ts › references › keep their last state after release, which is idempotent; a watch, a call and a member's source reject released.
func TestReferencesKeepTheirLastStateAfterReleaseWhichIsIdempotent(t *testing.T) {
	t.Parallel()
	host := refLoadCounter(t)
	counter := refGet(t, host, refCounter, jsonObject())
	if _, err := counter.Call("bump", nil, background); err != nil {
		t.Fatal(err)
	}
	counter.Release()
	counter.Release()
	released := map[string]any{"code": "released", "message": "app.counter: released"}
	// Never read before the release: its last value all the same (every member of the binding).
	val, err := counter.Member("doc").Value()
	must(t, err)
	nexttest.RequireJSONEqual(t, val, kmN(1))
	if st := counter.State().Value(); st.Kind != RefStateEnded || st.Error == nil || st.Error.Code != data.CodeReleased || st.Error.Message != "app.counter: released" {
		t.Fatalf("state = %+v, want ended released", st)
	}
	_, err = counter.Member("doc").Watch(background)
	nexttest.RequireJSONEqual(t, rejection(t, err), released)
	_, err = counter.Call("bump", nil, background)
	nexttest.RequireJSONEqual(t, rejection(t, err), released)
	counter.binding.loop.Run(func() {
		_, err = resolveWatchable(counter.Member("doc"))
	})
	if err == nil || err.Error() != "app.counter: released" {
		t.Fatalf("resolveWatchable(doc) = %v, want app.counter: released", err)
	}
}

// reference.test.ts › references › keep each member at release as their object has it: a computed derive is not computed again, a dirty one once.
func TestReferencesKeepEachMemberAtReleaseAsTheirObjectHasIt(t *testing.T) {
	t.Parallel()
	twice := mustContract(contracts.Local("app.twice", contracts.LocalDeclaration{
		Version: 1, Params: contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("a", contracts.Int()),
			contracts.Mem("b", contracts.Int()),
			contracts.Mem("set", contracts.NewMethod(contracts.Int())),
		},
	}))
	var mu sync.Mutex
	var computes []string
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(twice, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			n := self.Writable(float64(2))
			counted := func(name string, factor float64) chord.Watchable[delta.JsonValue] {
				return self.Derive([]any{n}, func(values []any) (delta.JsonValue, error) {
					mu.Lock()
					computes = append(computes, name)
					mu.Unlock()
					return values[0].(float64) * factor, nil
				})
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"a": counted("a", 2), "b": counted("b", 3)},
				Methods: map[string]contracts.MethodFunction{"set": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
					return nil, n.Set(args)
				}},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	first := refGet(t, host, twice, jsonObject())
	second := refGet(t, host, twice, jsonObject())
	if v, err := first.Member("a").Value(); err != nil || v != float64(4) {
		t.Fatalf("first.a = %v (%v), want 4", v, err)
	}
	mu.Lock()
	computes = nil
	mu.Unlock()
	first.Release()
	// Computed (at activation, or read): taken as they are.
	if a, err := first.Member("a").Value(); err != nil || a != float64(4) {
		t.Fatalf("first.a after release = %v (%v), want 4", a, err)
	}
	if b, err := first.Member("b").Value(); err != nil || b != float64(6) {
		t.Fatalf("first.b after release = %v (%v), want 6", b, err)
	}
	mu.Lock()
	gotComputes := slices.Clone(computes)
	mu.Unlock()
	if len(gotComputes) != 0 {
		t.Fatalf("computes on clean release = %v, want empty", gotComputes)
	}
	// Changed and read by nobody: dirty, each computes once when the release takes it.
	if _, err := second.Call("set", float64(3), background); err != nil {
		t.Fatal(err)
	}
	second.Release()
	if a, err := second.Member("a").Value(); err != nil || a != float64(6) {
		t.Fatalf("second.a after release = %v (%v), want 6", a, err)
	}
	if b, err := second.Member("b").Value(); err != nil || b != float64(9) {
		t.Fatalf("second.b after release = %v (%v), want 9", b, err)
	}
	mu.Lock()
	gotComputes = slices.Clone(computes)
	mu.Unlock()
	if !slices.Equal(gotComputes, []string{"a", "b"}) {
		t.Fatalf("computes on dirty release = %v, want [a b]", gotComputes)
	}
}

// reference.test.ts › references › that never had a value throw their end after release.
func TestReferencesThatNeverHadAValueThrowTheirEndAfterRelease(t *testing.T) {
	t.Parallel()
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(refViewer, func(params *delta.JsonObject, _ Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(params.Value("id"))},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	// Release before the object activates: the reference was never live.
	var viewer *Reference
	var err error
	host.(*chordHost).loop().Run(func() {
		viewer, err = host.Hold(background, refViewer, jsonObject("id", float64(1)), GetOptions{})
		if err == nil {
			viewer.binding.release()
		}
	})
	must(t, err)
	if _, err := viewer.Member("n").Value(); err == nil || !strings.Contains(err.Error(), "app.viewer: released") {
		t.Fatalf("never-live n.value = %v, want app.viewer: released", err)
	}
}

// reference.test.ts › references › end their watches when released, while other references keep the object.
func TestReferencesEndTheirWatchesWhenReleasedWhileOtherReferencesKeepTheObject(t *testing.T) {
	t.Parallel()
	host := refLoadCounter(t)
	first := refGet(t, host, refCounter, jsonObject())
	second := refGet(t, host, refCounter, jsonObject())
	one, err := first.Member("doc").Watch(background)
	must(t, err)
	two, err := second.Member("doc").Watch(background)
	must(t, err)
	first.Release()
	<-one.Closed()
	if end := one.End(); end.Kind != chord.WatchEnded {
		t.Fatalf("end = %+v, want ended", end)
	}
	frames := nexttest.FramesOf(two)
	_, err = second.Call("bump", nil, background)
	must(t, err)
	deliveredOn(host)
	nexttest.RequireJSONEqual(t, valuesOfFrames(frames.Items()), []any{kmN(1)})
}

// reference.test.ts › references › declared with self.get keep their object alive and are released when the declaring
// object ends.
func TestReferencesDeclaredWithSelfGetKeepTheirObjectAliveAndAreReleasedWhenTheDeclaringObjectEnds(t *testing.T) {
	t.Parallel()
	inner := mustContract(contracts.Local("app.inner", contracts.LocalDeclaration{
		Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())},
		Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int())},
	}))
	var runs atomic.Int32
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(inner, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
			runs.Add(1)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(float64(1))},
			}, nil
		}, ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(refViewer, func(params *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{State: map[string]chord.Watchable[delta.JsonValue]{
				"n": Expose(self.Get(inner, jsonObject("id", params.Value("id"))).Member("n")),
			}}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	viewer := refGet(t, host, refViewer, jsonObject("id", float64(1)))
	direct := refGet(t, host, inner, jsonObject("id", float64(1)))
	direct.Release()
	nexttest.RequireJSONEqual(t, kmMember(t, viewer, "n"), float64(1))
	if got := runs.Load(); got != 1 {
		t.Fatalf("inner factory runs = %d, want 1", got)
	}
	viewer.Release()
	// The viewer's teardown releases its reference in the background.
	scopeEventually(t, "the inner object lost its last reference", func() bool {
		return len(presenceList(t, host, inner)) == 0
	})
	refGet(t, host, inner, jsonObject("id", float64(1)))
	if got := runs.Load(); got != 2 {
		t.Fatalf("inner factory runs = %d, want 2", got)
	}
}

// reference.test.ts › cycles (Q5) › fail a two-object cycle with invalid/cycle and keep nothing.
func TestCyclesQ5FailATwoObjectCycleWithInvalidCycleAndKeepNothing(t *testing.T) {
	t.Parallel()
	a, b, _ := refCycleTypes()
	var runs [2]atomic.Int32
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(a, refCycleFactory(b, &runs[0]), ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(b, refCycleFactory(a, &runs[1]), ServeOptions{})
	}, loadedOptions{})
	_, err := host.Get(background, a, jsonObject("n", float64(1)), GetOptions{})
	nexttest.RequireJSONEqual(t, rejection(t, err), map[string]any{
		"code": "invalid", "reason": "cycle", "message": "dependency cycle: a(1) → b(1) → a(1)",
	})
	// Nothing is kept: the failed objects end with their references before the next get.
	scopeEventually(t, "the cycle's objects ended", func() bool {
		ended := true
		host.(*chordHost).loop().Run(func() { ended = len(host.(*chordHost).objectList()) == 0 })
		return ended
	})
	if _, err := host.Get(background, a, jsonObject("n", float64(1)), GetOptions{}); err == nil || !refContains(err.Error(), "dependency cycle") {
		t.Fatalf("second get = %v, want a dependency cycle", err)
	}
	if got := [2]int32{runs[0].Load(), runs[1].Load()}; got != [2]int32{2, 2} {
		t.Fatalf("factory runs = %v, want [2 2]", got)
	}
}

func refContains(text, part string) bool { return strings.Contains(text, part) }

func refCycleTypes() (*contracts.Contract, *contracts.Contract, *contracts.Contract) {
	make := func(name string) *contracts.Contract {
		return mustContract(contracts.Local(name, contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{contracts.Prop("n", contracts.Int())},
			Members: []contracts.LocalEntry{contracts.Mem("v", contracts.Str())},
		}))
	}
	return make("a"), make("b"), make("c")
}

// refCycleFactory is `({ n }, self) => ({ v: self.get(next, { n }).v })`; runs counts its calls.
func refCycleFactory(next *contracts.Contract, runs *atomic.Int32) LocalFactory {
	return func(params *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
		runs.Add(1)
		return contracts.MembersImplementation{State: map[string]chord.Watchable[delta.JsonValue]{
			"v": Expose(self.Get(next, jsonObject("n", params.Value("n"))).Member("v")),
		}}, nil
	}
}

// reference.test.ts › cycles (Q5) › fail a three-object cycle.
func TestCyclesQ5FailAThreeObjectCycle(t *testing.T) {
	t.Parallel()
	a, b, c := refCycleTypes()
	var runs atomic.Int32
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		for _, pair := range [][2]*contracts.Contract{{a, b}, {b, c}, {c, a}} {
			if err := h.Serve(pair[0], refCycleFactory(pair[1], &runs), ServeOptions{}); err != nil {
				return err
			}
		}
		return nil
	}, loadedOptions{})
	_, err := host.Get(background, a, jsonObject("n", float64(1)), GetOptions{})
	if err == nil || err.Error() != "dependency cycle: a(1) → b(1) → c(1) → a(1)" {
		t.Fatalf("get = %v, want dependency cycle: a(1) → b(1) → c(1) → a(1)", err)
	}
}

// reference.test.ts › cycles (Q5) › fail an object that gets itself.
func TestCyclesQ5FailAnObjectThatGetsItself(t *testing.T) {
	t.Parallel()
	a, _, _ := refCycleTypes()
	var runs atomic.Int32
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error { return h.Serve(a, refCycleFactory(a, &runs), ServeOptions{}) }, loadedOptions{})
	_, err := host.Get(background, a, jsonObject("n", float64(1)), GetOptions{})
	if err == nil || err.Error() != "dependency cycle: a(1) → a(1)" {
		t.Fatalf("get = %v, want dependency cycle: a(1) → a(1)", err)
	}
}

// reference.test.ts › GC › 10,000 calls on one reference retain flat memory, without a caller's signal / with a
// long-lived caller's signal.
func TestGC10000CallsOnOneReferenceRetainFlatMemory(t *testing.T) {
	long, cancel := chordctx.WithCancel(background)
	defer cancel(nil)
	for _, tc := range []struct {
		name   string
		caller context.Context
	}{
		{"without a caller's signal", background},
		{"with a long-lived caller's signal", chordctx.WithAbortSignal(background, long)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := refLoadCounter(t)
			counter := refGet(t, host, refCounter, jsonObject())
			run := func() {
				for range 10_000 {
					if _, err := counter.Call("bump", nil, tc.caller); err != nil {
						t.Fatalf("bump: %v", err)
					}
				}
			}
			run()
			before := settledHeap()
			run()
			mid := settledHeap()
			run()
			after := settledHeap()
			// The leak retained about 350 B per call, every round; a document commit itself retains nothing. Garbage of
			// other tests' background work shows in one round at most: a leak grows in both.
			grew := func(from, to uint64) uint64 {
				if to <= from {
					return 0
				}
				return to - from
			}
			if first, second := grew(before, mid), grew(mid, after); first >= 500_000 && second >= 500_000 {
				t.Fatalf("heap grew by %d and %d bytes over two rounds of 10,000 calls, want less than 500000", first, second)
			}
		})
	}
}

// reference.test.ts › GC › a released reference keeps neither its contract nor its object.
func TestGCAReleasedReferenceKeepsNeitherItsContractNorItsObject(t *testing.T) {
	t.Parallel()
	var objects []weak.Pointer[attempt]
	var mu sync.Mutex
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(refViewer, func(params *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			mu.Lock()
			objects = append(objects, weak.Make(self.(*attempt)))
			mu.Unlock()
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(params.Value("id"))},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	var reference *Reference
	var same weak.Pointer[contracts.Contract]
	func() {
		// The caller's own declaration, equal to the served one.
		contract := mustContract(contracts.Local("app.viewer", contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())},
			Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int())},
		}))
		reference = refGet(t, host, contract, jsonObject("id", float64(1)))
		_, err := reference.Member("n").Watch(background)
		must(t, err)
		reference.Release()
		same = weak.Make(contract)
	}()
	expectCollectedEventually(t, same)
	mu.Lock()
	expectCollectedEventually(t, objects...)
	mu.Unlock()
	if v, err := reference.Member("n").Value(); err != nil || v != float64(1) {
		t.Fatalf("n.value = %v (%v), want 1", v, err)
	}
}

// reference.test.ts › GC › a released reference whose state was read keeps no host.
func TestGCAReleasedReferenceWhoseStateWasReadKeepsNoHost(t *testing.T) {
	t.Parallel()
	var reference *Reference
	var hosts []weak.Pointer[chordHost]
	func() {
		host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
			return h.Serve(refViewer, func(params *delta.JsonObject, _ Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(params.Value("id"))},
				}, nil
			}, ServeOptions{})
		}, loadedOptions{})
		reference = refGet(t, host, refViewer, jsonObject("id", float64(1)))
		if got := reference.State().Value(); got.Kind != RefStateLive {
			t.Fatalf("state = %+v, want live", got)
		}
		watch, err := reference.State().Watch(background)
		must(t, err)
		_, err = watch.Stop()
		must(t, err)
		reference.Release()
		hosts = append(hosts, weak.Make(host.(*chordHost)))
	}()
	expectCollectedEventually(t, hosts...)
	if got := reference.State().Value(); got.Kind != RefStateEnded || got.Error.Code != data.CodeReleased {
		t.Fatalf("state = %+v, want ended released", got)
	}
	// Never read, kept as a plain value: no source, instance or batch (which keeps the host).
	if v, err := reference.Member("n").Value(); err != nil || v != float64(1) {
		t.Fatalf("n.value = %v (%v), want 1", v, err)
	}
}

// reference.test.ts › GC › a released reference whose state was read after a failure keeps neither the failure's error nor
// the host.
func TestGCAReleasedReferenceWhoseStateWasReadAfterAFailureKeepsNeitherTheFailuresErrorNorTheHost(t *testing.T) {
	t.Parallel()
	var reference *Reference
	var errs []weak.Pointer[data.ChordError]
	var hosts []weak.Pointer[chordHost]
	func() {
		host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
			return h.Serve(refViewer, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				self.Open(func(context.Context) (any, error) { return nil, data.Broken(errors.New("no configuration")) },
					func(any, NativeCloseReason, context.Context) error { return nil })
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(float64(1))},
				}, nil
			}, ServeOptions{})
		}, loadedOptions{})
		var err error
		reference, err = host.Hold(background, refViewer, jsonObject("id", float64(1)), GetOptions{})
		must(t, err)
		scopeEventually(t, "the reference failed", func() bool { return refKind(reference) == RefStateFailed })
		failure := reference.State().Value()
		errs = append(errs, weak.Make(failure.Cause.Error))
		hosts = append(hosts, weak.Make(host.(*chordHost)))
		reference.Release()
	}()
	expectCollectedEventually(t, errs...)
	expectCollectedEventually(t, hosts...)
	if got := reference.State().Value(); got.Kind != RefStateEnded || got.Error.Code != data.CodeReleased {
		t.Fatalf("state = %+v, want ended released", got)
	}
}

// reference.test.ts › GC › a hold released while it waits unbound keeps nothing: the reference and its contract leave the
// index and its clock.
func TestGCAHoldReleasedWhileItWaitsUnboundKeepsNothingTheReferenceAndItsContractLeaveTheIndexAndItsClock(t *testing.T) {
	t.Parallel()
	host := newHost(t, HostOptions{OnError: func(HostError) {}})
	mustLoad(t)(host.Load(nil, background))
	var references []weak.Pointer[Reference]
	var contractRefs []weak.Pointer[contracts.Contract]
	func() {
		same := mustContract(contracts.Local("app.viewer", contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())},
			Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int())},
		}))
		reference, err := host.Hold(background, same, jsonObject("id", float64(1)), GetOptions{})
		must(t, err)
		reference.Release()
		references = append(references, weak.Make(reference))
		contractRefs = append(contractRefs, weak.Make(same))
	}()
	expectCollectedEventually(t, references...)
	expectCollectedEventually(t, contractRefs...)
	if host == nil {
		t.Fatal("no host")
	}
}

// reference.test.ts › GC › a released hold keeps neither its object, nor its state's watches, nor a remote object without a
// link.
func TestGCAReleasedHoldKeepsNeitherItsObjectNorItsStatesWatchesNorARemoteObjectWithoutALink(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var objects []weak.Pointer[attempt]
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(refViewer, func(params *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			mu.Lock()
			objects = append(objects, weak.Make(self.(*attempt)))
			mu.Unlock()
			self.Open(func(ctx context.Context) (any, error) {
				// Never opens: the wait for the end of ctx is the host's (a join does not wait for the open's task).
				_, err := chordctx.Receive(ctx, (<-chan struct{})(nil))
				return nil, err
			},
				func(any, NativeCloseReason, context.Context) error { return nil })
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(params.Value("id"))},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	client := newHost(t, HostOptions{OnError: func(HostError) {}})
	mustLoad(t)(client.Load(nil, background))
	var watches []weak.Pointer[chord.NativeWatch[*RefState]]
	var remotes []weak.Pointer[remoteObject]
	func() {
		local, err := host.Hold(background, refViewer, jsonObject("id", float64(1)), GetOptions{})
		must(t, err)
		remote, err := client.Hold(background, Notes, routeS("S1"), GetOptions{})
		must(t, err)
		for _, ref := range []*Reference{local, remote} {
			watch, err := ref.State().Watch(background)
			must(t, err)
			watches = append(watches, weak.Make(watch.(*chord.NativeWatch[*RefState])))
		}
		client.(*chordHost).loop().Run(func() {
			if object, ok := remote.binding.target().(*remoteObject); ok {
				remotes = append(remotes, weak.Make(object))
			}
		})
		// A member watch waiting for the first value, and a parked call: both rejected by the release.
		var waits sync.WaitGroup
		waits.Add(2)
		go func() { defer waits.Done(); _, _ = local.Member("n").Watch(background) }()
		go func() { defer waits.Done(); _, _ = remote.Call("wait", nil, background) }()
		deliveredOn(host, client)
		local.Release()
		remote.Release()
		waits.Wait()
	}()
	mu.Lock()
	expectCollectedEventually(t, objects...)
	mu.Unlock()
	expectCollectedEventually(t, watches...)
	expectCollectedEventually(t, remotes...)
}

// reference.test.ts › release › rejects the calls made through the reference with released and aborts their handlers'
// contexts.
func TestReleaseRejectsTheCallsMadeThroughTheReferenceWithReleasedAndAbortsTheirHandlersContexts(t *testing.T) {
	t.Parallel()
	slow := mustContract(contracts.Local("app.slow", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1, Members: []contracts.LocalEntry{contracts.Mem("wait", contracts.NewMethod())},
	}))
	var mu sync.Mutex
	var aborted []error
	entered := make(chan struct{}, 2)
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(slow, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{"wait": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
					entered <- struct{}{}
					UntilAborted(ctx)
					mu.Lock()
					aborted = append(aborted, context.Cause(ctx))
					mu.Unlock()
					return nil, nil
				}},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	first := refGet(t, host, slow, jsonObject())
	second := refGet(t, host, slow, jsonObject())
	pending := make(chan error, 1)
	other := make(chan error, 1)
	go func() { _, err := first.Call("wait", nil, background); pending <- err }()
	<-entered
	go func() { _, err := second.Call("wait", nil, background); other <- err }()
	<-entered
	first.Release()
	nexttest.RequireJSONEqual(t, rejection(t, <-pending), map[string]any{"code": "released", "message": "app.slow: released"})
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(aborted) }
	scopeEventually(t, "the first handler's context aborted", func() bool { return count() == 1 })
	second.Release()
	<-other
	scopeEventually(t, "the second handler's context aborted", func() bool { return count() == 2 })
}

// reference.test.ts › release › reads, watches and calls after the object ended carry the end's reason; the holder's own
// release has none.
func TestReleaseReadsWatchesAndCallsAfterTheObjectEndedCarryTheEndsReasonTheHoldersOwnReleaseHasNone(t *testing.T) {
	t.Parallel()
	ended := mustContract(contracts.Local("app.ended", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1, Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int()), contracts.Mem("m", contracts.NewMethod())},
	}))
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(ended, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State:   map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(float64(1))},
				Methods: map[string]contracts.MethodFunction{"m": func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil }},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	end := refGet(t, host, ended, jsonObject())
	released := refGet(t, host, ended, jsonObject())
	released.Release()
	must(t, host.Close(background))
	val, readErr := end.Member("n").Value()
	must(t, readErr)
	if val != float64(1) {
		t.Fatalf("end.n.value = %v, want 1", val)
	}
	endOf := func(st *RefState) string {
		if st.Kind == RefStateEnded {
			return refReason(st.Error)
		}
		return string(st.Kind)
	}
	_, watchErr := end.Member("n").Watch(background)
	_, callErr := end.Call("m", nil, background)
	if got := []string{endOf(end.State().Value()), refReason(watchErr), refReason(callErr)}; !slices.Equal(got, []string{"released/ended", "released/ended", "released/ended"}) {
		t.Fatalf("reasons = %v, want released/ended three times", got)
	}
	ownVal, ownErr := released.Member("n").Value()
	must(t, ownErr)
	if ownVal != float64(1) || endOf(released.State().Value()) != "released/undefined" {
		t.Fatalf("released = [%v %s], want [1 released/undefined]", ownVal, endOf(released.State().Value()))
	}
}

var refTwo = mustContract(contracts.Remote("app.two", contracts.RemoteDeclaration{
	Version: 1, Params: contracts.Params{},
	HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return serverAddress(), nil },
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("m", contracts.Int()),
		contracts.StateEntry("n", contracts.Int()),
	},
	Methods: []contracts.RemoteMethodEntry{contracts.Meth("bump", contracts.NewMethod())},
	Ticks:   []contracts.TickEntry{contracts.Tick("edit", contracts.TickDeclaration{Gives: []string{"n", "bump"}})},
}))

// refTwoHost is a server host (principal owner) serving Two's view variant and a Holder that gets Two in its factory.
func refTwoHost(t *testing.T, seen func(two *Reference)) Host {
	t.Helper()
	holder := mustContract(contracts.Local("app.holder", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1, Members: []contracts.LocalEntry{contracts.Mem("n", contracts.Int())},
	}))
	host := newHost(t, HostOptions{Address: new(Server.Address(nil)), Principal: ownerPrincipal(), OnError: func(HostError) {}})
	mustLoad(t)(host.Load([]HostFacet{{Name: "@test/app", Facet: DefineFacet(func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(refTwo, func(*delta.JsonObject, data.Principal, AdmittedValue, Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State:      map[string]chord.Watchable[delta.JsonValue]{"m": refConstant(float64(1))},
				StateBuild: map[string]contracts.StateBuilder{"n": func() chord.Watchable[delta.JsonValue] { return refConstant(float64(2)) }},
				Methods:    map[string]contracts.MethodFunction{"bump": func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil }},
			}, nil
		}, ServeOptions{Admit: func(*delta.JsonObject, data.Principal, AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
			return refConstant(Allow(delta.NewJsonObject(0))), nil
		}}); err != nil {
			return err
		}
		return h.Serve(holder, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			seen(self.Get(refTwo, jsonObject()))
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"n": refConstant(float64(1))},
			}, nil
		}, ServeOptions{})
	})}}, background))
	return host
}

// reference.test.ts › remote references › have every member of every variant; variant is undefined before live and released
// after release.
func TestRemoteReferencesHaveEveryMemberOfEveryVariantVariantIsUndefinedBeforeLiveAndReleasedAfterRelease(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []any
	host := refTwoHost(t, func(two *Reference) {
		_, hasBump := two.binding.methods["bump"]
		granted, err := two.Granted()
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, []any{two.Member("m") != nil, two.Member("n") != nil, hasBump}, []any{len(granted), err})
	})
	mu.Lock()
	nexttest.RequireJSONEqual(t, []any{seen[0], seen[1].([]any)[0]}, []any{[]any{true, true, true}, 0})
	mu.Unlock()
	two := refGet(t, host, refTwo, jsonObject())
	if _, err := two.Member("n").Value(); err == nil || err.Error() != `app.two has not granted "n"` {
		t.Fatalf("n.value = %v, want it to throw has not granted", err)
	}
	two.Release()
	if granted, err := two.Granted(); err != nil || len(granted) != 0 {
		t.Fatalf("granted after release = %v (%v), want empty", granted, err)
	}
	if v, err := two.Member("m").Value(); err != nil || v != float64(1) {
		t.Fatalf("m.value after release = %v (%v), want 1", v, err)
	}
	if _, err := two.Member("n").Value(); err == nil || err.Error() != `app.two has not granted "n"` {
		t.Fatalf("n.value after release = %v, want has not granted", err)
	}
}

// reference.test.ts › a given member its last grant lacks, at its reference's end (ERNDL-1536).
func TestGivenMemberLastGrantLacksAtReferencesEnd(t *testing.T) {
	t.Parallel()
	two := mustContract(contracts.Remote("test.two", contracts.RemoteDeclaration{
		Version: 1, Params: contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return serverAddress(), nil },
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("n", contracts.Int())},
		Ticks:       []contracts.TickEntry{contracts.Tick("counter", contracts.TickDeclaration{Gives: []string{"n"}})},
	}))
	ungranted := func(t *testing.T) (Host, *Reference, *ReferenceMember) {
		t.Helper()
		h := newHost(t, HostOptions{Address: new(Server.Address(nil)), Principal: ownerPrincipal(), OnError: func(HostError) {}})
		facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(two, func(*delta.JsonObject, data.Principal, AdmittedValue, Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					StateBuild: map[string]contracts.StateBuilder{"n": func() chord.Watchable[delta.JsonValue] { return refConstant(float64(7)) }},
				}, nil
			}, ServeOptions{Admit: func(*delta.JsonObject, data.Principal, AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return refConstant(Allow(delta.NewJsonObject(0))), nil
			}})
		})
		mustLoad(t)(h.Load(nil, background))
		ref := mustHold(t, h, two, jsonObject())
		n := ref.Member("n")
		_, err := h.Reload([]HostFacet{{Name: "@test/app", Facet: facet}}, background, ReloadOptions{})
		must(t, err)
		waitLive(t, ref)
		return h, ref, n
	}

	t.Run("read before the release, keeps its own failure after it", func(t *testing.T) {
		h, ref, n := ungranted(t)
		defer closeHosts(t, h)
		if _, err := n.Value(); err == nil || !strings.Contains(err.Error(), "has not granted") {
			t.Fatalf("n.value before release = %v, want has not granted", err)
		}
		ref.Release()
		if _, err := n.Value(); err == nil || !strings.Contains(err.Error(), "has not granted") {
			t.Fatalf("n.value after release = %v, want has not granted", err)
		}
		if granted, err := ref.Granted(); err != nil || granted["n"] {
			t.Fatalf("granted after release = %v (%v), want no n", granted, err)
		}
	})

	t.Run("never read before the release, fails after it as it would have before", func(t *testing.T) {
		h, ref, n := ungranted(t)
		defer closeHosts(t, h)
		ref.Release()
		if _, err := n.Value(); err == nil || err.Error() != `test.two has not granted "n"` {
			t.Fatalf("n.value after release = %v, want test.two has not granted \"n\"", err)
		}
	})

	t.Run("its source keeps the not-granted failure after the release, as the reference's reads do", func(t *testing.T) {
		h, ref, n := ungranted(t)
		defer closeHosts(t, h)
		var src state.DeriveSource
		var err error
		ref.binding.loop.Run(func() { src, err = resolveWatchable(n) })
		must(t, err)
		if _, err := src.Value(); err == nil || err.Error() != `test.two has not granted "n"` {
			t.Fatalf("source.Value before release = %v, want has not granted", err)
		}
		ref.Release()
		if _, err := n.Value(); err == nil || err.Error() != `test.two has not granted "n"` {
			t.Fatalf("n.Value after release = %v, want has not granted", err)
		}
		if _, err := src.Value(); err == nil || err.Error() != `test.two has not granted "n"` {
			t.Fatalf("source.Value after release = %v, want has not granted", err)
		}
	})

	t.Run("a live derive over it keeps the not-granted failure when the reference ends", func(t *testing.T) {
		leaf := mustContract(contracts.Remote("test.leaf", contracts.RemoteDeclaration{
			Version: 1, Params: contracts.Params{},
			HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return serverAddress(), nil },
			State:       []contracts.RemoteStateEntry{contracts.StateEntry("n", contracts.Int())},
			Ticks:       []contracts.TickEntry{contracts.Tick("counter", contracts.TickDeclaration{Gives: []string{"n"}})},
		}))
		readerType := mustContract(contracts.Local("test.reader", contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{},
			Members: []contracts.LocalEntry{contracts.Mem("plus", contracts.Int())},
		}))
		prefsType := mustContract(contracts.Local("test.prefs", contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{},
			Members: []contracts.LocalEntry{contracts.Mem("on", contracts.Bool()), contracts.Mem("off", contracts.NewMethod())},
		}))
		h := newHost(t, HostOptions{Address: new(Server.Address(nil)), Principal: ownerPrincipal(), OnError: func(HostError) {}})
		defer closeHosts(t, h)
		var dep *Reference
		facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			if err := fh.Serve(prefsType, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				on := self.Writable(true)
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"on": self.Derive([]any{on}, func(v []any) (delta.JsonValue, error) { return v[0], nil })},
					Methods: map[string]contracts.MethodFunction{"off": func(delta.JsonValue, context.Context) (delta.JsonValue, error) {
						return nil, on.Set(false)
					}},
				}, nil
			}, ServeOptions{}); err != nil {
				return err
			}
			if err := fh.Serve(leaf, func(*delta.JsonObject, data.Principal, AdmittedValue, Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					StateBuild: map[string]contracts.StateBuilder{"n": func() chord.Watchable[delta.JsonValue] { return refConstant(float64(7)) }},
				}, nil
			}, ServeOptions{Admit: func(_ *delta.JsonObject, _ data.Principal, self AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return self.Derive([]any{self.Get(prefsType, jsonObject()).Member("on")}, func(v []any) (delta.JsonValue, error) {
					if v[0] == true {
						return Allow(jsonObject("granted", []delta.JsonValue{"counter"})), nil
					}
					return Allow(delta.NewJsonObject(0)), nil
				}), nil
			}}); err != nil {
				return err
			}
			return fh.Serve(readerType, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				dep = self.Get(leaf, jsonObject())
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"plus": self.Derive([]any{dep.Member("n")}, func(v []any) (delta.JsonValue, error) { return v[0].(float64) + 1, nil }),
					},
				}, nil
			}, ServeOptions{})
		})
		mustLoad(t)(h.Load([]HostFacet{{Name: "@test/app", Facet: facet}}, background))
		reader := refGet(t, h, readerType, jsonObject())
		n := dep.Member("n")
		if v, err := reader.Member("plus").Value(); err != nil || v != float64(8) {
			t.Fatalf("plus = %v (%v), want 8", v, err)
		}
		prefs := refGet(t, h, prefsType, jsonObject())
		if _, err := prefs.Call("off", nil, background); err != nil {
			t.Fatal(err)
		}
		rhWaitFor(t, func() bool {
			g, err := dep.Granted()
			return err == nil && dep.State().Value().Kind == RefStateLive && !g["n"]
		})
		if _, err := reader.Member("plus").Value(); err == nil || !strings.Contains(err.Error(), `test.leaf has not granted "n"`) {
			t.Fatalf("plus after ungrant = %v, want has not granted", err)
		}
		dep.Release()
		if kind := reader.State().Value().Kind; kind != RefStateLive {
			t.Fatalf("reader state = %v, want live", kind)
		}
		if _, err := n.Value(); err == nil || err.Error() != `test.leaf has not granted "n"` {
			t.Fatalf("n after release = %v, want has not granted", err)
		}
		if _, err := reader.Member("plus").Value(); err == nil || !strings.Contains(err.Error(), `test.leaf has not granted "n"`) {
			t.Fatalf("plus after dep release = %v, want has not granted", err)
		}
	})

	t.Run("a reference never live (denied first) has no last grant: a handle reads the end's error", func(t *testing.T) {
		h := newHost(t, HostOptions{Address: new(Server.Address(nil)), Principal: ownerPrincipal(), OnError: func(HostError) {}})
		defer closeHosts(t, h)
		facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(two, func(*delta.JsonObject, data.Principal, AdmittedValue, Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					StateBuild: map[string]contracts.StateBuilder{"n": func() chord.Watchable[delta.JsonValue] { return refConstant(float64(7)) }},
				}, nil
			}, ServeOptions{Admit: func(*delta.JsonObject, data.Principal, AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return refConstant(Deny("not admitted")), nil
			}})
		})
		mustLoad(t)(h.Load(nil, background))
		ref := mustHold(t, h, two, jsonObject())
		n := ref.Member("n")
		_, err := h.Reload([]HostFacet{{Name: "@test/app", Facet: facet}}, background, ReloadOptions{})
		must(t, err)
		rhWaitFor(t, func() bool { return ref.State().Value().Kind == RefStateFailed })
		if _, err := n.Value(); err == nil || !strings.Contains(err.Error(), "not admitted") {
			t.Fatalf("n.value while denied = %v, want not admitted", err)
		}
		ref.Release()
		if _, err := n.Value(); err == nil || err.Error() != "test.two: released" {
			t.Fatalf("n.value after release = %v, want test.two: released", err)
		}
	})
}

// reference.test.ts › remote reference types › narrow on variant; RefIn picks variants. Type-level in Pi (expectTypeOf):
// the Go mechanism is Reference.Variant, which names the variant a remote reference is bound to and is the one place a
// local contract's reference reports none.
func TestRemoteReferenceTypesNarrowOnVariantRefInPicksVariants(t *testing.T) {
	t.Parallel()
	host := refTwoHost(t, func(*Reference) {})
	two := refGet(t, host, refTwo, jsonObject())
	if granted, err := two.Granted(); err != nil || len(granted) != 0 {
		t.Fatalf("granted = %v, %v, want empty", granted, err)
	}
	counter := refGet(t, refLoadCounter(t), refCounter, jsonObject())
	if granted, err := counter.Granted(); err != nil || len(granted) != 0 {
		t.Fatalf("a local reference's granted = %v, %v, want empty", granted, err)
	}
	if two.Member("m") == nil || two.Member("zzz") != nil {
		t.Fatalf("Member does not tell the contract's members from others")
	}
}

// reference.test.ts › remote reference types › a held reference's variant may be undefined (before its first binding) and
// still narrows. Type-level in Pi: Held is Reference, and Variant reports bound false before the first binding.
func TestRemoteReferenceTypesAHeldReferencesVariantMayBeUndefinedBeforeItsFirstBindingAndStillNarrows(t *testing.T) {
	t.Parallel()
	// A type nobody serves: a held reference waits unbound.
	host := newHost(t, HostOptions{Address: new(Server.Address(nil)), Principal: ownerPrincipal(), OnError: func(HostError) {}})
	mustLoad(t)(host.Load(nil, background))
	var held *Held
	var err error
	held, err = host.Hold(background, refTwo, jsonObject(), GetOptions{})
	must(t, err)
	if granted, err := held.Granted(); err != nil || len(granted) != 0 {
		t.Fatalf("granted before the first binding = %v, %v, want empty", granted, err)
	}
	if kind := refKind(held); kind != RefStateFailed {
		t.Fatalf("held state = %s, want failed (waiting)", kind)
	}
	held.Retry()
	held.Release()
}

// --- keyed state members (slice 6a §12) ---

var (
	refNote = contracts.Obj(contracts.Prop("title", contracts.Str()))
	refMemo = func() *documents.DocumentDefinition {
		definition, err := documents.DefineDocument("memo", documents.DocumentOptions{
			Schema: refNote, Version: 1, Keyed: true, Initial: func() *delta.JsonObject { return jsonObject("title", "") },
		})
		if err != nil {
			panic(err)
		}
		return definition
	}()
	refNoteStore = mustContract(contracts.Local("app.note-store", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1,
		Members: []contracts.LocalEntry{
			contracts.Mem("notes", contracts.Keyed(refNote)),
			contracts.Mem("write", contracts.NewMethod(contracts.Obj(contracts.Prop("id", contracts.Str()), contracts.Prop("title", contracts.Str())))),
			contracts.Mem("remove", contracts.NewMethod(contracts.Str())),
		},
	}))
	refRelay = mustContract(contracts.Local("app.relay", contracts.LocalDeclaration{
		Params:  contracts.Params{},
		Version: 1, Members: []contracts.LocalEntry{contracts.Mem("notes", contracts.Keyed(refNote))},
	}))
	// refNoteView is a view of note `id`; views of one note with another `copy` are other objects.
	refNoteView = mustContract(contracts.Local("app.note-view", contracts.LocalDeclaration{
		Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Str()), contracts.Prop("copy", contracts.Int())},
		Members: []contracts.LocalEntry{contracts.Mem("note", refNote)},
	}))
)

func refTitle(title string) *delta.JsonObject { return jsonObject("title", title) }

// refStoreFactory serves the note store over definition: write and remove change and retire a note; memos receives the handle.
func refStoreFactory(definition *documents.DocumentDefinition, memos func(*documents.Keyed)) LocalFactory {
	return func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
		notes := self.Document(definition).(*documents.Keyed)
		memos(notes)
		return contracts.MembersImplementation{
			Keyed: kmKeyed(notes),
			Methods: map[string]contracts.MethodFunction{
				"write": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
					object := args.(*delta.JsonObject)
					_, err := notes.Change(ctx, object.Value("id").(string), func(draft *delta.Object) (any, error) {
						return nil, draft.Set("title", object.Value("title"))
					})
					return nil, err
				},
				"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
					return nil, notes.Retire(ctx, args.(string))
				},
			},
		}, nil
	}
}

// refNoteViewFactory pins one key of the store's notes (through the relay when viaRelay); pinned receives its at(key).
func refNoteViewFactory(viaRelay bool, pinned func(*KeyedMemberAt), refs func(*Reference)) LocalFactory {
	return func(params *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
		var source *Reference
		if viaRelay {
			source = self.Get(refRelay, jsonObject())
		} else {
			source = self.Get(refNoteStore, jsonObject())
		}
		refs(source)
		note, err := source.Keyed("notes").At(params.Value("id").(string))
		if err != nil {
			return contracts.MembersImplementation{}, err
		}
		pinned(note)
		return contracts.MembersImplementation{
			State: map[string]chord.Watchable[delta.JsonValue]{"note": Expose(note)},
		}, nil
	}
}

// refNotes is Pi's `notes(options)`.
type refNotes struct {
	Host   Host
	Errors *hostErrors
	Store  *Reference
	mu     sync.Mutex
	memos  *documents.Keyed
	pinned []*KeyedMemberAt
	refs   []*Reference
}

func (n *refNotes) Memos() *documents.Keyed {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.memos
}

func (n *refNotes) Pinned() []*KeyedMemberAt {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.pinned)
}

func refServeNotes(t *testing.T, viaRelay bool) *refNotes {
	t.Helper()
	n := &refNotes{}
	n.Host, n.Errors = loaded(t, func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(refNoteStore, refStoreFactory(refMemo, func(notes *documents.Keyed) {
			n.mu.Lock()
			n.memos = notes
			n.mu.Unlock()
		}), ServeOptions{}); err != nil {
			return err
		}
		if err := h.Serve(refRelay, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Keyed: kmKeyed(self.Get(refNoteStore, jsonObject()).Keyed("notes")),
			}, nil
		}, ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(refNoteView, refNoteViewFactory(viaRelay, func(at *KeyedMemberAt) {
			n.mu.Lock()
			n.pinned = append(n.pinned, at)
			n.mu.Unlock()
		}, func(ref *Reference) {
			n.mu.Lock()
			n.refs = append(n.refs, ref)
			n.mu.Unlock()
		}), ServeOptions{})
	}, loadedOptions{})
	n.Store = refGet(t, n.Host, refNoteStore, jsonObject())
	return n
}

func refWrite(t testing.TB, store *Reference, id, title string) {
	t.Helper()
	_, err := store.Call("write", jsonObject("id", id, "title", title), background)
	must(t, err)
}

// refSourcePins is the pins on the key's source of the notes slot, and whether the slot has it.
func refSourcePins(host Host, notes *documents.Keyed, key string) (pins int, has bool) {
	host.(*chordHost).loop().Run(func() {
		if source := notes.Slot.KeySourceOf(key); source != nil {
			pins, has = source.Pins(), true
		}
	})
	return pins, has
}

// reference.test.ts › keyed state members (slice 6a §12) › a consumer's at(key) is the provider's per-key source, loaded
// before it goes live; retirement carries the flag.
func TestKeyedStateMembersAConsumersAtKeyIsTheProvidersPerKeySourceLoadedBeforeItGoesLiveRetirementCarriesTheFlag(t *testing.T) {
	t.Parallel()
	n := refServeNotes(t, false)
	refWrite(t, n.Store, "a", "x")
	view := refGet(t, n.Host, refNoteView, jsonObject("id", "a", "copy", float64(1)))
	nexttest.RequireJSONEqual(t, kmMember(t, view, "note"), refTitle("x"))
	changes := kmWatch(t, view.Member("note"))
	refWrite(t, n.Store, "a", "y")
	deliveredOn(n.Host)
	_, err := n.Store.Call("remove", "a", background)
	must(t, err)
	deliveredOn(n.Host)
	nexttest.RequireJSONEqual(t, msCalls(changes.Items()), []any{
		[]any{"value", refTitle("y"), []any{[]any{"s", []any{"title"}, "y"}}, false},
		[]any{"value", refTitle(""), []any{[]any{"r", refTitle("")}}, true},
	})
	view.Release()
	must(t, n.Host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › two consumers of one key each hold their own pin (references own
// their keys); each released once, with its reference.
func TestKeyedStateMembersTwoConsumersOfOneKeyEachHoldTheirOwnPinReferencesOwnTheirKeysEachReleasedOnceWithItsReference(t *testing.T) {
	t.Parallel()
	n := refServeNotes(t, false)
	refWrite(t, n.Store, "a", "x")
	first := refGet(t, n.Host, refNoteView, jsonObject("id", "a", "copy", float64(1)))
	second := refGet(t, n.Host, refNoteView, jsonObject("id", "a", "copy", float64(2)))
	pinned := n.Pinned()
	sources := make([]state.DeriveSource, len(pinned))
	for i, at := range pinned {
		n.Host.(*chordHost).loop().Run(func() { sources[i], _ = at.source() })
	}
	// Each reference's own source of the key, on the store's instance (decision "References are the only indirection").
	if len(sources) != 2 || sources[0] == sources[1] {
		t.Fatalf("the two views' sources are one or missing: %v", sources)
	}
	shared := func() *documents.KeySource {
		var source *documents.KeySource
		n.Host.(*chordHost).loop().Run(func() { source = n.Memos().Slot.KeySourceOf("a") })
		return source
	}()
	if pins, _ := refSourcePins(n.Host, n.Memos(), "a"); shared == nil || pins != 2 {
		t.Fatalf("pins = %d, want two pins on the key's source", pins)
	}
	first.Release()
	// The first view's teardown releases its pin in the background: wait for it before asserting what stays.
	scopeEventually(t, "the first view ended", func() bool { return len(presenceList(t, n.Host, refNoteView)) == 1 })
	scopeEventually(t, "one pin stays on the same source", func() bool {
		var source *documents.KeySource
		n.Host.(*chordHost).loop().Run(func() { source = n.Memos().Slot.KeySourceOf("a") })
		pins, _ := refSourcePins(n.Host, n.Memos(), "a")
		return source == shared && pins == 1
	})
	second.Release()
	scopeEventually(t, "the key's source is dropped", func() bool {
		_, has := refSourcePins(n.Host, n.Memos(), "a")
		return !has
	})
	must(t, n.Host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › a re-exposed keyed member resolves to the ultimate provider's
// source (no second tracker).
func TestKeyedStateMembersAReExposedKeyedMemberResolvesToTheUltimateProvidersSourceNoSecondTracker(t *testing.T) {
	t.Parallel()
	n := refServeNotes(t, true)
	refWrite(t, n.Store, "a", "x")
	view := refGet(t, n.Host, refNoteView, jsonObject("id", "a", "copy", float64(1)))
	nexttest.RequireJSONEqual(t, kmMember(t, view, "note"), refTitle("x"))
	// One pin on the ultimate slot, through the relay's key and the store's.
	if pins, has := refSourcePins(n.Host, n.Memos(), "a"); !has || pins != 1 {
		t.Fatalf("pins = %d (has %v), want 1", pins, has)
	}
	refWrite(t, n.Store, "a", "y")
	nexttest.RequireJSONEqual(t, kmMember(t, view, "note"), refTitle("y"))
	must(t, n.Host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › ref.member.get and watch work anywhere; at(key) only in a factory.
func TestKeyedStateMembersRefMemberGetAndWatchWorkAnywhereAtKeyOnlyInAFactory(t *testing.T) {
	t.Parallel()
	n := refServeNotes(t, false)
	notes := n.Store.Keyed("notes")
	if _, found, err := notes.Get(background, "a"); err != nil || found {
		t.Fatalf("get of an absent key = %v, %v, want absent", found, err)
	}
	if watch, err := notes.Watch(background, "a"); err != nil || watch != nil {
		t.Fatalf("watch of an absent key = %v, %v, want none", watch, err)
	}
	refWrite(t, n.Store, "a", "x")
	value, found, err := notes.Get(background, "a")
	must(t, err)
	nexttest.RequireJSONEqual(t, []any{value, found}, []any{refTitle("x"), true})
	watch, err := notes.Watch(background, "a")
	must(t, err)
	nexttest.RequireJSONEqual(t, watch.Value(), refTitle("x"))
	if _, err := notes.At("a"); err == nil || !refContains(err.Error(), "valid only in the factory") {
		t.Fatalf("at = %v, want it valid only in the factory", err)
	}
	n.Store.Release()
	<-watch.Closed()
	if end := watch.End(); end.Kind != chord.WatchEnded {
		t.Fatalf("end = %+v, want ended", end)
	}
	must(t, n.Host.Close(background))
}

// refPersisted is a persisted keyed `memo` at version, whose `migrate` (from older versions) throws.
func refPersistedMemo(version int) *documents.DocumentDefinition {
	definition, err := documents.DefineDocument("memo", documents.DocumentOptions{
		Schema: refNote, Version: version, Keyed: true, Persist: true,
		Initial:        func() *delta.JsonObject { return jsonObject("title", "") },
		Migrate:        func(*delta.JsonObject, int) (*delta.JsonObject, error) { return nil, errors.New("cannot migrate") },
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return false },
	})
	if err != nil {
		panic(err)
	}
	return definition
}

// refPersistedNotes serves the note store over definition (persisted) on st, and views pinning one key each.
func refPersistedNotes(t *testing.T, st store.Store, definition *documents.DocumentDefinition) (Host, *hostErrors) {
	t.Helper()
	return loaded(t, func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(refNoteStore, refStoreFactory(definition, func(*documents.Keyed) {}), ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(refNoteView, refNoteViewFactory(false, func(*KeyedMemberAt) {}, func(*Reference) {}), ServeOptions{})
	}, loadedOptions{Store: st})
}

// refSeeded is a store holding memo `a` = "x" at version 1, written by a host of its own.
func refSeeded(t *testing.T) *store.ChordStore {
	t.Helper()
	st := memoryStore(t)
	host, _ := refPersistedNotes(t, st, refPersistedMemo(1))
	refWrite(t, refGet(t, host, refNoteStore, jsonObject()), "a", "x")
	must(t, host.Close(background))
	return st
}

// reference.test.ts › keyed state members (slice 6a §12) › a watch(key) settling after its reference was released is ended
// at once with its pin; it rejects released. Pi lets the release land between the slot's read and the pin with two
// microtasks; Go holds the key's cold read at the store (where the watch waits on its own task) and releases then.
func TestKeyedStateMembersAWatchKeySettlingAfterItsReferenceWasReleasedIsEndedAtOnceWithItsPinItRejectsReleased(t *testing.T) {
	t.Parallel()
	gate := newReadGate()
	st := openMemoryStore(t, func(db sqlite.SqliteDatabase) sqlite.SqliteDatabase {
		return &readGateDatabase{SqliteDatabase: db, gate: gate}
	}, nil)
	t.Cleanup(gate.Release)
	seed, _ := refPersistedNotes(t, st, refPersistedMemo(1))
	refWrite(t, refGet(t, seed, refNoteStore, jsonObject()), "a", "x")
	must(t, seed.Close(background))
	var memos atomic.Pointer[documents.Keyed]
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(refNoteStore, refStoreFactory(refPersistedMemo(1), func(notes *documents.Keyed) { memos.Store(notes) }), ServeOptions{})
	}, loadedOptions{Store: st})
	storeRef := refGet(t, host, refNoteStore, jsonObject())
	gate.armed.Store(true)
	result := make(chan error, 1)
	go func() {
		_, err := storeRef.Keyed("notes").Watch(background, "a")
		result <- err
	}()
	<-gate.entered
	storeRef.Release()
	gate.Release()
	err := <-result
	if chordErr, ok := data.IsChordErrorCode(err, data.CodeReleased); !ok || chordErr == nil {
		t.Fatalf("watch = %v, want it to reject released", err)
	}
	scopeEventually(t, "the key's source is dropped", func() bool {
		_, has := refSourcePins(host, memos.Load(), "a")
		return !has
	})
	must(t, host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › a retained released factory reference keeps no provider: its
// at(key) drops the source.
func TestKeyedStateMembersARetainedReleasedFactoryReferenceKeepsNoProviderItsAtKeyDropsTheSource(t *testing.T) {
	t.Parallel()
	var objects []weak.Pointer[chordObject]
	var n *refNotes
	func() {
		n = refServeNotes(t, false)
		refWrite(t, n.Store, "a", "x")
		view := refGet(t, n.Host, refNoteView, jsonObject("id", "a", "copy", float64(1)))
		h := n.Host.(*chordHost)
		h.loop().Run(func() {
			for _, object := range h.objectList() {
				objects = append(objects, weak.Make(object))
			}
		})
		view.Release()
		n.Store.Release()
		must(t, n.Host.Close(background))
		// Pi's `memos` closure is not kept by this case; the slot's handle reaches its object.
		n.mu.Lock()
		n.memos = nil
		n.mu.Unlock()
	}()
	// The factory's reference and its at(key) are still held here (and by the host's factory).
	n.mu.Lock()
	retained := len(n.refs)
	n.mu.Unlock()
	if retained != 1 {
		t.Fatalf("factory references = %d, want 1", retained)
	}
	expectCollectedEventually(t, objects...)
	at := n.Pinned()[0]
	got, err := at.Value()
	must(t, err)
	nexttest.RequireJSONEqual(t, got, jsonObject("title", "x"))
	if _, err := at.Watch(background); err == nil {
		t.Fatalf("at.Watch after release succeeded, want released")
	} else if _, ok := data.IsChordErrorCode(err, data.CodeReleased); !ok {
		t.Fatalf("at.Watch after release = %v, want released", err)
	}
}

// reference.test.ts › keyed state members (slice 6a §12) › a persisted key a consumer pins is loaded from the store before the
// consumer goes live.
func TestKeyedStateMembersAPersistedKeyAConsumerPinsIsLoadedFromTheStoreBeforeTheConsumerGoesLive(t *testing.T) {
	t.Parallel()
	st := refSeeded(t)
	host, _ := refPersistedNotes(t, st, refPersistedMemo(1))
	view := refGet(t, host, refNoteView, jsonObject("id", "a", "copy", float64(1)))
	nexttest.RequireJSONEqual(t, kmMember(t, view, "note"), refTitle("x"))
	must(t, host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › a pin load that fails its provider parks the consumer failed {
// waiting } on it (a dependency failure).
func TestKeyedStateMembersAPinLoadThatFailsItsProviderParksTheConsumerFailedWaitingOnItADependencyFailure(t *testing.T) {
	t.Parallel()
	st := refSeeded(t)
	host, errs := refPersistedNotes(t, st, refPersistedMemo(2))
	provider := refGet(t, host, refNoteStore, jsonObject())
	view, err := host.Hold(background, refNoteView, jsonObject("id", "a", "copy", float64(1)), GetOptions{})
	must(t, err)
	scopeEventually(t, "the view failed", func() bool { return refKind(view) == RefStateFailed })
	got := view.State().Value()
	if got.Cause.Kind != data.FailureWaiting || !refContains(got.Cause.Error.Message, "cannot migrate") {
		t.Fatalf("view state = %+v, want failed waiting on cannot migrate", got)
	}
	if p := provider.State().Value(); p.Kind != RefStateFailed || p.Cause.Kind != data.FailureBroken {
		t.Fatalf("provider state = %+v, want failed broken", p)
	}
	var kinds []HostErrorKind
	for _, each := range errs.All() {
		kinds = append(kinds, each.Kind)
	}
	if !slices.Contains(kinds, ErrObjectFailed) {
		t.Fatalf("errors = %v, want object_failed among them", kinds)
	}
	view.Release()
	must(t, host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › a failed provider's ref.member.get rejects with the failure's
// cause.
func TestKeyedStateMembersAFailedProvidersRefMemberGetRejectsWithTheFailuresCause(t *testing.T) {
	t.Parallel()
	st := refSeeded(t)
	host, _ := refPersistedNotes(t, st, refPersistedMemo(2))
	provider := refGet(t, host, refNoteStore, jsonObject())
	for _, key := range []string{"a", "b"} {
		if _, _, err := provider.Keyed("notes").Get(background, key); err == nil || !refContains(err.Error(), "cannot migrate") {
			t.Fatalf("get %s = %v, want it to reject with cannot migrate", key, err)
		}
	}
	must(t, host.Close(background))
}

// reference.test.ts › keyed state members (slice 6a §12) › a provider returning something else for a keyed member fails
// broken.
func TestKeyedStateMembersAProviderReturningSomethingElseForAKeyedMemberFailsBroken(t *testing.T) {
	t.Parallel()
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		// Plugin code returning a wrong value for the keyed member.
		return h.Serve(refNoteStore, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"notes": refConstant(jsonObject())},
				Methods: map[string]contracts.MethodFunction{
					"write":  func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
					"remove": func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
				},
			}, nil
		}, ServeOptions{})
	}, loadedOptions{})
	_, err := host.Get(background, refNoteStore, jsonObject(), GetOptions{})
	if err == nil || !refContains(err.Error(), "notes: a keyed member is a keyed document handle") {
		t.Fatalf("get = %v, want notes: a keyed member is a keyed document handle", err)
	}
	must(t, host.Close(background))
}

// releasingTarget is a target whose `hold` releases the binding at once, as `ChordObject.hold` lets a presence derive
// release a holder synchronously.
type releasingTarget struct {
	target
	release func()
}

func (r *releasingTarget) hold(holder holder) { r.release() }

func (r *releasingTarget) unhold(holder holder) {}

// reference.test.ts › a binding released while it binds (fix round 5) › ends cleanly when its object's hold releases it at
// once, keeping nothing (Sol). Forced difference: Pi spies on `ChordObject.prototype.hold` while a reload binds a waiting
// reference again; Go cannot wrap a method, so the binding binds to a target whose `hold` releases it, the same call
// sequence inside `bind`.
func TestABindingReleasedWhileItBindsFixRound5EndsCleanlyWhenItsObjectsHoldReleasesItAtOnceKeepingNothingSol(t *testing.T) {
	t.Parallel()
	host := refLoadCounter(t)
	h := host.(*chordHost)
	var released weak.Pointer[Reference]
	func() {
		b := newBinding(refCounter, h, h.batch, nil, caller{}, time.Second, h.eventFlow)
		ref := b.reference
		fake := &releasingTarget{release: ref.Release}
		var failure any
		h.loop().Run(func() {
			defer func() { failure = recover() }()
			b.bind(fake)
		})
		if failure != nil {
			t.Fatalf("bind panicked: %v", failure)
		}
		if kind := ref.State().Value().Kind; kind != RefStateEnded {
			t.Fatalf("state = %s, want ended", kind)
		}
		released = weak.Make(ref)
	}()
	expectCollectedEventually(t, released)
	must(t, host.Close(background))
}

// reference.test.ts › a binding moved by a retry alone (decision "References share one wire hold") › keeps its reference,
// member handles, state watch and member watch; the sibling it leaves stays failed
func TestABindingMovedByARetryAloneKeepsItsReferenceMemberHandlesStateWatchAndMemberWatchTheSiblingItLeavesStaysFailed(t *testing.T) {
	t.Parallel()
	rig := rawProvider(t, rawLinkedOptions{Limits: link.PartLimits{Part: new(64.0)}})
	a := mustHold(t, rig.Client, Notes, jsonObject("session", "S1"))
	b := mustHold(t, rig.Client, Notes, jsonObject("session", "S1"))
	hold := bindNext(t, rig.Peer)
	waitLive(t, a)
	member := a.Member("count")
	stateWatch, err := a.State().Watch(background)
	must(t, err)
	states := statesOf(t, stateWatch)
	countWatch, err := a.Member("count").Watch(background)
	must(t, err)
	counts := nexttest.ChangesOf(countWatch)
	ops, err := link.JsonPart([]any{[]any{"r", []any{jsonObject("text", strings.Repeat("x", 100))}}})
	must(t, err)
	rig.Peer.Send(&link.StateMessage{Holds: []link.StateEntry{{
		Hold: hold, Members: []link.StateMember{{Member: editorWire(t).State["notes"], Ops: ops}},
		Failed: []link.FailedMember{}, Retired: link.NoRetired,
	}}})
	rhSync(t, rig.Peer)
	a.Retry()
	own := rig.Peer.Next("hold").(*link.HoldMessage).Hold
	bindHold(t, rig.Peer, own, jsonObject("text", "a"))
	waitLive(t, a)
	rhWaitFor(t, func() bool { return len(states.All()) >= 3 && counts.Len() >= 2 })
	if a.Member("count") != member {
		t.Fatalf("the member handle changed across the retry")
	}
	if value := memberValue(t, a, "count"); value != float64(1) {
		t.Fatalf("count = %v, want 1", value)
	}
	if kind := refStateKind(b); kind != RefStateFailed {
		t.Fatalf("the sibling's state = %v, want failed", kind)
	}
	kinds := []string{}
	for _, state := range states.All() {
		kind, _, _ := strings.Cut(state, ":")
		kinds = append(kinds, kind)
	}
	if !slices.Equal(kinds, []string{"failed", "loading", "live"}) {
		t.Fatalf("states = %v, want [failed loading live]", kinds)
	}
	values := nexttest.ValuesOf(counts.Items())
	failed, is := values[0].(nexttest.FailedValue)
	if len(values) != 2 || !is || !strings.Contains(failed.Failed, "over the wire limit") || values[1] != float64(1) {
		t.Fatalf("count's calls = %v, want [{failed: ...over the wire limit...} 1]", values)
	}
	a.Release()
	b.Release()
}

// --- ERNDL-1476: a hold's declared follow set & FollowMembers ---------------------------------------------------------

type erndl1476GateLink struct {
	link.Link
	codec    link.Codec
	mu       sync.Mutex
	holdBack bool
	queued   [][]byte
	sent     []string
}

func (l *erndl1476GateLink) Send(message []byte) {
	decoded, err := l.codec.Decode(message)
	kind := ""
	if err == nil {
		kind = decoded.Kind()
	}
	l.mu.Lock()
	l.sent = append(l.sent, kind)
	if l.holdBack && kind != "hold" {
		l.queued = append(l.queued, slices.Clone(message))
		l.mu.Unlock()
		return
	}
	l.mu.Unlock()
	l.Link.Send(message)
}

func (l *erndl1476GateLink) setHoldBack(v bool) {
	l.mu.Lock()
	l.holdBack = v
	l.mu.Unlock()
}

func (l *erndl1476GateLink) release() {
	l.mu.Lock()
	l.holdBack = false
	queued := l.queued
	l.queued = nil
	l.mu.Unlock()
	for _, msg := range queued {
		l.Link.Send(msg)
	}
}

func (l *erndl1476GateLink) sentOf(kind string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, k := range l.sent {
		if k == kind {
			out = append(out, k)
		}
	}
	return out
}

func TestHoldDeclaredFollowSetERNDL1476(t *testing.T) {
	t.Parallel()
	panel := mustContract(contracts.Remote("app.declared", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("rows", contracts.WhileFollowed(contracts.Int())),
			contracts.StateEntry("label", contracts.Str()),
		},
	}))

	newWorld := func(t *testing.T) (Host, *erndl1476GateLink) {
		t.Helper()
		serverAddr := Server.Address(nil)
		server := newHost(t, HostOptions{Address: &serverAddr, Principal: serverPrincipal(), OnError: func(HostError) {}})
		mustLoad(t)(server.Load([]HostFacet{{
			Name: "@test/app",
			Facet: DefineFacet(func(h FacetHost, _ FacetSelf) error {
				return h.Serve(panel, func(*delta.JsonObject, data.Principal, Self) (contracts.MembersImplementation, error) {
					return contracts.MembersImplementation{
						State: map[string]chord.Watchable[delta.JsonValue]{
							"rows":  Expose(state.NewConstant(float64(7))),
							"label": Expose(state.NewConstant("panel")),
						},
					}, nil
				}, ServeOptions{})
			}),
		}}, background))
		client := newHost(t, HostOptions{Principal: ownerPrincipal(), OnError: func(HostError) {}})
		mustLoad(t)(client.Load(nil, background))
		toClient, toServer := link.MemoryLinkPair()
		codec := link.BinaryCodec
		gate := &erndl1476GateLink{Link: toServer, codec: codec}
		must(t, server.Accept(toClient, LinkOptions{Principal: ownerPrincipal(), Codec: codec}, background))
		must(t, client.Connect(gate, LinkOptions{Principal: serverPrincipal(), Codec: codec}, background))
		t.Cleanup(func() {
			gate.release()
			closeHosts(t, client, server)
		})
		return client, gate
	}

	livesOf := func(t *testing.T, ref *Reference) *nexttest.Collector[any] {
		t.Helper()
		var lives nexttest.Collector[any]
		watch, err := ref.State().Watch(background)
		must(t, err)
		read := func() any {
			v, err := ref.Member("rows").Value()
			if err != nil {
				return err.Error()
			}
			return v
		}
		if watch.Value().Kind == RefStateLive {
			lives.Append(read())
		}
		watch.Start(func(_ context.Context, call chord.NativeWatchCall[*RefState]) error {
			if call.Kind == chord.WatchCallValue && call.Value.Kind == RefStateLive {
				lives.Append(read())
			}
			return nil
		})
		return &lives
	}

	t.Run("travels in the hold: the first live state carries the member, also when frames behind the hold wait", func(t *testing.T) {
		client, gate := newWorld(t)
		gate.setHoldBack(true)
		ref, err := client.Hold(background, panel, jsonObject(), GetOptions{Follow: []string{"rows"}})
		must(t, err)
		lives := livesOf(t, ref)
		rhWaitFor(t, func() bool { return lives.Len() > 0 })
		if got := lives.Items(); len(got) != 1 || got[0] != float64(7) {
			t.Fatalf("lives = %v, want [7]", got)
		}
		if got := gate.sentOf("follow"); len(got) != 0 {
			t.Fatalf("sent follow = %v, want empty", got)
		}
		ref.Release()
	})

	t.Run("joining a live shared hold: the joiner is live only with its member, the first holder stays live", func(t *testing.T) {
		client, gate := newWorld(t)
		first, err := client.Get(background, panel, jsonObject(), GetOptions{})
		must(t, err)
		firstLives := livesOf(t, first)
		joiner, err := client.Hold(background, panel, jsonObject(), GetOptions{Follow: []string{"rows"}})
		must(t, err)
		if kind := refStateKind(joiner); kind != RefStateLoading {
			t.Fatalf("joiner initial state = %v, want loading", kind)
		}
		lives := livesOf(t, joiner)
		rhWaitFor(t, func() bool { return lives.Len() > 0 })
		if got := lives.Items(); len(got) != 1 || got[0] != float64(7) {
			t.Fatalf("joiner lives = %v, want [7]", got)
		}
		if got := gate.sentOf("follow"); len(got) != 1 {
			t.Fatalf("sent follow = %v, want 1", got)
		}
		if refStateKind(first) != RefStateLive || firstLives.Len() != 1 {
			t.Fatalf("first state=%v lives=%d, want live, 1", refStateKind(first), firstLives.Len())
		}
		first.Release()
		joiner.Release()
	})

	t.Run("a getter resolves with the member; a local hold is live with it", func(t *testing.T) {
		client, _ := newWorld(t)
		got, err := client.Get(background, panel, jsonObject(), GetOptions{FollowAll: true})
		must(t, err)
		if v := memberValue(t, got, "rows"); v != float64(7) {
			t.Fatalf("rows = %v, want 7", v)
		}
		got.Release()

		loc := mustContract(contracts.Local("app.declared-local", contracts.LocalDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			Members: []contracts.LocalEntry{contracts.Mem("shown", contracts.WhileFollowed(contracts.Int()))},
		}))
		h, _ := loaded(t, func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(loc, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"shown": Expose(state.NewConstant(float64(3)))},
				}, nil
			}, ServeOptions{})
		}, loadedOptions{})
		defer closeHosts(t, h)
		ref, err := h.Hold(background, loc, jsonObject(), GetOptions{Follow: []string{"shown"}})
		must(t, err)
		waitLive(t, ref)
		if v := memberValue(t, ref, "shown"); v != float64(3) {
			t.Fatalf("shown = %v, want 3", v)
		}
		ref.Release()
	})

	t.Run("refuses a name that is no followed member at once, holding nothing", func(t *testing.T) {
		client, gate := newWorld(t)
		if _, err := client.Hold(background, panel, jsonObject(), GetOptions{Follow: []string{"label"}}); !hasCode(err, data.CodeInvalid) {
			t.Fatalf("Hold(label) err = %v, want invalid/member", err)
		}
		if _, err := client.Get(background, panel, jsonObject(), GetOptions{Follow: []string{"missing"}}); !hasCode(err, data.CodeInvalid) {
			t.Fatalf("Get(missing) err = %v, want invalid/member", err)
		}
		if got := gate.sentOf("hold"); len(got) != 0 {
			t.Fatalf("sent holds = %v, want none", got)
		}
	})

	t.Run("is the reference's for its life: its watches closing let go of nothing, its release of everything", func(t *testing.T) {
		client, gate := newWorld(t)
		ref, err := client.Get(background, panel, jsonObject(), GetOptions{Follow: []string{"rows"}})
		must(t, err)
		w, err := ref.Member("rows").Watch(background)
		must(t, err)
		_, err = w.Stop()
		must(t, err)
		if v := memberValue(t, ref, "rows"); v != float64(7) {
			t.Fatalf("rows after watch stop = %v, want 7", v)
		}
		if got := gate.sentOf("follow"); len(got) != 0 {
			t.Fatalf("sent follow = %v, want empty", got)
		}
		ref.Release()
	})

	t.Run("a member not granted counts as its first outcome, beside a granted one that has its value", func(t *testing.T) {
		gated := mustContract(contracts.Remote("app.declared-gated", contracts.RemoteDeclaration{
			Version:     1,
			Params:      contracts.Params{},
			HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
			Admission:   new(contracts.Obj()),
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("pub", contracts.WhileFollowed(contracts.Int())),
				contracts.StateEntry("secret", contracts.WhileFollowed(contracts.Int())),
			},
			Ticks: []contracts.TickEntry{
				contracts.Tick("vip", contracts.TickDeclaration{Gives: []string{"secret"}}),
			},
		}))
		serverAddr := Server.Address(nil)
		serverErrs, clientErrs := &hostErrors{}, &hostErrors{}
		server := newHost(t, HostOptions{Address: &serverAddr, Principal: serverPrincipal(), OnError: serverErrs.push})
		mustLoad(t)(server.Load([]HostFacet{{
			Name: "@test/gated",
			Facet: DefineFacet(func(h FacetHost, _ FacetSelf) error {
				return h.Serve(gated,
					func(*delta.JsonObject, data.Principal, AdmittedValue, Self) (contracts.MembersImplementation, error) {
						return contracts.MembersImplementation{
							State: map[string]chord.Watchable[delta.JsonValue]{
								"pub": Expose(state.NewConstant(float64(9))),
							},
							StateBuild: map[string]contracts.StateBuilder{
								"secret": func() chord.Watchable[delta.JsonValue] { return Expose(state.NewConstant(float64(42))) },
							},
						}, nil
					}, ServeOptions{
						Admit: func(*delta.JsonObject, data.Principal, AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
							return Expose(state.NewConstant(Allow(jsonObject()))), nil
						},
					})
			}),
		}}, background))
		client := newHost(t, HostOptions{Principal: guestPrincipal("g1"), OnError: clientErrs.push})
		mustLoad(t)(client.Load(nil, background))
		defer closeHosts(t, client, server)
		toClient, toServer := link.MemoryLinkPair()
		must(t, server.Accept(toClient, LinkOptions{Principal: guestPrincipal("g1")}, background))
		must(t, client.Connect(toServer, LinkOptions{Principal: serverPrincipal()}, background))
		ref, err := client.Get(background, gated, jsonObject(), GetOptions{FollowAll: true})
		must(t, err)
		if v := memberValue(t, ref, "pub"); v != float64(9) {
			t.Fatalf("pub = %v, want 9", v)
		}
		if _, err := ref.Member("secret").Value(); !hasCode(err, data.CodeForbidden) {
			t.Fatalf("secret err = %v, want forbidden", err)
		}
		ref.Release()
	})

	t.Run("mutating the caller's follow slice after Hold does not affect hydration", func(t *testing.T) {
		client, _ := newWorld(t)
		follow := []string{"rows"}
		ref, err := client.Hold(background, panel, jsonObject(), GetOptions{Follow: follow})
		must(t, err)
		follow[0] = "label"
		waitLive(t, ref)
		if v := memberValue(t, ref, "rows"); v != float64(7) {
			t.Fatalf("rows = %v, want 7", v)
		}
		ref.Release()
	})

	t.Run("a state read after hydration computes no declared member, as with a later lease", func(t *testing.T) {
		var computes atomic.Int32
		loc := mustContract(contracts.Local("app.declared-compute", contracts.LocalDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			Members: []contracts.LocalEntry{contracts.Mem("computed", contracts.WhileFollowed(contracts.Int()))},
		}))
		h, _ := loaded(t, func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(loc, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				d := self.Derive(nil, func([]any) (delta.JsonValue, error) {
					computes.Add(1)
					return float64(11), nil
				})
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{"computed": d},
				}, nil
			}, ServeOptions{})
		}, loadedOptions{})
		defer closeHosts(t, h)
		ref, err := h.Get(background, loc, jsonObject(), GetOptions{Follow: []string{"computed"}})
		must(t, err)
		afterHydration := computes.Load()
		for range 5 {
			if kind := refStateKind(ref); kind != RefStateLive {
				t.Fatalf("state = %v, want live", kind)
			}
		}
		if computes.Load() != afterHydration {
			t.Fatalf("computes grew on state reads: before=%d after=%d", afterHydration, computes.Load())
		}
		ref.Release()
	})

	t.Run("a released reference held with a follow set is collected while another holder keeps the object (GC)", func(t *testing.T) {
		client, _ := newWorld(t)
		keeper, err := client.Get(background, panel, jsonObject(), GetOptions{})
		must(t, err)
		weakRef := func() weak.Pointer[Reference] {
			ref, err := client.Get(background, panel, jsonObject(), GetOptions{Follow: []string{"rows"}})
			must(t, err)
			w := weak.Make(ref)
			ref.Release()
			return w
		}()
		nexttest.ExpectCollected(t, weakRef)
		keeper.Release()
	})

	t.Run("a kept released reference held with a declared follow set keeps no closed host (GC)", func(t *testing.T) {
		var kept *Reference
		weakHost := func() weak.Pointer[chordHost] {
			loc := mustContract(contracts.Local("app.declared-gc-host", contracts.LocalDeclaration{
				Version: 1,
				Params:  contracts.Params{},
				Members: []contracts.LocalEntry{contracts.Mem("rows", contracts.WhileFollowed(contracts.Int()))},
			}))
			h, err := CreateHost(HostOptions{OnError: func(HostError) {}})
			must(t, err)
			mustLoad(t)(h.Load([]HostFacet{{
				Name: "@test/gchost",
				Facet: DefineFacet(func(fh FacetHost, _ FacetSelf) error {
					return fh.Serve(loc, func(*delta.JsonObject, Self) (contracts.MembersImplementation, error) {
						return contracts.MembersImplementation{
							State: map[string]chord.Watchable[delta.JsonValue]{"rows": Expose(state.NewConstant(float64(1)))},
						}, nil
					}, ServeOptions{})
				}),
			}}, background))
			ref, err := h.Get(background, loc, jsonObject(), GetOptions{Follow: []string{"rows"}})
			must(t, err)
			ref.Release()
			kept = ref
			must(t, h.Close(background))
			return weak.Make(h.(*chordHost))
		}()
		nexttest.ExpectCollected(t, weakHost)
		runtime.KeepAlive(kept)
	})
}

func TestFollowMembersLeaseERNDL1476(t *testing.T) {
	t.Parallel()
	board := mustContract(contracts.Remote("app.lease-board", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("a", contracts.WhileFollowed(contracts.Int())),
			contracts.StateEntry("b", contracts.WhileFollowed(contracts.Int())),
			contracts.StateEntry("plain", contracts.Str()),
		},
	}))

	newLinked := func(t *testing.T) (Host, Host, *erndl1476GateLink) {
		t.Helper()
		serverAddr := Server.Address(nil)
		serverErrs, clientErrs := &hostErrors{}, &hostErrors{}
		server := newHost(t, HostOptions{Address: &serverAddr, Principal: serverPrincipal(), OnError: serverErrs.push})
		mustLoad(t)(server.Load([]HostFacet{{
			Name: "@test/lease",
			Facet: DefineFacet(func(h FacetHost, _ FacetSelf) error {
				return h.Serve(board, func(*delta.JsonObject, data.Principal, Self) (contracts.MembersImplementation, error) {
					return contracts.MembersImplementation{
						State: map[string]chord.Watchable[delta.JsonValue]{
							"a":     Expose(state.NewConstant(float64(1))),
							"b":     Expose(state.NewConstant(float64(2))),
							"plain": Expose(state.NewConstant("ok")),
						},
					}, nil
				}, ServeOptions{})
			}),
		}}, background))
		client := newHost(t, HostOptions{Principal: ownerPrincipal(), OnError: clientErrs.push})
		mustLoad(t)(client.Load(nil, background))
		toClient, toServer := link.MemoryLinkPair()
		codec := link.BinaryCodec
		gate := &erndl1476GateLink{Link: toServer, codec: codec}
		must(t, server.Accept(toClient, LinkOptions{Principal: ownerPrincipal(), Codec: codec}, background))
		must(t, client.Connect(gate, LinkOptions{Principal: serverPrincipal(), Codec: codec}, background))
		t.Cleanup(func() { closeHosts(t, client, server) })
		return server, client, gate
	}

	t.Run("follows the named members until the lease ends, the others not", func(t *testing.T) {
		_, client, _ := newLinked(t)
		ref, err := client.Get(background, board, jsonObject(), GetOptions{})
		must(t, err)
		lease, err := FollowMembers(ref, []string{"a"})
		must(t, err)
		rhWaitFor(t, func() bool { v, err := ref.Member("a").Value(); return err == nil && v == float64(1) })
		if _, err := ref.Member("b").Value(); !hasCode(err, data.CodeNotReady) {
			t.Fatalf("b err = %v, want not_ready", err)
		}
		lease()
		lease() // idempotent
		if _, err := ref.Member("a").Value(); !hasCode(err, data.CodeNotReady) {
			t.Fatalf("a after lease end err = %v, want not_ready", err)
		}
		ref.Release()
	})

	t.Run("FollowAllMembers follows every followed member of the contract", func(t *testing.T) {
		_, client, _ := newLinked(t)
		ref, err := client.Get(background, board, jsonObject(), GetOptions{})
		must(t, err)
		lease, err := FollowAllMembers(ref)
		must(t, err)
		rhWaitFor(t, func() bool {
			va, ea := ref.Member("a").Value()
			vb, eb := ref.Member("b").Value()
			return ea == nil && eb == nil && va == float64(1) && vb == float64(2)
		})
		lease()
		ref.Release()
	})

	t.Run("two leases of one member: the member stays followed until the last ends", func(t *testing.T) {
		_, client, _ := newLinked(t)
		ref, err := client.Get(background, board, jsonObject(), GetOptions{})
		must(t, err)
		first, err := FollowMembers(ref, []string{"a"})
		must(t, err)
		second, err := FollowMembers(ref, []string{"a"})
		must(t, err)
		rhWaitFor(t, func() bool { v, err := ref.Member("a").Value(); return err == nil && v == float64(1) })
		first()
		if v := memberValue(t, ref, "a"); v != float64(1) {
			t.Fatalf("a after first lease end = %v, want 1", v)
		}
		second()
		if _, err := ref.Member("a").Value(); !hasCode(err, data.CodeNotReady) {
			t.Fatalf("a after second lease end err = %v, want not_ready", err)
		}
		ref.Release()
	})

	t.Run("over a link: the lease outlives the watches; a watch opened again starts at the value, no message", func(t *testing.T) {
		_, client, gate := newLinked(t)
		ref, err := client.Get(background, board, jsonObject(), GetOptions{})
		must(t, err)
		lease, err := FollowMembers(ref, []string{"a"})
		must(t, err)
		rhWaitFor(t, func() bool { v, err := ref.Member("a").Value(); return err == nil && v == float64(1) })
		w1, err := ref.Member("a").Watch(background)
		must(t, err)
		_, err = w1.Stop()
		must(t, err)
		before := len(gate.sentOf("follow"))
		w2, err := ref.Member("a").Watch(background)
		must(t, err)
		if w2.Value() != float64(1) {
			t.Fatalf("w2.Value() = %v, want 1", w2.Value())
		}
		if len(gate.sentOf("follow")) != before {
			t.Fatalf("sent extra follow messages")
		}
		_, err = w2.Stop()
		must(t, err)
		lease()
		ref.Release()
	})

	t.Run("refuses a name that is no followed member, and a released reference", func(t *testing.T) {
		_, client, _ := newLinked(t)
		ref, err := client.Get(background, board, jsonObject(), GetOptions{})
		must(t, err)
		if _, err := FollowMembers(ref, []string{"plain"}); !hasCode(err, data.CodeInvalid) {
			t.Fatalf("FollowMembers(plain) err = %v, want invalid/member", err)
		}
		ref.Release()
		if _, err := FollowMembers(ref, []string{"a"}); !hasCode(err, data.CodeReleased) {
			t.Fatalf("FollowMembers(released) err = %v, want released", err)
		}
	})

	t.Run("a lease kept after its reference's release holds no reference alive; its call then is harmless (GC)", func(t *testing.T) {
		_, client, _ := newLinked(t)
		var lease func()
		weakRef := func() weak.Pointer[Reference] {
			ref, err := client.Get(background, board, jsonObject(), GetOptions{})
			must(t, err)
			var lerr error
			lease, lerr = FollowMembers(ref, []string{"a"})
			must(t, lerr)
			w := weak.Make(ref)
			ref.Release()
			return w
		}()
		nexttest.ExpectCollected(t, weakRef)
		lease()
	})
}
