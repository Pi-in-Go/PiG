package roamthings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// Trusted server-side facade objects: Things, People, WorkspaceKindOf, and typed helpers
// makeThing, thingIdFor, makeWorkspace, setRowFacts.
// Upstream: apps/p4/src/things/things-object.ts.

// ThingsStoreFacade is the store surface wrapped by ThingsObject, PeopleObject, and WorkspaceKindOfObject.
type ThingsStoreFacade interface {
	Make(ctx context.Context, kind, workspace, name string, input any, by Source, key string) (string, error)
	MakeWorkspace(ctx context.Context, kind, workspace, name string, input any, by Source) (string, error)
	PlaceOfThing(ctx context.Context, thing string) (string, bool, error)
	RemoveThing(ctx context.Context, workspace, thing string) error
	RenameThing(ctx context.Context, thing, name string) error
	ThingNameAndKind(ctx context.Context, thing string) (name, kind string, ok bool, err error)
	MachineOwner(ctx context.Context) (person, name string, err error)
	AnswerOf(ctx context.Context, workspace, thing, callerKey string) (*ThingAsAnswer, error)
	ArchivedOf(ctx context.Context, workspaces []string) (map[string]bool, error)
	HasWorkspaceOfKind(ctx context.Context, kind string) (bool, error)
	OfferDefaultApp(ctx context.Context, app string) error
	SetFacts(ctx context.Context, args RowFactsArgs) error
	FactsOf(ctx context.Context, row string) (RowFactsSnapshot, bool, error)
	Pi(ctx context.Context) (string, error)
	WorkspaceKind(ctx context.Context, workspace string) (string, bool, error)

	PersonNamed(ctx context.Context, person string) (name string, ok bool, err error)
	CreatePerson(ctx context.Context, name string, by Source, owner bool) (string, error)
	SetProviderGroups(ctx context.Context, provider, person string, groups []string) error
	RedeemInvite(ctx context.Context, link, signedInPerson, newcomerName string) (string, error)
	SpendInvite(ctx context.Context, link, person string) (string, error)
}

// RowFactsSnapshot is what Things.factsOf returns for a row.
type RowFactsSnapshot struct {
	TouchedAt int64
	Attention string
	Summary   any
}

// ThingsObject implements the trusted server Things facade over ThingsStoreFacade.
type ThingsObject struct {
	store ThingsStoreFacade
}

// NewThingsObject wraps store in a ThingsObject.
func NewThingsObject(store ThingsStoreFacade) *ThingsObject {
	return &ThingsObject{store: store}
}

// Make creates a thing of kind in workspace.
func (o *ThingsObject) Make(ctx context.Context, kind, workspace, name string, input any, by Source, key string) (string, error) {
	return o.store.Make(ctx, kind, workspace, name, input, by, key)
}

// MakeWorkspace creates a child workspace of kind under workspace.
func (o *ThingsObject) MakeWorkspace(ctx context.Context, kind, workspace, name string, input any, by Source) (string, error) {
	return o.store.MakeWorkspace(ctx, kind, workspace, name, input, by)
}

// Remove deletes thing wherever it lives, retrying if thing moved between the place read and remove.
func (o *ThingsObject) Remove(ctx context.Context, thing string) error {
	for {
		ws, ok, err := o.store.PlaceOfThing(ctx, thing)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if err := o.store.RemoveThing(ctx, ws, thing); err != nil {
			return err
		}
		after, stillThere, err := o.store.PlaceOfThing(ctx, thing)
		if err != nil {
			return err
		}
		if !stillThere || after == ws {
			return nil
		}
	}
}

// Rename renames thing.
func (o *ThingsObject) Rename(ctx context.Context, thing, name string) error {
	return o.store.RenameThing(ctx, thing, name)
}

// NameOf returns thing's name, or ( "", false ) if not found.
func (o *ThingsObject) NameOf(ctx context.Context, thing string) (string, bool, error) {
	name, _, ok, err := o.store.ThingNameAndKind(ctx, thing)
	return name, ok, err
}

// KindOf returns thing's kind, or ( "", false ) if not found.
func (o *ThingsObject) KindOf(ctx context.Context, thing string) (string, bool, error) {
	_, kind, ok, err := o.store.ThingNameAndKind(ctx, thing)
	return kind, ok, err
}

// Owner returns the machine owner's person ID.
func (o *ThingsObject) Owner(ctx context.Context) (string, error) {
	person, _, err := o.store.MachineOwner(ctx)
	return person, err
}

// AnswerOf forwards to the store.
func (o *ThingsObject) AnswerOf(ctx context.Context, workspace, thing, callerKey string) (*ThingAsAnswer, error) {
	return o.store.AnswerOf(ctx, workspace, thing, callerKey)
}

// ArchivedOf forwards to the store.
func (o *ThingsObject) ArchivedOf(ctx context.Context, workspaces []string) (map[string]bool, error) {
	return o.store.ArchivedOf(ctx, workspaces)
}

// HasWorkspaceOfKind forwards to the store.
func (o *ThingsObject) HasWorkspaceOfKind(ctx context.Context, kind string) (bool, error) {
	return o.store.HasWorkspaceOfKind(ctx, kind)
}

// OfferDefaultApp forwards to the store.
func (o *ThingsObject) OfferDefaultApp(ctx context.Context, app string) error {
	return o.store.OfferDefaultApp(ctx, app)
}

// SetFacts forwards to the store.
func (o *ThingsObject) SetFacts(ctx context.Context, args RowFactsArgs) error {
	return o.store.SetFacts(ctx, args)
}

// FactsOf forwards to the store.
func (o *ThingsObject) FactsOf(ctx context.Context, row string) (RowFactsSnapshot, bool, error) {
	return o.store.FactsOf(ctx, row)
}

// Pi returns the root Pi workspace ID.
func (o *ThingsObject) Pi(ctx context.Context) (string, error) {
	return o.store.Pi(ctx)
}

// PeopleObject implements the trusted server People facade over ThingsStoreFacade.
type PeopleObject struct {
	store ThingsStoreFacade
}

// NewPeopleObject wraps store in a PeopleObject.
func NewPeopleObject(store ThingsStoreFacade) *PeopleObject {
	return &PeopleObject{store: store}
}

// Named returns a person's ID and name, or ok=false if absent.
func (p *PeopleObject) Named(ctx context.Context, person string) (id, name string, ok bool, err error) {
	n, exists, err := p.store.PersonNamed(ctx, person)
	if err != nil || !exists {
		return "", "", false, err
	}
	return person, n, true, nil
}

// Owner returns the machine owner's person ID and name.
func (p *PeopleObject) Owner(ctx context.Context) (person, name string, err error) {
	return p.store.MachineOwner(ctx)
}

// CreatePerson forwards to the store.
func (p *PeopleObject) CreatePerson(ctx context.Context, name string, by Source, owner bool) (string, error) {
	return p.store.CreatePerson(ctx, name, by, owner)
}

// SetProviderGroups forwards to the store.
func (p *PeopleObject) SetProviderGroups(ctx context.Context, provider, person string, groups []string) error {
	return p.store.SetProviderGroups(ctx, provider, person, groups)
}

// RedeemInvite forwards to the store.
func (p *PeopleObject) RedeemInvite(ctx context.Context, link, signedInPerson, newcomerName string) (string, error) {
	return p.store.RedeemInvite(ctx, link, signedInPerson, newcomerName)
}

// SpendInvite forwards to the store.
func (p *PeopleObject) SpendInvite(ctx context.Context, link, person string) (string, error) {
	return p.store.SpendInvite(ctx, link, person)
}

// WorkspaceKindOf returns the live kind of workspace (or "", false if absent).
func WorkspaceKindOf(ctx context.Context, store ThingsStoreFacade, workspace string) (string, bool, error) {
	return store.WorkspaceKind(ctx, workspace)
}

// MakeThingArgs are the arguments to MakeThing.
type MakeThingArgs struct {
	Workspace string
	Name      string
	Input     any
	By        Source
	Key       string
}

// MakeThing creates a thing of kindName via thingsObj.
func MakeThing(ctx context.Context, thingsObj *ThingsObject, kindName string, args MakeThingArgs) (string, error) {
	return thingsObj.Make(ctx, kindName, args.Workspace, args.Name, args.Input, args.By, args.Key)
}

// ThingIDFor derives the deterministic thing ID for a keyed make under pi, kindName, and key
// (matches upstream keyed-make.ts / things-object.ts `thingIdFor`).
func ThingIDFor(pi, kindName, key string) string {
	sum := sha256.Sum256([]byte(pi + "\x00" + kindName + "\x00" + key))
	return "thg_" + hex.EncodeToString(sum[:16])
}

// MakeWorkspaceArgs are the arguments to MakeWorkspace.
type MakeWorkspaceArgs struct {
	Workspace string
	Name      string
	Input     any
	By        Source
}

// MakeWorkspace creates a child workspace of kindName via thingsObj.
func MakeWorkspace(ctx context.Context, thingsObj *ThingsObject, kindName string, args MakeWorkspaceArgs) (string, error) {
	return thingsObj.MakeWorkspace(ctx, kindName, args.Workspace, args.Name, args.Input, args.By)
}

// SetRowFacts publishes facts for a row of kindName via thingsObj.
func SetRowFacts(ctx context.Context, thingsObj *ThingsObject, kindName string, facts RowFactsArgs) error {
	facts.Kind = kindName
	return thingsObj.SetFacts(ctx, facts)
}
