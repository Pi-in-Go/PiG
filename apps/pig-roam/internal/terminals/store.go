package terminals

// The terminals store on the server (TerminalsStore): every session's
// terminals, keyed by (session, terminal), with their number in the session,
// name, location, opener, opening time, the machine's id of their kept terminal,
// their program's run and the agents' read cursor; and the agents' keyed calls,
// so a replayed tool call is done once. Ports apps/p4/plugins/terminals/store.ts.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// CallsKeptMs is how long the agents' keyed calls are remembered (24h).
const CallsKeptMs int64 = 24 * 60 * 60 * 1000

// StoredTerminal is a terminal as the host reads it: its row plus kept id and readAt cursor.
type StoredTerminal struct {
	Session  base.SessionId   `json:"session"`
	Terminal TerminalId       `json:"terminal"`
	Number   int              `json:"number"`
	Name     string           `json:"name"`
	Location harness.Location `json:"location"`
	Opener   things.Caller    `json:"opener"`
	OpenedAt base.EpochMs     `json:"openedAt"`
	Run      TerminalRun      `json:"run"`
	Kept     string           `json:"kept"`
	ReadAt   int              `json:"readAt"`
}

// TerminalRowView projects StoredTerminal onto TerminalRow.
func (s StoredTerminal) TerminalRowView() TerminalRow {
	return TerminalRow{
		Terminal: s.Terminal,
		Number:   s.Number,
		Name:     s.Name,
		Location: s.Location,
		Opener:   s.Opener,
		OpenedAt: s.OpenedAt,
		Run:      s.Run,
	}
}

// CallResult records what a keyed agent call did once.
type CallResult struct {
	Kind     string     `json:"kind"`             // "opened", "sent", "closed"
	Terminal TerminalId `json:"terminal"`         // all kinds
	From     int        `json:"from,omitempty"`   // "sent"
	Window   int        `json:"window,omitempty"` // "closed"
}

// CallBegun describes the store's state for a keyed agent call.
type CallBegun struct {
	Kind   string      `json:"kind"`             // "new", "begun", "done"
	Result *CallResult `json:"result,omitempty"` // "done"
}

// Schemas for TerminalsStore.
var (
	StoredTerminalSchema = contracts.Obj(
		contracts.Prop("session", contracts.Str()),
		contracts.Prop("terminal", TerminalIdSchema),
		contracts.Prop("number", contracts.Int()),
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("location", harness.LocationSchema),
		contracts.Prop("opener", CallerSchema),
		contracts.Prop("openedAt", contracts.Int(contracts.Min(0))),
		contracts.Prop("run", TerminalRunSchema),
		contracts.Prop("kept", contracts.Str()),
		contracts.Prop("readAt", contracts.Int()),
	)

	CallResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("opened")), contracts.Prop("terminal", TerminalIdSchema)),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("sent")),
			contracts.Prop("terminal", TerminalIdSchema),
			contracts.Prop("from", contracts.Int(contracts.Min(0))),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("closed")),
			contracts.Prop("window", contracts.Int()),
			contracts.Prop("terminal", TerminalIdSchema),
		),
	})

	CallBegunSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("new"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("begun"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("done")), contracts.Prop("result", CallResultSchema)),
	})
)

// TerminalsStore is the local contract `pi.terminals.store` v1.
var TerminalsStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("terminals", contracts.Queries(TerminalRowSchema, []contracts.Property{
			contracts.Prop("ofSession", contracts.Obj(contracts.Prop("session", contracts.Str()))),
		})),
		contracts.Mem("stored", contracts.Queries(StoredTerminalSchema, []contracts.Property{
			contracts.Prop("ofSession", contracts.Obj(contracts.Prop("session", contracts.Str()))),
			contracts.Prop("all", contracts.Obj()),
		})),
		contracts.Mem("insert", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("name", contracts.Str()),
				contracts.Prop("location", harness.LocationSchema),
				contracts.Prop("opener", CallerSchema),
			),
			StoredTerminalSchema,
		)),
		contracts.Mem("setKept", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("kept", contracts.Str()),
			),
		)),
		contracts.Mem("setEnded", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("exitCode", contracts.Union([]contracts.Schema{contracts.Int(), contracts.Nul()})),
			),
		)),
		contracts.Mem("rename", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("name", contracts.Union([]contracts.Schema{TerminalNameSchema, contracts.Lit("")})),
			),
		)),
		contracts.Mem("setReadAt", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
				contracts.Prop("readAt", contracts.Int(contracts.Min(0))),
			),
		)),
		contracts.Mem("remove", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("terminal", TerminalIdSchema),
			),
		)),
		contracts.Mem("clear", contracts.NewMethod(
			contracts.Obj(contracts.Prop("session", contracts.Str())),
		)),
		contracts.Mem("beginCall", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("key", CallKeySchema),
			),
			CallBegunSchema,
		)),
		contracts.Mem("endCall", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("key", CallKeySchema),
				contracts.Prop("result", CallResultSchema),
			),
		)),
		contracts.Mem("dropCall", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("key", CallKeySchema),
			),
		)),
	},
})

// TerminalsTable is the Chord SQLite table `pi.terminals.terminals` v1.
var TerminalsTable = mustDefineTable(PluginID("terminals"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("session", store.Str()),
		store.Col("terminal", store.Str()),
		store.Col("number", store.Int()),
		store.Col("name", store.Str()),
		store.Col("location", store.Json(harness.LocationSchema, store.JsonColumnOptions{Version: 1})),
		store.Col("opener", store.Json(CallerSchema, store.JsonColumnOptions{Version: 1})),
		store.Col("openedAt", store.Int()),
		store.Col("run", store.Json(TerminalRunSchema, store.JsonColumnOptions{Version: 1})),
		store.Col("kept", store.Str()),
		store.Col("readAt", store.Int()),
	},
	Key: []string{"session", "terminal"},
	Indexes: store.IndexRecords{
		{Name: "by_opened", Columns: []string{"session", "openedAt"}},
	},
})

// CallsTable is the Chord SQLite table `pi.terminals.calls` v1.
var CallsTable = mustDefineTable(PluginID("calls"), store.TableOptions{
	Version: 1,
	Columns: []store.ColumnProp{
		store.Col("session", store.Str()),
		store.Col("key", store.Str()),
		store.Col("at", store.Int()),
		store.Col("result", store.Opt(store.Json(CallResultSchema, store.JsonColumnOptions{Version: 1}))),
	},
	Key: []string{"session", "key"},
	Indexes: store.IndexRecords{
		{Name: "by_time", Columns: []string{"session", "at"}},
	},
})

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("terminals: define table %s: %v", name, err))
	}
	return def
}

// StoreOptions configures ServeStore.
type StoreOptions struct {
	Now func() base.EpochMs
}

// ServeStore serves TerminalsStore on h.
func ServeStore(h host.FacetHost, opts ...StoreOptions) error {
	nowFn := func() base.EpochMs { return base.EpochMs(time.Now().UnixMilli()) }
	if len(opts) > 0 && opts[0].Now != nil {
		nowFn = opts[0].Now
	}
	return h.Serve(
		TerminalsStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			terminals := self.Table(TerminalsTable)
			calls := self.Table(CallsTable)

			ofSession := func(session string) *store.Query {
				return store.NewQuery(TerminalsTable).
					Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["session"], session) }).
					OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["openedAt"] }, "asc")
			}

			freeNumber := func(ctx context.Context, tx documents.Tx, session string) (int, error) {
				taken := make(map[int]bool)
				it := tx.Rows(terminals, ofSession(session))
				defer it.Close()
				for {
					r, ok, err := it.Next(ctx)
					if err != nil {
						return 0, err
					}
					if !ok {
						break
					}
					taken[int(rowInt64(r, "number"))] = true
				}
				num := 1
				for taken[num] {
					num++
				}
				return num, nil
			}

			nextAt := func(tx documents.Tx, session string) (base.EpochMs, error) {
				last := store.NewQuery(TerminalsTable).
					Where(func(r, _ store.ColumnRefs) store.Condition { return store.Eq(r["session"], session) }).
					OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["openedAt"] }, "desc")
				page, err := tx.Page(terminals, last, 1)
				if err != nil {
					return 0, err
				}
				now := nowFn()
				if len(page.Items) == 0 {
					return now, nil
				}
				newest := base.EpochMs(rowInt64(page.Items[0], "openedAt"))
				if now > newest {
					return now, nil
				}
				return newest + 1, nil
			}

			terminalsQueries := self.Queries(
				terminals,
				host.QueriesOptions{
					Reads: []string{"terminal", "number", "name", "location", "opener", "openedAt", "run"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"terminal", rowString(r, "terminal"),
							"number", rowInt64(r, "number"),
							"name", rowString(r, "name"),
							"location", r["location"],
							"opener", r["opener"],
							"openedAt", rowInt64(r, "openedAt"),
							"run", r["run"],
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"ofSession": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							return ofSession(jsonString(a, "session"))
						},
					},
				},
			)

			storedQueries := self.Queries(
				terminals,
				host.QueriesOptions{
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"session", rowString(r, "session"),
							"terminal", rowString(r, "terminal"),
							"number", rowInt64(r, "number"),
							"name", rowString(r, "name"),
							"location", r["location"],
							"opener", r["opener"],
							"openedAt", rowInt64(r, "openedAt"),
							"run", r["run"],
							"kept", rowString(r, "kept"),
							"readAt", rowInt64(r, "readAt"),
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"ofSession": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							return ofSession(jsonString(a, "session"))
						},
					},
					"all": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(TerminalsTable)
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"terminals": terminalsQueries,
					"stored":    storedQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"insert": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						name := jsonString(obj, "name")
						location := obj.Value("location")
						opener := obj.Value("opener")
						out, err := self.Tx(func(tx documents.Tx) (any, error) {
							num, err := freeNumber(ctx, tx, session)
							if err != nil {
								return nil, err
							}
							openedAt, err := nextAt(tx, session)
							if err != nil {
								return nil, err
							}
							run := delta.JsonObjectOf("kind", "running")
							if err := tx.Put(terminals, map[string]any{
								"session":  session,
								"terminal": terminal,
								"number":   num,
								"name":     name,
								"location": location,
								"opener":   opener,
								"openedAt": int64(openedAt),
								"run":      run,
								"kept":     "",
								"readAt":   0,
							}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf(
								"session", session,
								"terminal", terminal,
								"number", num,
								"name", name,
								"location", location,
								"opener", opener,
								"openedAt", int64(openedAt),
								"run", run,
								"kept", "",
								"readAt", 0,
							), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return out.(delta.JsonValue), nil
					},
					"setKept": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						kept := jsonString(obj, "kept")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Update(terminals, map[string]any{"session": session, "terminal": terminal}, map[string]any{"kept": kept})
						}, ctx)
						return nil, err
					},
					"setEnded": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						exitCode := obj.Value("exitCode")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(terminals, map[string]any{"session": session, "terminal": terminal})
							if err != nil || row == nil {
								return nil, err
							}
							if runKind(row["run"]) == "running" {
								return nil, tx.Update(terminals, map[string]any{"session": session, "terminal": terminal}, map[string]any{
									"run": delta.JsonObjectOf("kind", "ended", "at", int64(nowFn()), "exitCode", exitCode),
								})
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"rename": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						name := jsonString(obj, "name")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							existing, err := tx.Get(terminals, map[string]any{"session": session, "terminal": terminal})
							if err != nil {
								return nil, err
							}
							if existing == nil {
								return nil, NoTerminalError(base.SessionId(session), TerminalId(terminal))
							}
							return nil, tx.Update(terminals, map[string]any{"session": session, "terminal": terminal}, map[string]any{"name": name})
						}, ctx)
						return nil, err
					},
					"setReadAt": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						readAt := jsonInt64(obj, "readAt")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(terminals, map[string]any{"session": session, "terminal": terminal})
							if err != nil || row == nil {
								return nil, err
							}
							if rowInt64(row, "readAt") < readAt {
								return nil, tx.Update(terminals, map[string]any{"session": session, "terminal": terminal}, map[string]any{"readAt": readAt})
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						terminal := jsonString(obj, "terminal")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Delete(terminals, map[string]any{"session": session, "terminal": terminal})
						}, ctx)
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							if err := tx.DeleteWhere(terminals, func(r store.ColumnRefs) store.Condition {
								return store.Eq(r["session"], session)
							}); err != nil {
								return nil, err
							}
							return nil, tx.DeleteWhere(calls, func(c store.ColumnRefs) store.Condition {
								return store.Eq(c["session"], session)
							})
						}, ctx)
						return nil, err
					},
					"beginCall": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						key := jsonString(obj, "key")
						out, err := self.Tx(func(tx documents.Tx) (any, error) {
							found, err := tx.Get(calls, map[string]any{"session": session, "key": key})
							if err != nil {
								return nil, err
							}
							if found != nil {
								if res := found["result"]; res != nil {
									return delta.JsonObjectOf("kind", "done", "result", res), nil
								}
								return delta.JsonObjectOf("kind", "begun"), nil
							}
							now := nowFn()
							old := int64(now) - CallsKeptMs
							if err := tx.DeleteWhere(calls, func(c store.ColumnRefs) store.Condition {
								return store.And(store.Eq(c["session"], session), store.Lt(c["at"], old))
							}); err != nil {
								return nil, err
							}
							if err := tx.Put(calls, map[string]any{
								"session": session,
								"key":     key,
								"at":      int64(now),
							}); err != nil {
								return nil, err
							}
							return delta.JsonObjectOf("kind", "new"), nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return out.(delta.JsonValue), nil
					},
					"endCall": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						key := jsonString(obj, "key")
						result := obj.Value("result")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Update(calls, map[string]any{"session": session, "key": key}, map[string]any{"result": result})
						}, ctx)
						return nil, err
					},
					"dropCall": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						session := jsonString(obj, "session")
						key := jsonString(obj, "key")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Delete(calls, map[string]any{"session": session, "key": key})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// NoTerminalError returns the upstream invalid("args", ...) refusal when a session has no terminal.
func NoTerminalError(session base.SessionId, terminal TerminalId) error {
	return data.Invalid(
		"args",
		fmt.Sprintf("terminals: session %s has no terminal %s", session, terminal),
		messageToJSON(Message("noTerminal")),
	)
}

// StoreClient wraps a Chord *host.Reference to TerminalsStore with typed Go helpers.
type StoreClient struct {
	ref *host.Reference
}

// NewStoreClient wraps a *host.Reference obtained from host.Get(ctx, TerminalsStore, ...).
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

// Insert adds a terminal to session and returns its StoredTerminal row.
func (c *StoreClient) Insert(
	ctx context.Context,
	session base.SessionId,
	terminal TerminalId,
	name string,
	location harness.Location,
	opener things.Caller,
) (StoredTerminal, error) {
	res, err := c.ref.Call("insert", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
		"name", name,
		"location", locationToJSON(location),
		"opener", callerToJSON(opener),
	), ctx)
	if err != nil {
		return StoredTerminal{}, err
	}
	return decodeStoredTerminal(res)
}

// SetKept records the machine's kept id for terminal.
func (c *StoreClient) SetKept(ctx context.Context, session base.SessionId, terminal TerminalId, kept string) error {
	_, err := c.ref.Call("setKept", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
		"kept", kept,
	), ctx)
	return err
}

// SetEnded records terminal as ended with exitCode (nil = unknown).
func (c *StoreClient) SetEnded(ctx context.Context, session base.SessionId, terminal TerminalId, exitCode *int) error {
	var codeVal any
	if exitCode != nil {
		codeVal = *exitCode
	}
	_, err := c.ref.Call("setEnded", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
		"exitCode", codeVal,
	), ctx)
	return err
}

// Rename renames terminal ("" clears the name).
func (c *StoreClient) Rename(ctx context.Context, session base.SessionId, terminal TerminalId, name string) error {
	_, err := c.ref.Call("rename", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
		"name", name,
	), ctx)
	return err
}

// SetReadAt advances the agents' read cursor of terminal to readAt (never back).
func (c *StoreClient) SetReadAt(ctx context.Context, session base.SessionId, terminal TerminalId, readAt int) error {
	_, err := c.ref.Call("setReadAt", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
		"readAt", readAt,
	), ctx)
	return err
}

// Remove deletes terminal from session. Safe to repeat.
func (c *StoreClient) Remove(ctx context.Context, session base.SessionId, terminal TerminalId) error {
	_, err := c.ref.Call("remove", delta.JsonObjectOf(
		"session", string(session),
		"terminal", string(terminal),
	), ctx)
	return err
}

// Clear deletes every terminal and keyed call of session.
func (c *StoreClient) Clear(ctx context.Context, session base.SessionId) error {
	_, err := c.ref.Call("clear", delta.JsonObjectOf("session", string(session)), ctx)
	return err
}

// BeginCall begins or checks a keyed call in session.
func (c *StoreClient) BeginCall(ctx context.Context, session base.SessionId, key string) (CallBegun, error) {
	res, err := c.ref.Call("beginCall", delta.JsonObjectOf(
		"session", string(session),
		"key", key,
	), ctx)
	if err != nil {
		return CallBegun{}, err
	}
	return decodeCallBegun(res)
}

// EndCall records the result of a keyed call.
func (c *StoreClient) EndCall(ctx context.Context, session base.SessionId, key string, result CallResult) error {
	_, err := c.ref.Call("endCall", delta.JsonObjectOf(
		"session", string(session),
		"key", key,
		"result", callResultToJSON(result),
	), ctx)
	return err
}

// DropCall forgets a failed keyed call so it may be retried.
func (c *StoreClient) DropCall(ctx context.Context, session base.SessionId, key string) error {
	_, err := c.ref.Call("dropCall", delta.JsonObjectOf(
		"session", string(session),
		"key", key,
	), ctx)
	return err
}

// TerminalsOfSession reads a page of TerminalRow for session.
func (c *StoreClient) TerminalsOfSession(ctx context.Context, session base.SessionId, limit int, after string) ([]TerminalRow, string, error) {
	q := c.ref.Queries("terminals")["ofSession"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.JsonObjectOf("session", string(session)), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	out := make([]TerminalRow, 0, len(page.Items))
	for _, item := range page.Items {
		row, err := decodeTerminalRow(item)
		if err != nil {
			return nil, "", err
		}
		out = append(out, row)
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return out, next, nil
}

// StoredOfSession reads a page of StoredTerminal for session.
func (c *StoreClient) StoredOfSession(ctx context.Context, session base.SessionId, limit int, after string) ([]StoredTerminal, string, error) {
	q := c.ref.Queries("stored")["ofSession"]
	return c.readStoredPage(q, delta.JsonObjectOf("session", string(session)), limit, after, ctx)
}

// StoredAll reads all StoredTerminal rows across sessions, paginated.
func (c *StoreClient) StoredAll(ctx context.Context, limit int, after string) ([]StoredTerminal, string, error) {
	q := c.ref.Queries("stored")["all"]
	return c.readStoredPage(q, delta.JsonObjectOf(), limit, after, ctx)
}

func (c *StoreClient) readStoredPage(
	q contracts.NamedQuery[delta.JsonValue, delta.JsonValue],
	args delta.JsonValue,
	limit int,
	after string,
	ctx context.Context,
) ([]StoredTerminal, string, error) {
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(args, int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	out := make([]StoredTerminal, 0, len(page.Items))
	for _, item := range page.Items {
		st, err := decodeStoredTerminal(item)
		if err != nil {
			return nil, "", err
		}
		out = append(out, st)
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return out, next, nil
}

func runKind(v any) string {
	switch obj := v.(type) {
	case *delta.JsonObject:
		return jsonString(obj, "kind")
	case map[string]any:
		k, _ := obj["kind"].(string)
		return k
	default:
		return ""
	}
}

func locationToJSON(loc harness.Location) *delta.JsonObject {
	return delta.JsonObjectOf("machine", string(loc.Machine), "folder", string(loc.Folder))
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

func callResultToJSON(r CallResult) *delta.JsonObject {
	switch r.Kind {
	case "opened":
		return delta.JsonObjectOf("kind", "opened", "terminal", string(r.Terminal))
	case "sent":
		return delta.JsonObjectOf("kind", "sent", "terminal", string(r.Terminal), "from", r.From)
	default:
		return delta.JsonObjectOf("kind", "closed", "window", r.Window, "terminal", string(r.Terminal))
	}
}

func decodeStoredTerminal(v any) (StoredTerminal, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return StoredTerminal{}, err
	}
	var st StoredTerminal
	if err := json.Unmarshal(raw, &st); err != nil {
		return StoredTerminal{}, err
	}
	return st, nil
}

func decodeTerminalRow(v any) (TerminalRow, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return TerminalRow{}, err
	}
	var row TerminalRow
	if err := json.Unmarshal(raw, &row); err != nil {
		return TerminalRow{}, err
	}
	return row, nil
}

func decodeCallBegun(v any) (CallBegun, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return CallBegun{}, err
	}
	var cb CallBegun
	if err := json.Unmarshal(raw, &cb); err != nil {
		return CallBegun{}, err
	}
	return cb, nil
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
