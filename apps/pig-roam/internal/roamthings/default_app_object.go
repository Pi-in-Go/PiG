package roamthings

import "context"

// The DefaultApp object: exposes the install's default app live for every person,
// granting the `set` tick (SetApp) only while the caller has the owner flag.
// Upstream: apps/p4/src/things/default-app-object.ts.

// DefaultAppAdmission is the admission decision for holding DefaultApp.
type DefaultAppAdmission struct {
	Allowed bool
	Granted []string // ["set"] for owner, [] for non-owner person
	Error   *Error
}

// ErrDefaultAppNotPerson is returned when a non-person tries to hold DefaultApp.
var ErrDefaultAppNotPerson = newForbidden("things: the install's home is a person's")

// AdmitDefaultApp admits any person (`["set"]` while owner, `[]` otherwise); denies agents and server.
func AdmitDefaultApp(c *Caches, principal Principal) DefaultAppAdmission {
	if principal.Kind != "person" {
		return DefaultAppAdmission{Allowed: false, Error: ErrDefaultAppNotPerson}
	}
	if OwnerAccessOf(c, CallerKeyOfPrincipal(principal)) {
		return DefaultAppAdmission{Allowed: true, Granted: []string{"set"}}
	}
	return DefaultAppAdmission{Allowed: true, Granted: []string{}}
}

// DefaultAppStore provides live read/write of the install's default app.
type DefaultAppStore interface {
	GetDefaultApp() *string
	SetDefaultApp(ctx context.Context, app *string) error
}

// DefaultAppObject represents a held DefaultApp object for one admitted principal.
type DefaultAppObject struct {
	c         *Caches
	principal Principal
	store     DefaultAppStore
}

// HoldDefaultApp admits principal and returns a DefaultAppObject or error.
func HoldDefaultApp(c *Caches, store DefaultAppStore, principal Principal) (*DefaultAppObject, DefaultAppAdmission, error) {
	adm := AdmitDefaultApp(c, principal)
	if !adm.Allowed {
		return nil, adm, adm.Error
	}
	return &DefaultAppObject{c: c, principal: principal, store: store}, adm, nil
}

// App returns the install's current default app (nil if none set).
func (d *DefaultAppObject) App() *string {
	return d.store.GetDefaultApp()
}

// SetApp sets the install's default app if the caller currently holds the `set` tick.
func (d *DefaultAppObject) SetApp(ctx context.Context, app *string) error {
	if !OwnerAccessOf(d.c, CallerKeyOfPrincipal(d.principal)) {
		return ErrNotOwner
	}
	return d.store.SetDefaultApp(ctx, app)
}
