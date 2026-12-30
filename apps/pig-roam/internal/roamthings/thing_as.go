package roamthings

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Holding a thing through an interface on the server (`thingAs`).
// Upstream: apps/p4/src/things/thing-as.ts.

// ThingAsAnswer is the kind returned by Things.answerOf for a caller holding a thing.
type ThingAsAnswer struct {
	Kind  string
	Ticks []string
}

// ThingAsEnv provides the server authorities queried by ThingAs.
type ThingAsEnv[T any] struct {
	AnswerOf   func(ctx context.Context, workspace, thing, callerKey string) (*ThingAsAnswer, error)
	StoredKind func(ctx context.Context, thing string) (string, error)
	Kinds      func() map[string]things.TableItem[*RegisteredKindEntry]
	Owners     func() map[string]things.TableItem[*InterfaceEntry]
	Open       func(ctx context.Context, binding Bindable, workspace, thing string) (InterfaceRef[T], error)
	Report     func(msg string, err error)
}

// InterfaceHolder holds a thing as an interface in call scope.
type InterfaceHolder[T any] func(ctx context.Context, principal *Principal, workspace, thing string) (InterfaceRef[T], error)

// ThingAs creates an InterfaceHolder for face over env, reporting INTERFACE_VERSION and
// INTERFACE_MISMATCH once per registered kind instance (never reporting UNINSTALLED).
func ThingAs[T any](env ThingAsEnv[T], face things.InterfaceIdentity) InterfaceHolder[T] {
	var mu sync.Mutex
	reported := make(map[*RegisteredKindEntry]struct{})

	return func(ctx context.Context, principal *Principal, workspace, thing string) (InterfaceRef[T], error) {
		var zero InterfaceRef[T]
		caller := things.ServerCaller()
		if principal != nil {
			caller = CallerOfPrincipal(*principal)
		}
		ans, err := env.AnswerOf(ctx, workspace, thing, things.CallerKeyOf(caller))
		if err != nil {
			return zero, err
		}
		kind := ""
		if ans != nil {
			kind = ans.Kind
		} else if caller.Kind == "server" && env.StoredKind != nil {
			stored, err := env.StoredKind(ctx, thing)
			if err != nil {
				return zero, err
			}
			kind = stored
		}
		if kind == "" {
			return zero, newForbidden("things: nothing given here", things.Message(things.MsgNotGiven))
		}
		kinds := env.Kinds()
		owners := env.Owners()
		kindItem, hasKind := kinds[kind]
		var reg *BindingRegistration
		if hasKind && kindItem.Value != nil {
			reg = &BindingRegistration{Plugin: kindItem.Plugin, Served: kindItem.Value.Served}
		}
		var ownerReg *OwnerRegistration
		if ownerItem, ok := owners[face.Name]; ok && ownerItem.Value != nil {
			ownerReg = &OwnerRegistration{Plugin: ownerItem.Plugin, Versions: ownerItem.Value.Versions}
		}
		chosen := SelectBinding(face, kind, reg, ownerReg)
		if !chosen.Bound {
			if hasKind && kindItem.Value != nil {
				mu.Lock()
				_, already := reported[kindItem.Value]
				if !already {
					reported[kindItem.Value] = struct{}{}
				}
				mu.Unlock()
				if !already && env.Report != nil {
					env.Report(fmt.Sprintf("things: holding a thing as %s v%d", face.Name, face.Version), chosen.Error)
				}
			}
			return zero, chosen.Error
		}
		return env.Open(ctx, chosen.Binding, workspace, thing)
	}
}
