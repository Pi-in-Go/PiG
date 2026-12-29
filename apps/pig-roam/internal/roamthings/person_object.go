package roamthings

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The Person object: held by the person themself (with `rename` tick) or by an owner (read-only).
// Upstream: apps/p4/src/things/person-object.ts.

// PersonInfoView is the live state of Person.info.
type PersonInfoView struct {
	Person string `json:"person"`
	Name   string `json:"name"`
	Owner  bool   `json:"owner"`
}

// PersonAdmission is the admission decision for holding Person.
type PersonAdmission struct {
	Allowed bool
	Granted []string // ["rename"] for self, [] for owner
	Error   *Error
}

var errPersonDenied = newForbidden(
	"things: only this person and the owners hold them",
	things.Message(things.MsgNotGiven),
)

// AdmitPerson admits the person themself (granted ["rename"]) or an owner (granted [])
// while the person's row exists in c; denies everyone else (including agents and server).
func AdmitPerson(c *Caches, person string, principal Principal) PersonAdmission {
	if _, exists := c.Persons[person]; !exists {
		return PersonAdmission{Allowed: false, Error: errPersonDenied}
	}
	if principal.Kind != "person" {
		return PersonAdmission{Allowed: false, Error: errPersonDenied}
	}
	if principal.Person == person {
		return PersonAdmission{Allowed: true, Granted: []string{"rename"}}
	}
	if OwnerAccessOf(c, CallerKeyOfPrincipal(principal)) {
		return PersonAdmission{Allowed: true, Granted: []string{}}
	}
	return PersonAdmission{Allowed: false, Error: errPersonDenied}
}

// PersonObjectStore provides group listing and person rename writes for PersonObject.
type PersonObjectStore interface {
	PersonGroups(person string) []things.PersonGroup
	RenamePerson(ctx context.Context, person, name string) error
}

// PersonObject represents a held Person object for one admitted principal.
type PersonObject struct {
	c         *Caches
	store     PersonObjectStore
	person    string
	principal Principal
}

// HoldPerson admits principal to person and returns a PersonObject or denial error.
func HoldPerson(c *Caches, store PersonObjectStore, person string, principal Principal) (*PersonObject, PersonAdmission, error) {
	adm := AdmitPerson(c, person, principal)
	if !adm.Allowed {
		return nil, adm, adm.Error
	}
	return &PersonObject{c: c, store: store, person: person, principal: principal}, adm, nil
}

// Info returns the person's live PersonInfoView.
func (p *PersonObject) Info() PersonInfoView {
	row, ok := p.c.Persons[p.person]
	if !ok {
		return PersonInfoView{Person: p.person, Name: "", Owner: false}
	}
	return PersonInfoView{Person: p.person, Name: row.Name, Owner: row.Owner == 1}
}

// Groups returns the person's group membership rows.
func (p *PersonObject) Groups() []things.PersonGroup {
	if p.store == nil {
		return nil
	}
	return p.store.PersonGroups(p.person)
}

// RenamePerson renames the person if the holder still has the `rename` tick (self).
func (p *PersonObject) RenamePerson(ctx context.Context, name string) error {
	adm := AdmitPerson(p.c, p.person, p.principal)
	if !adm.Allowed || len(adm.Granted) == 0 {
		return errPersonDenied
	}
	return p.store.RenamePerson(ctx, p.person, name)
}
