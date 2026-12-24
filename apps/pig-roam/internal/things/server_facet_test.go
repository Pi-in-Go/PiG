// SPDX-License-Identifier: MIT

package things

import (
	"context"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// A page holds the things objects over its live link, as the person signed in there.
func TestThingsObjectsAnswerOverALink(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	w, err := OpenWorld(":memory:", StoreConfig{Now: func() int64 { return 1_000_000 }})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	guest, err := w.CreatePerson("Anna", ManualSource(), false)
	if err != nil {
		t.Fatal(err)
	}
	server := base.ServerAddress()
	served, err := host.CreateHost(host.HostOptions{Address: &server, Principal: base.ServerPrincipalValue, PrincipalKey: base.PrincipalKeyFunc})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = served.Close(context.Background()) }()
	report, err := served.Load([]host.HostFacet{{Name: "p4.things", Facet: ServerFacet(w, nil)}}, ctx)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("load: %v, failed: %+v", err, report.Failed)
	}
	page := func(person string) host.Host {
		h, err := host.CreateHost(host.HostOptions{PrincipalKey: base.PrincipalKeyFunc})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		if _, err := h.Load(nil, ctx); err != nil {
			t.Fatal(err)
		}
		up, down := link.MemoryLinkPair()
		if err := h.Connect(up, host.LinkOptions{Principal: base.ServerPrincipalValue}, ctx); err != nil {
			t.Fatal(err)
		}
		if err := served.Accept(down, host.LinkOptions{Principal: base.PersonPrincipal(base.PersonId(person), "signed in as", "")}, ctx); err != nil {
			t.Fatal(err)
		}
		return h
	}
	declared, err := DeclareRemoteContracts()
	if err != nil {
		t.Fatal(err)
	}
	piMe, err := contracts.Remote(PiContractMe, meDeclaration())
	if err != nil {
		t.Fatal(err)
	}
	read := func(h host.Host, c *contracts.Contract, params *delta.JsonObject, member string) *delta.JsonObject {
		t.Helper()
		ref, err := h.Get(ctx, c, params, host.GetOptions{})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		defer ref.Release()
		value, err := ref.Member(member).Value()
		if err != nil {
			t.Fatalf("%s.%s: %v", c.Name, member, err)
		}
		object, ok := value.(*delta.JsonObject)
		if !ok {
			t.Fatalf("%s.%s = %#v, want an object", c.Name, member, value)
		}
		return object
	}
	owner, anna := page(w.MachineOwner()), page(guest)
	for _, c := range []*contracts.Contract{declared.Me, piMe} {
		if me := read(owner, c, delta.NewJsonObject(0), "me"); me.Value("person") != w.MachineOwner() || me.Value("owner") != true {
			t.Errorf("%s for the owner = %v", c.Name, me)
		}
		if me := read(anna, c, delta.NewJsonObject(0), "me"); me.Value("person") != guest || me.Value("name") != "Anna" || me.Value("owner") != false {
			t.Errorf("%s for Anna = %v", c.Name, me)
		}
	}
	read(owner, declared.Person, delta.JsonObjectOf("person", guest), "info")
	read(owner, declared.Workspace, delta.JsonObjectOf("workspace", w.Pi()), "info")
}
