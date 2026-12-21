// Package notes ports upstream apps/p4/plugins/notes (server and worker sides):
// NotesKind (p4.notes.notes), NotesStore (p4.notes.store) with SQLite tables
// p4.notes.rows and p4.notes.orders, multi-author attribution with live People
// name resolution, paginated reads with order-change cursor validation, and
// worker agent tools notes_list, notes_read, notes_write.
package notes

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the notes plugin's name prefix ("p4.notes"), matching
// apps/p4/plugins/notes/plugin.ts:7.
const PluginName = "p4.notes"

// PluginID builds a "p4.notes.<short>" identifier.
func PluginID(short string) string {
	return PluginName + "." + short
}

// NoteText bounds (apps/p4/plugins/notes/contract.ts:32).
const (
	NoteTextMin = 1
	NoteTextMax = 10_000
)

// NotesOrder is the order a notebook shows its notes in ("newest" or "oldest").
type NotesOrder string

const (
	OrderNewest NotesOrder = "newest"
	OrderOldest NotesOrder = "oldest"
)

// Valid reports whether o is "newest" or "oldest".
func (o NotesOrder) Valid() bool {
	return o == OrderNewest || o == OrderOldest
}

// Author is who wrote a note last, as readers see them: a person with their
// live name, a session's agent, or the server.
// Upstream: apps/p4/plugins/notes/contract.ts:35-39.
type Author struct {
	Kind    string `json:"kind"`              // "person", "agent", "server"
	Person  string `json:"person,omitempty"`  // set when Kind == "person"
	Name    string `json:"name,omitempty"`    // set when Kind == "person"
	Session string `json:"session,omitempty"` // set when Kind == "agent"
}

// Note is a note as readers see it.
// Upstream: apps/p4/plugins/notes/contract.ts:45.
type Note struct {
	Note      string `json:"note"`
	Text      string `json:"text"`
	WrittenAt int64  `json:"writtenAt"`
	Author    Author `json:"author"`
}

// StoredNote is a note as stored: the author as their admission Caller (person id, not name).
// Upstream: apps/p4/plugins/notes/store.ts:30.
type StoredNote struct {
	Note      string        `json:"note"`
	Text      string        `json:"text"`
	WrittenAt int64         `json:"writtenAt"`
	Author    things.Caller `json:"author"`
}

// NotesPage is a page of notes read now, in the order named.
// Upstream: apps/p4/plugins/notes/contract.ts:60.
type NotesPage struct {
	Order NotesOrder `json:"order"`
	Rows  []Note     `json:"rows"`
	Next  string     `json:"next,omitempty"`
}

// NotesListValue is the live state of a caller's loaded pages.
type NotesListValue struct {
	Rows      []Note `json:"rows"`
	MoreAfter bool   `json:"moreAfter"`
}

// Message catalog ported from apps/p4/plugins/notes/messages.ts:12-37.
const (
	MsgPlugin       = "plugin"
	MsgKindTitle    = "kindTitle"
	MsgView         = "view"
	MsgTickRead     = "tickRead"
	MsgTickWrite    = "tickWrite"
	MsgNewest       = "newest"
	MsgOldest       = "oldest"
	MsgOrder        = "order"
	MsgLoading      = "loading"
	MsgEmpty        = "empty"
	MsgMore         = "more"
	MsgNewNote      = "newNote"
	MsgAdd          = "add"
	MsgEdit         = "edit"
	MsgRemove       = "remove"
	MsgSave         = "save"
	MsgCancel       = "cancel"
	MsgByPi         = "byPi"
	MsgNoNote       = "noNote"
	MsgOrderChanged = "orderChanged"
	MsgWritten      = "written"
)

// Message builds a contracts.MessageData in the p4.notes namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// EnglishMessages holds the static English texts from apps/p4/plugins/notes/messages.ts.
var EnglishMessages = map[string]string{
	MsgPlugin:       "Notes",
	MsgKindTitle:    "Notebook",
	MsgView:         "Notes",
	MsgTickRead:     "Read",
	MsgTickWrite:    "Write",
	MsgNewest:       "Newest first",
	MsgOldest:       "Oldest first",
	MsgOrder:        "Order",
	MsgLoading:      "Loading…",
	MsgEmpty:        "No notes yet.",
	MsgMore:         "More notes",
	MsgNewNote:      "A new note",
	MsgAdd:          "Add",
	MsgEdit:         "Edit",
	MsgRemove:       "Delete",
	MsgSave:         "Save",
	MsgCancel:       "Cancel",
	MsgByPi:         "PiG Roam",
	MsgNoNote:       "This note is not here any more.",
	MsgOrderChanged: "The notebook's order changed; read it again from the start.",
}

// Shared Chord schemas for Notes contracts.
var (
	NoteIdSchema     = contracts.Str()
	NotebookIdSchema = contracts.Str()
	NoteTextSchema   = contracts.Str(contracts.Min(NoteTextMin), contracts.Max(NoteTextMax))
	NotesOrderSchema = contracts.OneOf("newest", "oldest")

	CallerSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("person")), contracts.Prop("person", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("agent")), contracts.Prop("session", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
	})

	AuthorSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("person")),
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("name", contracts.Str()),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("agent")),
			contracts.Prop("session", contracts.Str()),
		),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
	})

	NoteSchema = contracts.Obj(
		contracts.Prop("note", NoteIdSchema),
		contracts.Prop("text", contracts.Str()),
		contracts.Prop("writtenAt", contracts.Num()),
		contracts.Prop("author", AuthorSchema),
	)

	StoredNoteSchema = contracts.Obj(
		contracts.Prop("note", NoteIdSchema),
		contracts.Prop("text", contracts.Str()),
		contracts.Prop("writtenAt", contracts.Num()),
		contracts.Prop("author", CallerSchema),
	)

	NotesPageSchema = contracts.Obj(
		contracts.Prop("order", NotesOrderSchema),
		contracts.Prop("rows", contracts.Arr(NoteSchema)),
		contracts.Prop("next", contracts.Opt(contracts.Str())),
	)
)

// NotesViewID is the notes kind's single view ("p4.notes.notes").
const NotesViewID = "p4.notes.notes"

// Tick names for NotesKind.
const (
	TickRead  = "read"
	TickWrite = "write"
)

// NotesKind is the `p4.notes.notes` ThingKind (apps/p4/plugins/notes/contract.ts:68-105).
var NotesKind = mustDefineNotesKind()

func mustDefineNotesKind() *things.ThingKind {
	inputSchema := contracts.Obj(contracts.Prop("text", contracts.Opt(NoteTextSchema)))
	k, err := things.DefineThing(PluginID("notes"), things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersAnyone,
		Views:   []string{NotesViewID},
		State: map[string]contracts.Schema{
			"order": NotesOrderSchema,
			"list": contracts.Obj(
				contracts.Prop("rows", contracts.Arr(NoteSchema)),
				contracts.Prop("moreAfter", contracts.Bool()),
			),
		},
		Methods: map[string]*contracts.Method{
			"more": contracts.NewMethod(),
			"page": contracts.NewMethod(
				contracts.Obj(contracts.Prop("after", contracts.Opt(contracts.Str()))),
				NotesPageSchema,
			),
			"add": contracts.NewMethod(
				contracts.Obj(contracts.Prop("text", NoteTextSchema)),
				NoteIdSchema,
			),
			"edit": contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("note", NoteIdSchema),
					contracts.Prop("text", NoteTextSchema),
				),
			),
			"remove": contracts.NewMethod(
				contracts.Obj(contracts.Prop("note", NoteIdSchema)),
			),
			"setOrder": contracts.NewMethod(
				contracts.Obj(contracts.Prop("order", NotesOrderSchema)),
			),
		},
		Ticks: map[string]things.TickDeclaration{
			TickRead: {
				Label: ptrMsg(Message(MsgTickRead)),
				Gives: []string{"order", "list", "more", "page"},
			},
			TickWrite: {
				Label: ptrMsg(Message(MsgTickWrite)),
				Gives: []string{TickRead, "add", "edit", "remove", "setOrder"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{TickRead, TickWrite},
			Agents:   []string{TickRead, TickWrite},
			Guests:   []string{TickRead},
		},
		Input: &inputSchema,
	})
	if err != nil {
		panic(fmt.Sprintf("notes: define NotesKind: %v", err))
	}
	return k
}

// NotesStore is the local contract `p4.notes.store` v1 (apps/p4/plugins/notes/store.ts:36-55).
var NotesStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("notes", contracts.Queries(StoredNoteSchema, []contracts.Property{
			contracts.Prop("ofNotebook", contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
				contracts.Prop("order", NotesOrderSchema),
			)),
		})),
		contracts.Mem("orders", contracts.Queries(
			contracts.Obj(contracts.Prop("order", NotesOrderSchema)),
			[]contracts.Property{
				contracts.Prop("ofNotebook", contracts.Obj(
					contracts.Prop("notebook", NotebookIdSchema),
				)),
			},
		)),
		contracts.Mem("add", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
				contracts.Prop("text", NoteTextSchema),
				contracts.Prop("author", CallerSchema),
			),
			NoteIdSchema,
		)),
		contracts.Mem("edit", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
				contracts.Prop("note", NoteIdSchema),
				contracts.Prop("text", NoteTextSchema),
				contracts.Prop("author", CallerSchema),
			),
		)),
		contracts.Mem("remove", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
				contracts.Prop("note", NoteIdSchema),
			),
		)),
		contracts.Mem("setOrder", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
				contracts.Prop("order", NotesOrderSchema),
			),
		)),
		contracts.Mem("clear", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("notebook", NotebookIdSchema),
			),
		)),
	},
})

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("notes: define local contract %s: %v", name, err))
	}
	return c
}

func ptrMsg(m contracts.MessageData) *contracts.MessageData { return &m }
