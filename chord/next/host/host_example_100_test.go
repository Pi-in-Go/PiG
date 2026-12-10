// SPDX-License-Identifier: MIT

package host

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// Twin of packages/chord/test/examples/100-follow-leases.ts (ERNDL-1476):
// a page opens a notebook declaring the list it shows (`GetOptions.Follow`), so the hold names it and the notebook
// goes live with its rows (one round trip). The reference follows the list for its life, so after the watch stops
// writes keep arriving and reopening a watch reads the rows with no message. Without a follow set, a watch waits for
// the first answer before following (two round trips). `FollowMembers` adds a name to a held reference later.

type ex100SpyLink struct {
	link.Link
	codec link.Codec
	mu    *sync.Mutex
	sent  *[]string
}

func (l *ex100SpyLink) Send(message []byte) {
	decoded, err := l.codec.Decode(message)
	if err == nil {
		l.mu.Lock()
		*l.sent = append(*l.sent, decoded.Kind())
		l.mu.Unlock()
	}
	l.Link.Send(message)
}

func ex100RowTexts(t testing.TB, v delta.JsonValue) []string {
	t.Helper()
	obj := v.(*delta.JsonObject)
	rows := obj.Value("rows").([]any)
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.(*delta.JsonObject).Value("text").(string)
	}
	return out
}

func TestExample100FollowLeases(t *testing.T) {
	t.Parallel()
	noteSchema := contracts.Obj(
		contracts.Prop("id", contracts.Int()),
		contracts.Prop("text", contracts.Str()),
	)
	notesContract := exLocal("example.leased-notes", contracts.Params{},
		contracts.Mem("of", contracts.Queries(noteSchema, []contracts.Property{
			contracts.Prop("book", contracts.Obj(contracts.Prop("book", contracts.Str()))),
		})),
		contracts.Mem("write", contracts.NewMethod(contracts.Obj(
			contracts.Prop("book", contracts.Str()),
			contracts.Prop("id", contracts.Int()),
			contracts.Prop("text", contracts.Str()),
		))),
	)
	noteRows := mustTableDef("example.leased-note-rows", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("id", store.Int()),
			store.Col("book", store.Str()),
			store.Col("text", store.Str()),
		},
		Key:     []string{"id"},
		Indexes: store.IndexRecords{{Name: "by_book", Columns: []string{"book", "id"}}},
	})
	notebookContract := mustContract(contracts.Remote("example.leased-notebook", contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{contracts.Prop("book", contracts.Str())},
		HostAddress: func(*delta.JsonObject) (contracts.Address, error) { return Server.Address(nil), nil },
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.ListOf(noteSchema))},
		Methods: []contracts.RemoteMethodEntry{contracts.Meth("add", contracts.NewMethod(contracts.Obj(
			contracts.Prop("id", contracts.Int()),
			contracts.Prop("text", contracts.Str()),
		)))},
	}))

	facet := DefineFacet(func(h FacetHost, _ FacetSelf) error {
		if err := h.Serve(notesContract, func(_ *delta.JsonObject, plain Self) (contracts.MembersImplementation, error) {
			self := plain.(StoreSelf)
			rows := self.Table(noteRows)
			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"of": self.Queries(rows, QueriesOptions{
						Map: func(r store.Row, _ PartnerRow) (delta.JsonValue, error) {
							return jsonObject("id", float64(r["id"].(int64)), "text", r["text"]), nil
						},
						Reads: []string{"id", "text"},
					}, map[string]QueryBuilder{
						"book": {Build: func(args delta.JsonValue) *store.Query {
							book := args.(*delta.JsonObject).Value("book").(string)
							return store.NewQuery(noteRows).
								Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["book"], book) }).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["id"] }, "desc")
						}},
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"write": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						in := args.(*delta.JsonObject)
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(rows, store.Row{
								"id":   int64(in.Value("id").(float64)),
								"book": in.Value("book").(string),
								"text": in.Value("text").(string),
							})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}, ServeOptions{}); err != nil {
			return err
		}
		return h.Serve(notebookContract, func(params *delta.JsonObject, _ data.Principal, self Self) (contracts.MembersImplementation, error) {
			book := params.Value("book").(string)
			notes := self.Get(notesContract, jsonObject())
			list := self.List("notes", []ListSource{{Query: notes.Queries("of")["book"], Args: jsonObject("book", book)}}, ListOptions{First: 10})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": list.Value()},
				Methods: map[string]contracts.MethodFunction{
					"add": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						in := args.(*delta.JsonObject)
						return notes.Call("write", jsonObject("book", book, "id", in.Value("id"), "text", in.Value("text")), ctx)
					},
				},
			}, nil
		}, ServeOptions{})
	})

	st := memoryStore(t)
	serverErrs, pageErrs := &hostErrors{}, &hostErrors{}
	serverAddr := Server.Address(nil)
	server := newHost(t, HostOptions{Address: &serverAddr, Principal: serverPrincipal(), Store: st, OnError: serverErrs.push})
	mustLoad(t)(server.Load([]HostFacet{{Name: "example", Facet: facet}}, background))
	defer closeHosts(t, server)
	seedNotes, err := server.Get(background, notesContract, jsonObject(), GetOptions{})
	must(t, err)
	_, err = seedNotes.Call("write", jsonObject("book", "a", "id", float64(1), "text", "first"), background)
	must(t, err)
	seedNotes.Release()

	page := newHost(t, HostOptions{Principal: ownerPrincipal(), OnError: pageErrs.push})
	mustLoad(t)(page.Load(nil, background))
	defer closeHosts(t, page)
	toPage, toServer := link.MemoryLinkPair()
	var mu sync.Mutex
	var sent []string
	spy := &ex100SpyLink{Link: toServer, codec: link.BinaryCodec, mu: &mu, sent: &sent}
	must(t, server.Accept(toPage, LinkOptions{Principal: ownerPrincipal()}, background))
	must(t, page.Connect(spy, LinkOptions{Principal: serverPrincipal()}, background))

	sentCopy := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(sent)
	}

	// 2. The page opens notebook "a" declaring the list it shows: the hold names it, and the notebook is live with its rows (one round trip).
	notebook, err := page.Hold(background, notebookContract, jsonObject("book", "a"), GetOptions{Follow: []string{"list"}})
	must(t, err)
	shown, err := notebook.Member("list").Watch(background)
	must(t, err)
	if texts := ex100RowTexts(t, shown.Value()); !slices.Equal(texts, []string{"first"}) {
		t.Fatalf("2. shown = %v, want [first]", texts)
	}
	if s := sentCopy(); slices.Contains(s, "follow") {
		t.Fatalf("2. sent = %v, want no follow message", s)
	}

	// 3. The page leaves the screen but keeps the notebook: the watch stops, the declared list stays followed; a write arrives.
	_, err = shown.Stop()
	must(t, err)
	_, err = notebook.Call("add", jsonObject("id", float64(2), "text", "second"), background)
	must(t, err)
	rhWaitFor(t, func() bool {
		v, err := notebook.Member("list").Value()
		return err == nil && slices.Equal(ex100RowTexts(t, v), []string{"second", "first"})
	})
	leftCount := len(sentCopy())

	// 4. Back: a watch starts at the rows with no message.
	back, err := notebook.Member("list").Watch(background)
	must(t, err)
	if texts := ex100RowTexts(t, back.Value()); !slices.Equal(texts, []string{"second", "first"}) {
		t.Fatalf("4. back = %v, want [second first]", texts)
	}
	if deltaSent := len(sentCopy()) - leftCount; deltaSent != 0 {
		t.Fatalf("4. messages sent = %d, want 0", deltaSent)
	}
	_, err = back.Stop()
	must(t, err)
	notebook.Release()

	// 5. Without a follow set: notebook "b" held and watched at once; the watch follows only after the first answer.
	before := len(sentCopy())
	other, err := page.Hold(background, notebookContract, jsonObject("book", "b"), GetOptions{})
	must(t, err)
	watched, err := other.Member("list").Watch(background)
	must(t, err)
	if s := sentCopy()[before:]; !slices.Contains(s, "follow") {
		t.Fatalf("5. sent = %v, want follow after hold", s)
	}
	_, err = watched.Stop()
	must(t, err)

	// 6. A name added later to a held reference (`FollowMembers`): one `follow`, the rows by their fresh start.
	before = len(sentCopy())
	lease, err := FollowMembers(other, []string{"list"})
	must(t, err)
	rhWaitFor(t, func() bool {
		v, err := other.Member("list").Value()
		return err == nil && len(v.(*delta.JsonObject).Value("rows").([]any)) == 0
	})
	if s := sentCopy()[before:]; !slices.Contains(s, "follow") {
		t.Fatalf("6. sent = %v, want follow", s)
	}
	lease()
	other.Release()
}
