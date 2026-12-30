package roamapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

// Root API constants and host kinds (apps/p4/src/api/v1/index.ts & apps/p4/src/app.ts).
const (
	APIName    = "@earendil-works/p4"
	APIVersion = "v1"

	SignInStorage     = "p4.sign-in"
	PageSignInStorage = "p4.page-sign-in"
	LinkProtocol      = "p4"
	TokenProtocol     = "p4.token."
	SignOutPath       = "/_p4/sign-out"
	InvitePath        = "/_p4/invite"
)

// Base host kinds: Server and Session (apps/p4/src/api/v1/index.ts:685-688).
var (
	ServerHostKind  = mustHostKind("server")
	SessionHostKind = mustHostKind("session", contracts.Prop("session", SessionIDSchema))
)

func mustHostKind(name string, props ...contracts.Property) *contracts.HostKind {
	k, err := contracts.NewHostKind(name, props...)
	if err != nil {
		panic(fmt.Sprintf("roamapi: define host kind %q: %v", name, err))
	}
	return k
}

// ServerAddress returns the singleton Server host address.
func ServerAddress() contracts.Address {
	return ServerHostKind.Address(nil)
}

// SessionAddress returns the Session host address for session.
func SessionAddress(session SessionID) contracts.Address {
	return SessionHostKind.Address(delta.JsonObjectOf("session", string(session)))
}

// P4Principal represents a p4 caller identity: person, worker, or server.
type P4Principal = base.P4Principal

// ServerPrincipal returns the server principal.
func ServerPrincipal() P4Principal { return base.ServerPrincipal() }

// WorkerPrincipal constructs a worker principal as Chord data.Principal.
func WorkerPrincipal(session SessionID) data.Principal {
	return base.WorkerPrincipal(base.SessionId(session))
}

// PersonPrincipal constructs a person principal as Chord data.Principal.
func PersonPrincipal(person PersonID, name string, signIn SignInID) data.Principal {
	return base.PersonPrincipal(base.PersonId(person), name, base.SignInId(signIn))
}

// CallerKeyOf returns the canonical CallerKey for p ("server", "person:<id>", "worker:<session>").
func CallerKeyOf(p data.Principal) CallerKey {
	return CallerKey(base.CallerKeyOf(p))
}

// DefineFacet defines a p4 facet (apps/p4/src/api/v1/index.ts:680).
func DefineFacet(setup func(h host.FacetHost, self host.FacetSelf) error) host.Facet {
	return host.DefineFacet(setup)
}

// Contribute serves a host-lifetime local object named name with no members whose
// factory runs register(self) (apps/p4/src/api/v1/index.ts:699).
func Contribute(h host.FacetHost, name string, register func(self host.StoreSelf) error) error {
	c, err := contracts.Local(name, contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{},
	})
	if err != nil {
		return err
	}
	return h.Serve(c, host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
		ss, ok := self.(host.StoreSelf)
		if !ok {
			return contracts.MembersImplementation{}, fmt.Errorf("contribute %q: expected StoreSelf, got %T", name, self)
		}
		if err := register(ss); err != nil {
			return contracts.MembersImplementation{}, err
		}
		return contracts.MembersImplementation{}, nil
	}), host.ServeOptions{})
}

// Until resolves with the first value of source for which done returns true, or returns
// ctx.Err() if ctx is canceled before/while waiting, or an error if the watch ends first
// (apps/p4/src/api/v1/index.ts:716).
func Until[T any](ctx context.Context, source chord.NativeWatchable[T], done func(T) bool) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	watch, err := source.Watch(ctx)
	if err != nil {
		return zero, err
	}
	defer func() {
		_, _ = watch.Stop()
	}()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if val := watch.Value(); done(val) {
		return val, nil
	}
	matched := make(chan T, 1)
	watch.Start(func(_ context.Context, call chord.NativeWatchCall[T]) error {
		if call.Kind == chord.WatchCallValue && done(call.Value) {
			select {
			case matched <- call.Value:
			default:
			}
		}
		return nil
	})
	select {
	case val := <-matched:
		return val, nil
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-watch.Closed():
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		end := watch.End()
		return zero, fmt.Errorf("until: the watch %s", end.Kind)
	}
}

// UnprintableError is implemented by values that produce an error when formatted,
// or used internally to verify unprintable fallback handling.
type SafeError struct {
	Code    string
	Message string
	Details any
	Cause   error
}

func (e *SafeError) Error() string {
	return e.Message
}

func (e *SafeError) Unwrap() error {
	return e.Cause
}

// ReportError logs a single-line error description to os.Stderr (or w if provided),
// never panicking on cyclic structs, errors, or unprintable values
// (apps/p4/src/api/v1/index.ts:746).
func ReportError(what string, err any, _ context.Context, out ...io.Writer) {
	w := io.Writer(os.Stderr)
	if len(out) > 0 && out[0] != nil {
		w = out[0]
	}
	_, _ = fmt.Fprintf(w, "%s %s: %s\n", time.Now().UTC().Format(time.RFC3339Nano), what, ErrorLine(err))
}

// ErrorLine formats any value into a single diagnostic line, handling ChordError,
// PluginError, standard errors, cycles, and arbitrary objects safely
// (apps/p4/src/api/v1/index.ts:756).
func ErrorLine(err any) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = fmt.Sprintf("[an unprintable %T (%T)]", err, r)
		}
	}()
	if err == nil {
		return "nil"
	}
	if e, ok := err.(error); ok {
		if ce, isChord := data.IsChordError(e); isChord {
			return fmt.Sprintf("%s: %s%s", ce.Code, ce.Message, causeOf(ce.Unwrap()))
		}
		var pe *plugins.PluginError
		if errors.As(e, &pe) {
			return fmt.Sprintf("plugin_error: %s%s", pe.Error(), causeOf(errors.Unwrap(pe)))
		}
		var se *SafeError
		if errors.As(e, &se) {
			details := ""
			if se.Details != nil {
				if b, mErr := json.Marshal(se.Details); mErr == nil {
					details = " " + string(b)
				}
			}
			return fmt.Sprintf("%s: %s%s%s", se.Code, se.Message, details, causeOf(se.Cause))
		}
		return e.Error()
	}
	if s, ok := err.(string); ok {
		return s
	}
	v := reflect.ValueOf(err)
	if v.Kind() != reflect.Struct && v.Kind() != reflect.Map && v.Kind() != reflect.Slice && v.Kind() != reflect.Array && v.Kind() != reflect.Ptr {
		return fmt.Sprint(err)
	}
	visited := make(map[uintptr]bool)
	sanitized := sanitizeValue(v, visited)
	b, mErr := json.Marshal(sanitized)
	if mErr != nil {
		return fmt.Sprintf("[an unprintable %T]", err)
	}
	return string(b)
}

func causeOf(cause error) string {
	if cause == nil {
		return ""
	}
	return fmt.Sprintf(" (cause: %s)", ErrorLine(cause))
}

func sanitizeValue(v reflect.Value, ancestors map[uintptr]bool) any {
	if !v.IsValid() {
		return nil
	}
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		if v.Kind() == reflect.Ptr {
			ptr := v.Pointer()
			if ancestors[ptr] {
				return "[cycle]"
			}
			ancestors[ptr] = true
			defer delete(ancestors, ptr)
		}
		v = v.Elem()
	}
	if v.CanInterface() {
		if e, ok := v.Interface().(error); ok {
			return ErrorLine(e)
		}
	}
	switch v.Kind() {
	case reflect.Map:
		if v.IsNil() {
			return nil
		}
		ptr := v.Pointer()
		if ptr != 0 {
			if ancestors[ptr] {
				return "[cycle]"
			}
			ancestors[ptr] = true
			defer delete(ancestors, ptr)
		}
		m := make(map[string]any, v.Len())
		for _, k := range v.MapKeys() {
			m[fmt.Sprint(k.Interface())] = sanitizeValue(v.MapIndex(k), ancestors)
		}
		return m
	case reflect.Slice:
		if v.IsNil() {
			return nil
		}
		ptr := v.Pointer()
		if ptr != 0 && v.Len() > 0 {
			if ancestors[ptr] {
				return "[cycle]"
			}
			ancestors[ptr] = true
			defer delete(ancestors, ptr)
		}
		fallthrough
	case reflect.Array:
		out := make([]any, v.Len())
		for i := 0; i < v.Len(); i++ {
			out[i] = sanitizeValue(v.Index(i), ancestors)
		}
		return out
	case reflect.Struct:
		t := v.Type()
		m := make(map[string]any, v.NumField())
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name := f.Name
			if tag := f.Tag.Get("json"); tag != "" {
				if head, _, _ := strings.Cut(tag, ","); head == "-" {
					continue
				} else if head != "" {
					name = head
				}
			}
			m[name] = sanitizeValue(v.Field(i), ancestors)
		}
		return m
	default:
		if v.CanInterface() {
			return v.Interface()
		}
		return nil
	}
}
