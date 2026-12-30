package roamthings

import (
	"context"
	"fmt"
	"sync"
)

// A stored value per thing of a kind (`thingValue`), served by its owner with transactional
// updates and automatic retirement on the kind's `deleted` hook.
// Upstream: apps/p4/src/things/thing-value.ts.

// ThingValueWritersRegistryName is the internal registry name for thing value writers.
var ThingValueWritersRegistryName = PluginID("thing-values")

// ThingValueOptions configures a per-thing value definition.
type ThingValueOptions[T any] struct {
	Version     int
	Fingerprint string
	Empty       T
	Clone       func(T) T
	Migrate     func(old any, from int) (T, error)
}

// ThingValueAt is one thing's live value handle with transactional Update.
type ThingValueAt[T any] struct {
	Get    func() T
	Update func(ctx context.Context, fn func(current T) T) error
}

// ThingValueOwner is the runtime owner for one per-thing value store.
type ThingValueOwner struct {
	Name        string
	Kind        string
	Version     int
	Fingerprint string
	mu          sync.Mutex
	values      map[string]any
	emptyFn     func() any
	cloneFn     func(any) any
	migrateFn   func(old any, from int) (any, error)
}

// Retire deletes thing's stored value (safe to repeat).
func (o *ThingValueOwner) Retire(_ context.Context, thing string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.values, thing)
	return nil
}

// Get returns thing's current value (or Empty if unset).
func (o *ThingValueOwner) Get(thing string) any {
	o.mu.Lock()
	defer o.mu.Unlock()
	v, ok := o.values[thing]
	if !ok {
		return o.emptyFn()
	}
	if o.cloneFn != nil {
		return o.cloneFn(v)
	}
	return v
}

// SeedStoredVersion seeds a persisted older-version value and migrates it if Migrate is set.
func (o *ThingValueOwner) SeedStoredVersion(thing string, old any, fromVersion int) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if fromVersion == o.Version {
		o.values[thing] = old
		return nil
	}
	if o.migrateFn == nil {
		return fmt.Errorf("%s: no migrate function for version %d -> %d", o.Name, fromVersion, o.Version)
	}
	migrated, err := o.migrateFn(old, fromVersion)
	if err != nil {
		return err
	}
	o.values[thing] = migrated
	return nil
}

// Update runs fn atomically over thing's current value and stores the result.
func (o *ThingValueOwner) Update(_ context.Context, thing string, fn func(current any) any) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	cur, ok := o.values[thing]
	if !ok {
		cur = o.emptyFn()
	} else if o.cloneFn != nil {
		cur = o.cloneFn(cur)
	}
	o.values[thing] = fn(cur)
	return nil
}

// ThingValueWriterRegistry holds active ThingValueOwner writers by value name.
type ThingValueWriterRegistry struct {
	mu      sync.RWMutex
	writers map[string]*ThingValueOwner
}

// NewThingValueWriterRegistry creates an empty ThingValueWriterRegistry.
func NewThingValueWriterRegistry() *ThingValueWriterRegistry {
	return &ThingValueWriterRegistry{writers: make(map[string]*ThingValueOwner)}
}

// Serve registers owner in the registry (returning an unregister function).
func (r *ThingValueWriterRegistry) Serve(owner *ThingValueOwner) func() {
	r.mu.Lock()
	r.writers[owner.Name] = owner
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		if r.writers[owner.Name] == owner {
			delete(r.writers, owner.Name)
		}
		r.mu.Unlock()
	}
}

// Get looks up the currently served owner for name.
func (r *ThingValueWriterRegistry) Get(name string) *ThingValueOwner {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.writers[name]
}

// ThingValue is a typed declaration of one stored value per thing of a kind.
type ThingValue[T any] struct {
	Name  string
	Owner *ThingValueOwner
}

// DefineThingValue declares value name of kindName with opts.
func DefineThingValue[T any](name, kindName string, opts ThingValueOptions[T]) *ThingValue[T] {
	owner := &ThingValueOwner{
		Name:        name,
		Kind:        kindName,
		Version:     opts.Version,
		Fingerprint: opts.Fingerprint,
		values:      make(map[string]any),
		emptyFn: func() any {
			if opts.Clone != nil {
				return opts.Clone(opts.Empty)
			}
			return opts.Empty
		},
	}
	if opts.Clone != nil {
		owner.cloneFn = func(v any) any { return opts.Clone(v.(T)) }
	}
	if opts.Migrate != nil {
		owner.migrateFn = func(old any, from int) (any, error) { return opts.Migrate(old, from) }
	}
	return &ThingValue[T]{Name: name, Owner: owner}
}

// At binds ThingValue to thing via registry writers, enforcing owner presence and version/fingerprint checks.
func (tv *ThingValue[T]) At(writers *ThingValueWriterRegistry, thing string) ThingValueAt[T] {
	return ThingValueAt[T]{
		Get: func() T {
			return tv.Owner.Get(thing).(T)
		},
		Update: func(ctx context.Context, fn func(current T) T) error {
			writer := writers.Get(tv.Name)
			if writer == nil {
				return newChordError(CodeReleased, fmt.Sprintf("%s: its owner no longer serves it", tv.Name))
			}
			if writer.Version != tv.Owner.Version || writer.Fingerprint != tv.Owner.Fingerprint {
				return newChordError(CodeContractMismatch, fmt.Sprintf("%s: its owner serves another version", tv.Name))
			}
			return writer.Update(ctx, thing, func(cur any) any {
				return fn(cur.(T))
			})
		},
	}
}

// DeletedHook is a thing kind's cleanup hook run when a thing is retired.
type DeletedHook func(ctx context.Context, thing string) error

// DeletedWithValues composes an optional kind deleted hook with retirement of every owner's value.
func DeletedWithValues(deleted DeletedHook, owners []*ThingValueOwner) DeletedHook {
	return func(ctx context.Context, thing string) error {
		if deleted != nil {
			if err := deleted(ctx, thing); err != nil {
				return err
			}
		}
		for _, owner := range owners {
			if err := owner.Retire(ctx, thing); err != nil {
				return err
			}
		}
		return nil
	}
}
