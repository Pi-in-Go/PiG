package contracts_test

import (
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func TestFollowedNamesAndAddMembers(t *testing.T) {
	base, err := contracts.Remote("test.doc", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return contracts.Address{Kind: "h"}, nil },
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("title", contracts.Str()),
			contracts.StateEntry("items", contracts.ListOf(contracts.Obj(contracts.Prop("id", contracts.Str())))),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("read", contracts.TickDeclaration{Gives: []string{"title", "items"}}),
		},
	})
	if err != nil {
		t.Fatalf("Remote: %v", err)
	}

	followed, err := contracts.FollowedNames(base)
	if err != nil {
		t.Fatalf("FollowedNames(base): %v", err)
	}
	if !reflect.DeepEqual(followed, []string{"items"}) {
		t.Fatalf("FollowedNames(base) = %v, want [items]", followed)
	}

	evolved, err := contracts.Evolve(base, func(e *contracts.RemoteEditor) *contracts.RemoteEditor {
		return e.AddMembers(contracts.AddedMembers{
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("body", contracts.WhileFollowed(contracts.Str())),
			},
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("edit", contracts.NewMethod(contracts.Obj(contracts.Prop("text", contracts.Str())), contracts.Nul())),
			},
			Events: []contracts.RemoteEventEntry{
				contracts.EventEntry("edited", contracts.Str()),
			},
		}).AddTick("write", contracts.TickDeclaration{Gives: []string{"body", "edit", "edited"}})
	})
	if err != nil {
		t.Fatalf("Evolve AddMembers: %v", err)
	}

	names, err := contracts.MemberNamesOf(evolved)
	if err != nil {
		t.Fatalf("MemberNamesOf: %v", err)
	}
	if !reflect.DeepEqual(names.State, []string{"title", "items", "body"}) ||
		!reflect.DeepEqual(names.Methods, []string{"edit"}) ||
		!reflect.DeepEqual(names.Events, []string{"edited"}) {
		t.Fatalf("MemberNamesOf(evolved) = %+v", names)
	}

	followed2, err := contracts.FollowedNames(evolved)
	if err != nil {
		t.Fatalf("FollowedNames(evolved): %v", err)
	}
	if !reflect.DeepEqual(followed2, []string{"body", "items"}) {
		t.Fatalf("FollowedNames(evolved) = %v, want [body items]", followed2)
	}
}
