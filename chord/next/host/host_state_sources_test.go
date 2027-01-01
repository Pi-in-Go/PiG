package host

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// pi: packages/chord/src/state/derive.ts
// Mirrors cases of packages/chord/test/state/native-source.test.ts and derive.test.ts that run on a host.

// Mirrors "native sources as derive sources › `ref.state` is a derive source: a state member can show a dependency's reachability".
func TestNativeSourcesAsDeriveSourcesRefStateIsADeriveSourceAStateMemberCanShowADependencysReachability(t *testing.T) {
	t.Parallel()
	flaky := mustContract(contracts.Local("app.flaky", contracts.LocalDeclaration{Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())}, Members: []contracts.LocalEntry{}}))
	watcher := exLocal("app.watcher", contracts.Params{}, contracts.Mem("flaky", contracts.Str()))
	var flakySelf Self
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(flaky, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			flakySelf = self
			return exImpl(nil, nil), nil
		}, ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(watcher, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			dependency := self.Get(flaky, jsonObject("id", 1.0))
			return exImpl(map[string]chord.Watchable[delta.JsonValue]{
				"flaky": self.Derive([]any{dependency.State()}, func(values []any) (delta.JsonValue, error) {
					return string(values[0].(*RefState).Kind), nil
				}),
			}, nil), nil
		}, ServeOptions{})
	}, loadedOptions{})
	ref := mustGet(t, host, watcher, jsonObject())
	var mu sync.Mutex
	var kinds []string
	watch, err := ref.Member("flaky").Watch(background)
	must(t, err)
	watch.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
		if call.Kind == chord.WatchCallValue {
			mu.Lock()
			kinds = append(kinds, call.Value.(string))
			mu.Unlock()
		}
		return nil
	})
	if got, _ := ref.Member("flaky").Value(); got != "live" {
		t.Fatalf("flaky = %v, want live", got)
	}
	failLive(flakySelf, data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "down"}, nil))
	if got, _ := ref.Member("flaky").Value(); got != "failed" {
		t.Fatalf("flaky = %v, want failed", got)
	}
	deliveredOn(host)
	mu.Lock()
	got := append([]string(nil), kinds...)
	mu.Unlock()
	if want := []string{"failed"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}
	must(t, host.Close(background))
}

// Mirrors "GC of handed-out errors › a failure call's fresh error kept by its listener keeps nothing of its host once the host closes".
func TestGCOfHandedOutErrorsAFailureCallsFreshErrorKeptByItsListenerKeepsNothingOfItsHostOnceTheHostCloses(t *testing.T) {
	t.Parallel()
	num, err := documents.DefineDocument("app.num", documents.DocumentOptions{
		Schema:  contracts.Obj(contracts.Prop("n", contracts.Int())),
		Version: 1,
		Initial: func() *delta.JsonObject { return jsonObject("n", 0.0) },
	})
	must(t, err)
	fresh := exLocal("app.fresh", contracts.Params{},
		contracts.Mem("t", contracts.Int()), contracts.Mem("set", contracts.NewMethod(contracts.Int())))
	var (
		attemptRef weak.Pointer[attempt]
		hostRef    weak.Pointer[chordHost]
		kept       []error
		mu         sync.Mutex
	)
	func() {
		host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
			return h.Serve(fresh, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				attemptRef = weak.Make(self.(*attempt))
				document := stateOf(self, num)
				member := self.Derive([]any{document.Member()}, func(values []any) (delta.JsonValue, error) {
					// A fresh error each time.
					if values[0].(*delta.JsonObject).Value("n") == 1.0 {
						return nil, errors.New("fresh")
					}
					return values[0].(*delta.JsonObject).Value("n"), nil
				})
				return exImpl(map[string]chord.Watchable[delta.JsonValue]{"t": member}, map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							draft, err := tx.Draft(document.s)
							if err != nil {
								return nil, err
							}
							return nil, draft.Set("n", args)
						}, ctx)
						return nil, err
					},
				}), nil
			}, ServeOptions{})
		}, loadedOptions{})
		ref := mustGet(t, host, fresh, jsonObject())
		watch, err := ref.Member("t").Watch(background)
		must(t, err)
		watch.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Kind == chord.WatchCallFailed {
				mu.Lock()
				kept = append(kept, call.Error)
				mu.Unlock()
			}
			return nil
		})
		exCall(t, ref, "set", 1.0)
		deliveredOn(host)
		must(t, host.Close(background))
		hostRef = weak.Make(host.(*chordHost))
	}()
	mu.Lock()
	count := len(kept)
	mu.Unlock()
	if count != 1 {
		t.Fatalf("kept errors = %d, want 1", count)
	}
	expectCollected(t, attemptRef)
	expectCollected(t, hostRef)
}

var nsCount = rvRegistryOf("app.count", 1)

// Hold the external context's asynchronous cleanup until the host has drained the end notification.
type heldAbort struct {
	*scopeCounting
	resume chan struct{}
}

func (c *heldAbort) AfterFunc(f func()) func() bool {
	return c.scopeCounting.AfterFunc(func() {
		<-c.resume
		f()
	})
}

func nsServeCountProvider(h FacetHost, _ FacetSelf) error {
	return h.Serve(nsCount, registries.RegistryProvider[any, any]{
		Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
			sum := 0.0
			for _, entry := range table {
				sum += entry.Value.(float64)
			}
			if sum < 0 {
				return nil, fmt.Errorf("negative: %g", sum)
			}
			return sum, nil
		},
	}, ServeOptions{})
}

func nsServeSetter(h FacetHost, _ FacetSelf) error {
	return h.Serve(rvSetterType, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
		value := self.Writable(1.0)
		self.(StoreSelf).Contribute(nsCount, value)
		return rvSetterImpl(value), nil
	}, ServeOptions{})
}

type nsSeen struct {
	mu    sync.Mutex
	items []any
}

func (s *nsSeen) call(call chord.NativeWatchCall[any]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if call.Kind == chord.WatchCallValue {
		s.items = append(s.items, call.Value)
	} else {
		s.items = append(s.items, "failed: "+call.Error.Error())
	}
}

func (s *nsSeen) end(end chord.WatchEnd) {
	s.mu.Lock()
	s.items = append(s.items, string(end.Kind))
	s.mu.Unlock()
}

func (s *nsSeen) snapshot() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any(nil), s.items...)
}

type nsObserver struct {
	seen  *nsSeen
	onEnd func()
}

func (o *nsObserver) Advance(call chord.NativeWatchCall[any], _ context.Context) {
	if o.seen != nil {
		o.seen.call(call)
	}
}

func (o *nsObserver) End(end chord.WatchEnd) {
	if o.seen != nil {
		o.seen.end(end)
	}
	if o.onEnd != nil {
		o.onEnd()
	}
}

// Mirrors "native sources as derive sources › a derive reads JSON and native sources alike, marked when a native one changes".
func TestNativeSourcesAsDeriveSourcesMixedJSONAndNative(t *testing.T) {
	t.Parallel()
	mixed := exLocal("app.mixed", contracts.Params{}, contracts.Mem("label", contracts.Str()), contracts.Mem("name", contracts.NewMethod(contracts.Str())))
	host, _ := loaded(t, func(h FacetHost, self FacetSelf) error {
		must(t, nsServeCountProvider(h, self))
		must(t, nsServeSetter(h, self))
		return h.Serve(mixed, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			name := self.Writable("a")
			return exImpl(map[string]chord.Watchable[delta.JsonValue]{
				"label": self.Derive([]any{name, self.Registry(nsCount)}, func(v []any) (delta.JsonValue, error) {
					return fmt.Sprintf("%s:%g", v[0].(string), v[1].(float64)), nil
				}),
			}, map[string]contracts.MethodFunction{
				"name": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
					return nil, name.Set(args.(string))
				},
			}), nil
		}, ServeOptions{})
	}, loadedOptions{})
	ref := mustGet(t, host, mixed, jsonObject())
	exCall(t, mustGet(t, host, rvSetterType, jsonObject()), "set", 2.0)
	if got, _ := ref.Member("label").Value(); got != "a:2" {
		t.Fatalf("label = %v, want a:2", got)
	}
	exCall(t, ref, "name", "b")
	if got, _ := ref.Member("label").Value(); got != "b:2" {
		t.Fatalf("label = %v, want b:2", got)
	}
	must(t, host.Close(background))
}

func TestNativeSourceRejectedAsJSONState(t *testing.T) {
	bad := exLocal("app.bad", contracts.Params{}, contracts.Mem("n", contracts.Int()))
	h, _ := loaded(t, func(f FacetHost, _ FacetSelf) error {
		return f.Serve(bad, func(_ *delta.JsonObject, _ Self) (contracts.MembersImplementation, error) {
			// A native source cannot satisfy the JSON interface in Go. Supply a watchable without the JSON source protocol.
			return exImpl(map[string]chord.Watchable[delta.JsonValue]{"n": labelOnly{}}, nil), nil
		}, ServeOptions{})
	}, loadedOptions{})
	defer func() { must(t, h.Close(background)) }()
	_, err := h.Get(background, bad, jsonObject(), GetOptions{})
	wantChordError(t, err, data.CodeUnavailable, "", "app.bad: n: a state member is a JSON watchable")
}

// Mirrors "watching a native source that fails".
func TestWatchingANativeSourceThatFails(t *testing.T) {
	t.Parallel()
	t.Run("watch taken while failed opens at last good value and gets failure first", func(t *testing.T) {
		t.Parallel()
		host, _ := loaded(t, func(h FacetHost, self FacetSelf) error {
			must(t, nsServeCountProvider(h, self))
			return nsServeSetter(h, self)
		}, loadedOptions{})
		count, err := host.Registry(background, nsCount, GetOptions{})
		must(t, err)
		exCall(t, mustGet(t, host, rvSetterType, jsonObject()), "set", -1.0)
		watch, err := count.Watch(background)
		must(t, err)
		if watch.Value() != 1.0 {
			t.Fatalf("watch.Value() = %v, want 1", watch.Value())
		}
		got := &nsSeen{}
		watch.Start(func(_ context.Context, call chord.NativeWatchCall[any]) error { got.call(call); return nil })
		deliveredOn(host)
		if want := []any{"failed: negative: -1"}; !reflect.DeepEqual(got.snapshot(), want) {
			t.Fatalf("calls = %v, want %v", got.snapshot(), want)
		}
		must(t, host.Close(background))
	})

	t.Run("on routine started while source is failed waits for next good value", func(t *testing.T) {
		t.Parallel()
		followerType := mustContract(contracts.Local("app.follower", contracts.LocalDeclaration{
			Version: 1, Params: contracts.Params{contracts.Prop("id", contracts.Int())}, Members: []contracts.LocalEntry{},
		}))
		var mu sync.Mutex
		var seen []any
		host, _ := loaded(t, func(h FacetHost, self FacetSelf) error {
			must(t, nsServeCountProvider(h, self))
			must(t, nsServeSetter(h, self))
			return h.Serve(followerType, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				self.OnNative(self.Registry(nsCount), func(call chord.NativeWatchCall[any], _ Ctx) *Handled {
					mu.Lock()
					seen = append(seen, call.Value)
					mu.Unlock()
					return nil
				})
				return exImpl(nil, nil), nil
			}, ServeOptions{})
		}, loadedOptions{})
		setters := mustGet(t, host, rvSetterType, jsonObject())
		exCall(t, setters, "set", -1.0)
		count, err := host.Registry(background, nsCount, GetOptions{})
		must(t, err)
		host.(*chordHost).enter(func() { _, _ = rvRead(count) })
		follower := mustGet(t, host, followerType, jsonObject("id", 1.0))
		turn(host)
		mu.Lock()
		if len(seen) != 0 {
			t.Fatalf("seen while failed = %v, want empty", seen)
		}
		mu.Unlock()
		exCall(t, setters, "set", 4.0)
		deliveredOn(host)
		mu.Lock()
		got := append([]any(nil), seen...)
		mu.Unlock()
		if want := []any{4.0}; !reflect.DeepEqual(got, want) {
			t.Fatalf("seen = %v, want %v", got, want)
		}
		follower.Release()
		must(t, host.Close(background))
	})
}

// Mirrors "a native source that loses its value".
func TestNativeSourceLosingItsValue(t *testing.T) {
	t.Parallel()
	provider := rvPlugin("@test/count", nsServeCountProvider)
	setter := rvPlugin("@test/setter", nsServeSetter)
	other := rvPlugin("@test/other", func(FacetHost, FacetSelf) error { return nil })
	counting, without, withOther := []HostFacet{provider, setter}, []HostFacet{setter}, []HostFacet{setter, other}
	reload := func(t *testing.T, host Host, facets []HostFacet) {
		t.Helper()
		_, err := host.Reload(facets, background, ReloadOptions{})
		must(t, err)
	}

	t.Run("gives watches and observers one failed call and recovers with same value", func(t *testing.T) {
		t.Parallel()
		host, _ := rvPlugins(t, HostOptions{}, counting...)
		count, err := host.Registry(background, nsCount, GetOptions{})
		must(t, err)
		watched, observed := &nsSeen{}, &nsSeen{}
		watch, err := count.Watch(background)
		must(t, err)
		watch.Start(func(_ context.Context, call chord.NativeWatchCall[any]) error { watched.call(call); return nil })
		_, err = count.Observe(&nsObserver{seen: observed}, background)
		must(t, err)
		for _, next := range [][]HostFacet{without, withOther, counting} {
			reload(t, host, next)
			deliveredOn(host)
		}
		want := []any{"failed: registry app.count: no plugin serves it here", 1.0}
		if !reflect.DeepEqual(watched.snapshot(), want) || !reflect.DeepEqual(observed.snapshot(), want) || watch.Value() != 1.0 {
			t.Fatalf("watched=%v observed=%v value=%v, want %v and 1", watched.snapshot(), observed.snapshot(), watch.Value(), want)
		}
		must(t, host.Close(background))
	})

	t.Run("tells loss once more after a failure that kept a last good value", func(t *testing.T) {
		t.Parallel()
		host, _ := rvPlugins(t, HostOptions{}, counting...)
		count, err := host.Registry(background, nsCount, GetOptions{})
		must(t, err)
		observed := &nsSeen{}
		_, err = count.Observe(&nsObserver{seen: observed}, background)
		must(t, err)
		exCall(t, mustGet(t, host, rvSetterType, jsonObject()), "set", -1.0)
		var val any
		host.(*chordHost).enter(func() { val, _ = rvRead(count) })
		if val != 1.0 {
			t.Fatalf("count.Value() = %v, want 1", val)
		}
		reload(t, host, without)
		reload(t, host, withOther)
		want := []any{"failed: negative: -1", "failed: registry app.count: no plugin serves it here"}
		if !reflect.DeepEqual(observed.snapshot(), want) {
			t.Fatalf("observed = %v, want %v", observed.snapshot(), want)
		}
		must(t, host.Close(background))
	})

	t.Run("tells a follower that never had a value no failure and delivers first value", func(t *testing.T) {
		t.Parallel()
		host, _ := rvPlugins(t, HostOptions{}, without...)
		observed := &nsSeen{}
		host.(*chordHost).enter(func() {
			host.(*chordHost).registryRecord(nsCount.Name).Value(nsCount.Version).Subscribe(&nsObserver{seen: observed})
		})
		reload(t, host, withOther)
		if got := observed.snapshot(); len(got) != 0 {
			t.Fatalf("observed = %v, want empty", got)
		}
		reload(t, host, counting)
		if want := []any{1.0}; !reflect.DeepEqual(observed.snapshot(), want) {
			t.Fatalf("observed = %v, want %v", observed.snapshot(), want)
		}
		must(t, host.Close(background))
	})

	t.Run("notifies a value-free follower after batches until stopped", func(t *testing.T) {
		t.Parallel()
		host, _ := rvPlugins(t, HostOptions{}, without...)
		var count *registries.RegistryValueSource
		var notified atomic.Int32
		var stop func()
		host.(*chordHost).enter(func() {
			count = host.(*chordHost).registryRecord(nsCount.Name).Value(nsCount.Version)
			stop = count.NotifyChanges(func() { notified.Add(1) }, background)
		})
		reload(t, host, counting)
		turn(host)
		var val any
		host.(*chordHost).enter(func() { val, _ = rvRead(count) })
		if notified.Load() != 1 || val != 1.0 {
			t.Fatalf("notified=%d val=%v, want 1 and 1", notified.Load(), val)
		}
		reload(t, host, without)
		turn(host)
		if notified.Load() != 2 {
			t.Fatalf("notified = %d, want 2", notified.Load())
		}
		stop()
		reload(t, host, counting)
		turn(host)
		if notified.Load() != 2 {
			t.Fatalf("notified after stop = %d, want 2", notified.Load())
		}
		must(t, host.Close(background))
	})

	t.Run("folds batches before notification runs into one call", func(t *testing.T) {
		t.Parallel()
		holder := mustContract(contracts.Local("app.holder", contracts.LocalDeclaration{Version: 1, Params: contracts.Params{}, Members: []contracts.LocalEntry{}}))
		var writable state.Writable[any]
		host, _ := rvPlugins(t, HostOptions{}, rvPlugin("@test/holder", func(h FacetHost, _ FacetSelf) error {
			return h.Serve(holder, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
				writable = self.Writable(1.0)
				return exImpl(nil, nil), nil
			}, ServeOptions{})
		}))
		mustGet(t, host, holder, jsonObject())
		source := writable.(*state.WritableSource[any])
		observed := &nsSeen{}
		_, err := source.Observe(&nsObserver{seen: observed}, background)
		must(t, err)
		var mu sync.Mutex
		var notified []any
		source.NotifyChanges(func() {
			mu.Lock()
			notified = append(notified, source.Value())
			mu.Unlock()
		}, background)
		host.(*chordHost).enter(func() {
			must(t, writable.Set(3.0))
			must(t, writable.Set(4.0))
		})
		turn(host)
		mu.Lock()
		gotNotified := append([]any(nil), notified...)
		mu.Unlock()
		if !reflect.DeepEqual(observed.snapshot(), []any{3.0, 4.0}) || !reflect.DeepEqual(gotNotified, []any{4.0}) {
			t.Fatalf("observed=%v notified=%v, want [3 4] and [4]", observed.snapshot(), gotNotified)
		}
		must(t, host.Close(background))
	})

	for _, lane := range []string{"ended", "ended, stop kept", "aborted"} {
		t.Run("keeps nothing "+lane, func(t *testing.T) {
			t.Parallel()
			type token struct {
				calls atomic.Int64
				_     [16]byte
			}
			ctx, cancel := newScopeCounting()
			defer cancel(context.Canceled)
			stop, tokenRef, hostRef := func() (func(), weak.Pointer[token], weak.Pointer[chordHost]) {
				host, _ := rvPlugins(t, HostOptions{}, counting...)
				count, err := host.Registry(background, nsCount, GetOptions{})
				must(t, err)
				tok := &token{}
				stop := count.NotifyChanges(func() { tok.calls.Add(1) }, ctx)
				if lane == "aborted" {
					cancel(context.Canceled)
				}
				must(t, host.Close(background))
				turn(host)
				var kept func()
				if lane == "ended, stop kept" {
					kept = stop
				}
				return kept, weak.Make(tok), weak.Make(host.(*chordHost))
			}()
			if ctx.count() != 0 {
				t.Fatal("abort listener retained after the host closed")
			}
			expectCollected(t, tokenRef)
			expectCollected(t, hostRef)
			if stop != nil {
				stop()
			}
		})
	}

	for _, lane := range []string{"abort", "stop", "neither"} {
		t.Run("cancels last notification at source end "+lane, func(t *testing.T) {
			t.Parallel()
			host, _ := rvPlugins(t, HostOptions{}, provider)
			count, err := host.Registry(background, nsCount, GetOptions{})
			must(t, err)
			var mu sync.Mutex
			var calls []string
			signal, cancel := newScopeCounting()
			ctx := &heldAbort{signal, make(chan struct{})}
			defer close(ctx.resume)
			stop := count.NotifyChanges(func() { mu.Lock(); calls = append(calls, "told"); mu.Unlock() }, ctx)
			_, err = count.Observe(&nsObserver{onEnd: func() {
				mu.Lock()
				calls = append(calls, "end")
				mu.Unlock()
				switch lane {
				case "abort":
					cancel(context.Canceled)
				case "stop":
					stop()
				}
			}}, background)
			must(t, err)
			must(t, host.Close(background))
			turn(host)
			mu.Lock()
			got := append([]string(nil), calls...)
			mu.Unlock()
			want := []string{"end"}
			if lane == "neither" {
				want = []string{"end", "told"}
			}
			if !reflect.DeepEqual(got, want) || signal.count() != 0 {
				t.Fatalf("calls = %v, listeners = %d; want %v and none", got, signal.count(), want)
			}
		})
	}
}
