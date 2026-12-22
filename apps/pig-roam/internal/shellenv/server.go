package shellenv

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ServerFacet returns the default host.Facet for shell-env using SystemShellSetup and SystemWatchDeps.
// Upstream: apps/p4/plugins/shell-env/server.ts:22-24.
func ServerFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return ServeShellEnv(h, SystemShellSetup, func() WatchDeps {
			return SystemWatchDeps(SystemShellSetup())
		})
	})
}

// ComposeFollowers composes ShellVariableFollowers keeping the first contribution per follower name.
// Upstream: apps/p4/plugins/shell-env/server.ts:31-34.
func ComposeFollowers(
	table registries.RegistryTable[[]ShellVariableFollower],
	ctx registries.ComposeContext,
) (*OrderedMap[string, TableItem[ShellVariableFollower]], error) {
	byName := NewOrderedMap[string, TableItem[ShellVariableFollower]]()
	for _, contrib := range table {
		for _, one := range contrib.Value {
			if taken, exists := byName.Get(one.Follower); exists {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice", one.Follower),
						Plugins: []string{taken.Plugin, contrib.Plugin},
					})
				}
				continue
			}
			byName.set(one.Follower, TableItem[ShellVariableFollower]{Value: one, Plugin: contrib.Plugin})
		}
	}
	return byName, nil
}

// ServeShellEnv serves ShellVariableFollowers and ShellEnv (untraced) on h.
// Upstream: apps/p4/plugins/shell-env/server.ts:30-121.
func ServeShellEnv(
	h host.FacetHost,
	setup func() ShellSetup,
	deps func() WatchDeps,
) error {
	if err := h.Serve(
		base.EraseRegistry(ShellVariableFollowers),
		registries.RegistryProvider[[]ShellVariableFollower, *OrderedMap[string, TableItem[ShellVariableFollower]]]{
			Compose: ComposeFollowers,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	return h.Serve(
		ShellEnv,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			registry := self.Registry(base.EraseRegistry(ShellVariableFollowers))

			var mu sync.Mutex
			followers := make(map[string]map[string]struct{})
			known := make(map[string]*string)
			var watch *EnvWatch
			var report func(line string)
			ended := false
			stopped := false

			liveReady := make(chan struct{})
			closedCh := make(chan struct{})
			var liveReadyOnce sync.Once
			var closedChOnce sync.Once
			openCtx, openCancel := context.WithCancel(context.Background())

			var notifyWg sync.WaitGroup

			waitLive := func() (context.Context, bool) {
				select {
				case <-closedCh:
					return nil, false
				case <-liveReady:
					return openCtx, true
				}
			}

			tell := func(follower, about string, what func(ShellVariableFollower, context.Context) error) {
				notifyWg.Add(1)
				go func() {
					defer notifyWg.Done()
					ctx, ok := waitLive()
					if !ok {
						return
					}
					mu.Lock()
					isEnded := ended
					mu.Unlock()
					if isEnded {
						return
					}
					regVal, _ := registry.Value().(*OrderedMap[string, TableItem[ShellVariableFollower]])
					if regVal == nil {
						return
					}
					item, exists := regVal.Get(follower)
					if !exists {
						return
					}
					if err := what(item.Value, ctx); err != nil {
						// Nothing of the error: it may hold what the follower did with the value.
						mu.Lock()
						log := report
						mu.Unlock()
						if log != nil {
							log(fmt.Sprintf("shell-env: %s did not take %s: its follower failed", follower, about))
						}
					}
				}()
			}

			tellValue := func(follower, name string, val *string) {
				var valCopy *string
				if val != nil {
					v := *val
					valCopy = &v
				}
				tell(follower, name+"'s change", func(entry ShellVariableFollower, ctx context.Context) error {
					if entry.Changed == nil {
						return nil
					}
					return entry.Changed(ctx, name, valCopy)
				})
			}

			tellNotFollowed := func(follower string, names []string) {
				copied := append([]string(nil), names...)
				tell(follower, "that its variables are not followed", func(entry ShellVariableFollower, ctx context.Context) error {
					if entry.NotFollowed == nil {
						return nil
					}
					return entry.NotFollowed(ctx, copied)
				})
			}

			self.Open(
				func(ctx context.Context) (any, error) {
					return nil, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					mu.Lock()
					ended = true
					w := watch
					watch = nil
					mu.Unlock()
					closedChOnce.Do(func() { close(closedCh) })
					openCancel()
					if w != nil {
						w.Close()
					}
					notifyWg.Wait()
					return nil
				},
			)

			self.OnLive(func(_ host.Ctx) *host.Handled {
				liveReadyOnce.Do(func() { close(liveReady) })
				return nil
			})

			refollow := func() {
				mu.Lock()
				if ended || stopped {
					mu.Unlock()
					return
				}
				allNames := make(map[string]struct{})
				for _, fset := range followers {
					for name := range fset {
						allNames[name] = struct{}{}
					}
				}
				for name := range known {
					if _, keep := allNames[name]; !keep {
						delete(known, name)
					}
				}
				if len(allNames) == 0 {
					w := watch
					watch = nil
					mu.Unlock()
					if w != nil {
						w.Close()
					}
					return
				}
				if watch == nil {
					// Handlers take mu, so they see started set. A watch already replaced or closed tells nothing.
					var started *EnvWatch
					watchDeps := deps()
					report = watchDeps.Log
					started = NewEnvWatch(context.Background(), watchDeps, WatchHandlers{
						Changed: func(name string, value *string) {
							mu.Lock()
							if ended || watch != started {
								mu.Unlock()
								return
							}
							known[name] = value
							var targets []string
							for follower, followed := range followers {
								if _, ok := followed[name]; ok {
									targets = append(targets, follower)
								}
							}
							mu.Unlock()
							sort.Strings(targets)
							for _, follower := range targets {
								tellValue(follower, name, value)
							}
						},
						Stopped: func(_ StopReason) {
							mu.Lock()
							if ended || watch != started {
								mu.Unlock()
								return
							}
							stopped = true
							watch = nil
							snapshot := make(map[string][]string, len(followers))
							for follower, followed := range followers {
								list := make([]string, 0, len(followed))
								for n := range followed {
									list = append(list, n)
								}
								sort.Strings(list)
								snapshot[follower] = list
							}
							mu.Unlock()
							for follower, list := range snapshot {
								tellNotFollowed(follower, list)
							}
						},
					})
					watch = started
				}
				w := watch
				mu.Unlock()
				w.Follow(allNames)
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"read": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rawNames, _ := obj.Value("names").([]any)
						wanted := make(map[string]struct{}, len(rawNames))
						for _, rn := range rawNames {
							if s, ok := rn.(string); ok {
								wanted[s] = struct{}{}
							}
						}
						vals, err := ShellValues(ctx, wanted, setup())
						if err != nil {
							return nil, err
						}
						out := delta.NewJsonObject(len(vals))
						keys := make([]string, 0, len(vals))
						for k := range vals {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							out.Set(k, vals[k])
						}
						return out, nil
					},
					"follow": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						follower, _ := obj.Value("follower").(string)
						rawNames, _ := obj.Value("names").([]any)

						now := make(map[string]struct{}, len(rawNames))
						var orderedNow []string
						for _, rn := range rawNames {
							if s, ok := rn.(string); ok {
								if _, dup := now[s]; !dup {
									now[s] = struct{}{}
									orderedNow = append(orderedNow, s)
								}
							}
						}

						mu.Lock()
						before := followers[follower]
						if len(now) == 0 {
							delete(followers, follower)
						} else {
							followers[follower] = now
						}
						var immediate [][2]any
						for _, name := range orderedNow {
							if before != nil {
								if _, hadBefore := before[name]; hadBefore {
									continue
								}
							}
							if val, isKnown := known[name]; isKnown {
								immediate = append(immediate, [2]any{name, val})
							}
						}
						isStopped := stopped && len(orderedNow) > 0
						mu.Unlock()

						for _, item := range immediate {
							name := item[0].(string)
							val, _ := item[1].(*string)
							tellValue(follower, name, val)
						}
						if isStopped {
							tellNotFollowed(follower, orderedNow)
						}
						refollow()
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}
