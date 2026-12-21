package loginimport

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/shellenv"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

type envFollowBridge struct {
	mu          sync.Mutex
	ready       chan struct{}
	changed     func(ctx context.Context, variable string, value *string) error
	notFollowed func(ctx context.Context, variables []string) error
}

func newEnvFollowBridge() *envFollowBridge {
	return &envFollowBridge{ready: make(chan struct{})}
}

func (b *envFollowBridge) set(
	changed func(ctx context.Context, variable string, value *string) error,
	notFollowed func(ctx context.Context, variables []string) error,
) {
	b.mu.Lock()
	wasNil := b.changed == nil
	b.changed = changed
	b.notFollowed = notFollowed
	if wasNil {
		close(b.ready)
	}
	b.mu.Unlock()
}

func (b *envFollowBridge) callChanged(ctx context.Context, variable string, value *string) error {
	select {
	case <-b.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	b.mu.Lock()
	fn := b.changed
	b.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, variable, value)
}

func (b *envFollowBridge) callNotFollowed(ctx context.Context, variables []string) error {
	select {
	case <-b.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	b.mu.Lock()
	fn := b.notFollowed
	b.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, variables)
}

// ServeEnvFollow serves the local EnvFollow (`p4.login-import.env-follow` v1)
// contract on h, keeping secret values strictly in memory and never logging them.
// Upstream: apps/p4/plugins/login-import/env-follow.ts:17-86.
func ServeEnvFollow(h host.FacetHost, logFn func(string)) error {
	return serveEnvFollow(h, logFn, nil)
}

func serveEnvFollow(h host.FacetHost, logFn func(string), bridge *envFollowBridge) error {
	if logFn == nil {
		logFn = func(line string) {
			fmt.Printf("%s %s\n", time.Now().UTC().Format(time.RFC3339Nano), line)
		}
	}
	return h.Serve(
		EnvFollow,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			loginsRef := self.Get(EnvLogins, delta.NewJsonObject(0))
			shellRef := self.Get(shellenv.ShellEnv, delta.NewJsonObject(0))

			var mu sync.Mutex
			followed := make(map[string]struct{})
			last := make(map[string]string)
			unsetSaid := make(map[string]bool)
			notFollowed := make(map[string]struct{})

			sortedSet := func(m map[string]struct{}) []any {
				keys := make([]string, 0, len(m))
				for k := range m {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				out := make([]any, len(keys))
				for i, k := range keys {
					out[i] = k
				}
				return out
			}

			followMore := func(ctx context.Context, variables []string) error {
				mu.Lock()
				before := len(followed)
				for _, v := range variables {
					followed[v] = struct{}{}
				}
				needUpdate := len(followed) > before
				var names []any
				if needUpdate {
					names = sortedSet(followed)
				}
				mu.Unlock()
				if !needUpdate {
					return nil
				}
				_, err := shellRef.Call("follow", delta.JsonObjectOf(
					"follower", EnvFollower,
					"names", names,
				), ctx)
				return err
			}

			refresh := func(ctx context.Context) error {
				res, err := loginsRef.Call("variables", delta.NewJsonObject(0), ctx)
				if err != nil {
					return err
				}
				rawVars, _ := res.([]any)
				variables := make([]string, 0, len(rawVars))
				for _, rv := range rawVars {
					if s, ok := rv.(string); ok {
						variables = append(variables, s)
					}
				}
				if err := followMore(ctx, variables); err != nil {
					return err
				}
				for _, v := range variables {
					mu.Lock()
					key, ok := last[v]
					mu.Unlock()
					if ok && key != "" {
						if _, err := loginsRef.Call("keyChanged", delta.JsonObjectOf("variable", v, "key", key), ctx); err != nil {
							return err
						}
					}
				}
				mu.Lock()
				hasNF := len(notFollowed) > 0
				var nf []any
				if hasNF {
					nf = sortedSet(notFollowed)
				}
				mu.Unlock()
				if hasNF {
					if _, err := loginsRef.Call("notFollowed", delta.JsonObjectOf("variables", nf), ctx); err != nil {
						return err
					}
				}
				return nil
			}

			handleChanged := func(ctx context.Context, variable string, value *string) error {
				if value == nil || *value == "" {
					mu.Lock()
					delete(last, variable)
					alreadySaid := unsetSaid[variable]
					unsetSaid[variable] = true
					mu.Unlock()
					if !alreadySaid {
						logFn(fmt.Sprintf("login-import: %s is not set in the login shell; its logins keep their last key", variable))
					}
					return nil
				}
				mu.Lock()
				delete(unsetSaid, variable)
				last[variable] = *value
				mu.Unlock()
				_, err := loginsRef.Call("keyChanged", delta.JsonObjectOf("variable", variable, "key", *value), ctx)
				return err
			}

			handleNotFollowed := func(ctx context.Context, variables []string) error {
				mu.Lock()
				for _, v := range variables {
					notFollowed[v] = struct{}{}
				}
				nf := sortedSet(notFollowed)
				mu.Unlock()
				_, err := loginsRef.Call("notFollowed", delta.JsonObjectOf("variables", nf), ctx)
				return err
			}

			self.Open(
				func(ctx context.Context) (any, error) {
					if err := refresh(ctx); err != nil {
						return nil, err
					}
					if bridge != nil {
						bridge.set(handleChanged, handleNotFollowed)
					}
					return nil, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_, _ = shellRef.Call("follow", delta.JsonObjectOf(
						"follower", EnvFollower,
						"names", []any{},
					), ctx)
					return nil
				},
			)

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"refresh": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return nil, refresh(ctx)
					},
					"changed": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						variable, _ := obj.Value("variable").(string)
						var valPtr *string
						if val, ok := obj.Value("value").(string); ok {
							valPtr = &val
						}
						return nil, handleChanged(ctx, variable, valPtr)
					},
					"notFollowed": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						rawVars, _ := obj.Value("variables").([]any)
						vars := make([]string, 0, len(rawVars))
						for _, rv := range rawVars {
							if s, ok := rv.(string); ok {
								vars = append(vars, s)
							}
						}
						return nil, handleNotFollowed(ctx, vars)
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}
