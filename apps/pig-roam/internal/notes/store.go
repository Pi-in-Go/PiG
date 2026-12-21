package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/google/uuid"
)

// RowsTable is the Chord SQLite table `p4.notes.rows` v1
// (key: [notebook, note]; index by_time: [notebook, writtenAt]).
// Upstream: apps/p4/plugins/notes/store.ts:58-69.
var RowsTable = mustDefineTable(PluginID("rows"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("notebook", store.Str()),
		store.Col("note", store.Str()),
		store.Col("text", store.Str()),
		store.Col("writtenAt", store.Int()),
		store.Col("author", store.Json(CallerSchema, store.JsonColumnOptions{Version: 1})),
	},
	Key: []string{"notebook", "note"},
	Indexes: store.IndexRecords{
		{Name: "by_time", Columns: []string{"notebook", "writtenAt"}},
	},
})

// OrdersTable is the Chord SQLite table `p4.notes.orders` v1
// (key: [notebook]; columns: notebook, order JSON).
// Upstream: apps/p4/plugins/notes/store.ts:72-76.
var OrdersTable = mustDefineTable(PluginID("orders"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("notebook", store.Str()),
		store.Col("order", store.Json(NotesOrderSchema, store.JsonColumnOptions{Version: 1})),
	},
	Key: []string{"notebook"},
})

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("notes: define table %s: %v", name, err))
	}
	return def
}

// StoreOptions configures ServeStore.
type StoreOptions struct {
	// Now returns epoch ms; defaults to time.Now().UnixMilli().
	Now func() int64
}

// ServeStore serves `NotesStore` (`p4.notes.store`) on host.
// Upstream: apps/p4/plugins/notes/store.ts:79-155.
func ServeStore(h host.FacetHost, opts ...StoreOptions) error {
	nowFn := func() int64 { return time.Now().UnixMilli() }
	if len(opts) > 0 && opts[0].Now != nil {
		nowFn = opts[0].Now
	}
	return h.Serve(
		NotesStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			rows := self.Table(RowsTable)
			orders := self.Table(OrdersTable)

			nextAt := func(tx documents.Tx, notebook string) (int64, error) {
				q := store.NewQuery(RowsTable).
					Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["notebook"], notebook) }).
					OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["writtenAt"] }, "desc")
				page, err := tx.Page(rows, q, 1)
				if err != nil {
					return 0, err
				}
				var newest int64
				if len(page.Items) > 0 {
					newest = rowInt64(page.Items[0], "writtenAt")
				}
				after := newest + 1
				now := nowFn()
				if now > after {
					return now, nil
				}
				return after, nil
			}

			notesQueries := self.Queries(
				rows,
				host.QueriesOptions{
					Reads: []string{"note", "text", "writtenAt", "author"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"note", rowString(r, "note"),
							"text", rowString(r, "text"),
							"writtenAt", rowInt64(r, "writtenAt"),
							"author", r["author"],
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"ofNotebook": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							notebook := jsonString(a, "notebook")
							order := NotesOrder(jsonString(a, "order"))
							dir := "desc"
							if order == OrderOldest {
								dir = "asc"
							}
							return store.NewQuery(RowsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["notebook"], notebook) }).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["writtenAt"] }, dir)
						},
					},
				},
			)

			ordersQueries := self.Queries(
				orders,
				host.QueriesOptions{
					Reads: []string{"order"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf("order", r["order"]), nil
					},
				},
				map[string]host.QueryBuilder{
					"ofNotebook": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							notebook := jsonString(a, "notebook")
							return store.NewQuery(OrdersTable).
								Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["notebook"], notebook) })
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"notes":  notesQueries,
					"orders": ordersQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"add": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "notes: add requires object arguments")
						}
						notebook := jsonString(obj, "notebook")
						text := jsonString(obj, "text")
						if err := validateNoteText(text); err != nil {
							return nil, err
						}
						author := obj.Value("author")
						noteID := uuid.NewString()
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							writtenAt, err := nextAt(tx, notebook)
							if err != nil {
								return nil, err
							}
							return nil, tx.Put(rows, map[string]any{
								"notebook":  notebook,
								"note":      noteID,
								"text":      text,
								"writtenAt": writtenAt,
								"author":    author,
							})
						}, ctx)
						if err != nil {
							return nil, err
						}
						return noteID, nil
					},
					"edit": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "notes: edit requires object arguments")
						}
						notebook := jsonString(obj, "notebook")
						noteID := jsonString(obj, "note")
						text := jsonString(obj, "text")
						if err := validateNoteText(text); err != nil {
							return nil, err
						}
						author := obj.Value("author")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							existing, err := tx.Get(rows, map[string]any{"notebook": notebook, "note": noteID})
							if err != nil {
								return nil, err
							}
							if existing == nil {
								return nil, noNoteError(notebook, noteID)
							}
							writtenAt, err := nextAt(tx, notebook)
							if err != nil {
								return nil, err
							}
							return nil, tx.Update(rows,
								map[string]any{"notebook": notebook, "note": noteID},
								map[string]any{"text": text, "writtenAt": writtenAt, "author": author},
							)
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "notes: remove requires object arguments")
						}
						notebook := jsonString(obj, "notebook")
						noteID := jsonString(obj, "note")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							existing, err := tx.Get(rows, map[string]any{"notebook": notebook, "note": noteID})
							if err != nil {
								return nil, err
							}
							if existing == nil {
								return nil, noNoteError(notebook, noteID)
							}
							return nil, tx.Delete(rows, map[string]any{"notebook": notebook, "note": noteID})
						}, ctx)
						return nil, err
					},
					"setOrder": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "notes: setOrder requires object arguments")
						}
						notebook := jsonString(obj, "notebook")
						order := NotesOrder(jsonString(obj, "order"))
						if !order.Valid() {
							return nil, data.Invalid("args", fmt.Sprintf("notes: invalid order %q", order))
						}
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(orders, map[string]any{"notebook": notebook, "order": string(order)})
						}, ctx)
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "notes: clear requires object arguments")
						}
						notebook := jsonString(obj, "notebook")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							if err := tx.DeleteWhere(rows, func(r store.ColumnRefs) store.Condition {
								return store.Eq(r["notebook"], notebook)
							}); err != nil {
								return nil, err
							}
							return nil, tx.Delete(orders, map[string]any{"notebook": notebook})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func validateNoteText(text string) error {
	if len(text) < NoteTextMin || len(text) > NoteTextMax {
		return data.Invalid("args", fmt.Sprintf("notes: text length %d out of bounds [%d..%d]", len(text), NoteTextMin, NoteTextMax))
	}
	return nil
}

// noNoteError returns the upstream invalid("args", ...) refusal with MsgNoNote.
// Upstream: apps/p4/plugins/notes/store.ts:158-160.
func noNoteError(notebook, note string) error {
	return data.Invalid("args", fmt.Sprintf("notes: %s has no note %s", notebook, note), messageToJSON(Message(MsgNoNote)))
}

// StoreClient wraps a Chord *host.Reference to NotesStore with typed Go helpers.
type StoreClient struct {
	ref *host.Reference
}

// NewStoreClient wraps a *host.Reference obtained from host.Get(ctx, NotesStore, ...).
func NewStoreClient(ref *host.Reference) *StoreClient {
	return &StoreClient{ref: ref}
}

// Ref returns the underlying Chord reference.
func (c *StoreClient) Ref() *host.Reference { return c.ref }

// Release releases the underlying Chord reference.
func (c *StoreClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Add adds a note to notebook and returns its generated note ID.
func (c *StoreClient) Add(ctx context.Context, notebook, text string, author things.Caller) (string, error) {
	res, err := c.ref.Call("add", delta.JsonObjectOf(
		"notebook", notebook,
		"text", text,
		"author", callerToJSON(author),
	), ctx)
	if err != nil {
		return "", err
	}
	s, _ := res.(string)
	return s, nil
}

// Edit replaces a note's text and updates its writtenAt and author.
func (c *StoreClient) Edit(ctx context.Context, notebook, noteID, text string, author things.Caller) error {
	_, err := c.ref.Call("edit", delta.JsonObjectOf(
		"notebook", notebook,
		"note", noteID,
		"text", text,
		"author", callerToJSON(author),
	), ctx)
	return err
}

// Remove deletes a note from notebook.
func (c *StoreClient) Remove(ctx context.Context, notebook, noteID string) error {
	_, err := c.ref.Call("remove", delta.JsonObjectOf(
		"notebook", notebook,
		"note", noteID,
	), ctx)
	return err
}

// SetOrder sets notebook's display order.
func (c *StoreClient) SetOrder(ctx context.Context, notebook string, order NotesOrder) error {
	_, err := c.ref.Call("setOrder", delta.JsonObjectOf(
		"notebook", notebook,
		"order", string(order),
	), ctx)
	return err
}

// Clear deletes all notes and the order row for notebook. Safe to repeat.
func (c *StoreClient) Clear(ctx context.Context, notebook string) error {
	_, err := c.ref.Call("clear", delta.JsonObjectOf("notebook", notebook), ctx)
	return err
}

// OrderOf reads notebook's stored order, defaulting to OrderNewest when unset.
func (c *StoreClient) OrderOf(ctx context.Context, notebook string) (NotesOrder, error) {
	q := c.ref.Queries("orders")["ofNotebook"]
	page, err := q.Page(delta.JsonObjectOf("notebook", notebook), 1, ctx, contracts.QueryPageOptions{})
	if err != nil {
		return "", err
	}
	if len(page.Items) == 0 {
		return OrderNewest, nil
	}
	if obj, ok := page.Items[0].(*delta.JsonObject); ok {
		if ord := NotesOrder(jsonString(obj, "order")); ord.Valid() {
			return ord, nil
		}
	}
	return OrderNewest, nil
}

// NotesPage reads a raw page of StoredNotes for notebook in order.
func (c *StoreClient) NotesPage(ctx context.Context, notebook string, order NotesOrder, limit int, after string) ([]StoredNote, string, error) {
	q := c.ref.Queries("notes")["ofNotebook"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.JsonObjectOf("notebook", notebook, "order", string(order)), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	out := make([]StoredNote, 0, len(page.Items))
	for _, item := range page.Items {
		sn, err := decodeStoredNote(item)
		if err != nil {
			return nil, "", err
		}
		out = append(out, sn)
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return out, next, nil
}

func callerToJSON(c things.Caller) *delta.JsonObject {
	switch c.Kind {
	case "person":
		return delta.JsonObjectOf("kind", "person", "person", c.Person)
	case "agent":
		return delta.JsonObjectOf("kind", "agent", "session", c.Session)
	default:
		return delta.JsonObjectOf("kind", "server")
	}
}

func decodeCaller(v any) things.Caller {
	if obj, ok := v.(*delta.JsonObject); ok && obj != nil {
		kind := jsonString(obj, "kind")
		switch kind {
		case "person":
			return things.PersonCaller(jsonString(obj, "person"))
		case "agent":
			return things.AgentCaller(jsonString(obj, "session"))
		case "server":
			return things.ServerCaller()
		}
	}
	if m, ok := v.(map[string]any); ok {
		kind, _ := m["kind"].(string)
		switch kind {
		case "person":
			p, _ := m["person"].(string)
			return things.PersonCaller(p)
		case "agent":
			s, _ := m["session"].(string)
			return things.AgentCaller(s)
		case "server":
			return things.ServerCaller()
		}
	}
	return things.ServerCaller()
}

func decodeStoredNote(v any) (StoredNote, error) {
	if obj, ok := v.(*delta.JsonObject); ok && obj != nil {
		return StoredNote{
			Note:      jsonString(obj, "note"),
			Text:      jsonString(obj, "text"),
			WrittenAt: jsonInt64(obj, "writtenAt"),
			Author:    decodeCaller(obj.Value("author")),
		}, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return StoredNote{}, err
	}
	var sn StoredNote
	if err := json.Unmarshal(raw, &sn); err != nil {
		return StoredNote{}, err
	}
	return sn, nil
}

func rowString(r store.Row, key string) string {
	v, _ := r[key].(string)
	return v
}

func rowInt64(r store.Row, key string) int64 {
	switch n := r[key].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		v, _ := n.Int64()
		return v
	default:
		return 0
	}
}

func jsonString(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	v, _ := obj.Value(key).(string)
	return v
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	switch n := obj.Value(key).(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		v, _ := n.Int64()
		return v
	default:
		return 0
	}
}

func messageToJSON(m contracts.MessageData) *delta.JsonObject {
	return delta.JsonObjectOf("message", delta.JsonObjectOf(
		"namespace", m.Namespace,
		"key", m.Key,
		"params", m.Params,
	))
}
