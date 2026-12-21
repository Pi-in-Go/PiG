package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/google/uuid"
)

// Persisted Chord tables and documents matching upstream apps/p4/plugins/backup/store.ts
// and apps/p4/plugins/backup/catch-up.ts.
var (
	// SettingsDocument is persisted document `p4.backup.settings` ({enabled: bool}, initial false, checkpoint every write).
	// Upstream: apps/p4/plugins/backup/store.ts:87-94.
	SettingsDocument = mustDefineDocument(PluginID("settings"), documents.DocumentOptions{
		Schema:         contracts.Obj(contracts.Prop("enabled", contracts.Bool())),
		Version:        1,
		Initial:        func() *delta.JsonObject { return delta.JsonObjectOf("enabled", false) },
		Persist:        true,
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
	})

	// CountsDocument is persisted document `p4.backup.counts` ({synced, retrying, paused, stopped}).
	// Upstream: apps/p4/plugins/backup/store.ts:130-137.
	CountsDocument = mustDefineDocument(PluginID("counts"), documents.DocumentOptions{
		Schema:  CountsSchema,
		Version: 1,
		Initial: func() *delta.JsonObject {
			return delta.JsonObjectOf("synced", 0, "retrying", 0, "paused", 0, "stopped", 0)
		},
		Persist:        true,
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
	})
	// TargetTable is SQLite table `p4.backup.target` (key: [slot]; columns: slot, target, type, settings JSON).
	// Upstream: apps/p4/plugins/backup/store.ts:103-107.
	TargetTable = mustDefineTable(PluginID("target"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("slot", store.Str()),
			store.Col("target", store.Str()),
			store.Col("type", store.Str()),
			store.Col("settings", store.Json(contracts.Unknown(), store.JsonColumnOptions{Version: 1})),
		},
		Key: []string{"slot"},
	})

	// SessionsTable is SQLite table `p4.backup.sessions`
	// (key: [session]; index by_state: [kind, changedAt]; columns: session, kind, state JSON, changedAt).
	// Upstream: apps/p4/plugins/backup/store.ts:118-123.
	SessionsTable = mustDefineTable(PluginID("sessions"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("session", store.Str()),
			store.Col("kind", store.Str()),
			store.Col("state", store.Opt(store.Json(BackupStateSchema, store.JsonColumnOptions{Version: 1}))),
			store.Col("changedAt", store.Int()),
		},
		Key: []string{"session"},
		Indexes: store.IndexRecords{
			{Name: "by_state", Columns: []string{"kind", "changedAt"}},
		},
	})

	// CaughtUpTable is SQLite table `p4.backup.caught-up`
	// (key: [session]; columns: session, target, done, failures, firstFailedAt, retryAt, givenUp).
	// Upstream: apps/p4/plugins/backup/catch-up.ts:114-126.
	CaughtUpTable = mustDefineTable(PluginID("caught-up"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("session", store.Str()),
			store.Col("target", store.Str()),
			store.Col("done", store.Bool()),
			store.Col("failures", store.Int()),
			store.Col("firstFailedAt", store.Int()),
			store.Col("retryAt", store.Int()),
			store.Col("givenUp", store.Bool()),
		},
		Key: []string{"session"},
	})
)

const targetSlotPI = "pi"

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("backup: define table %s: %v", name, err))
	}
	return def
}

func mustDefineDocument(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("backup: define document %s: %v", name, err))
	}
	return def
}

// StoreOptions configures ServeBackupStore.
type StoreOptions struct {
	Targets       *TargetRegistry
	SessionExists func(ctx context.Context, session string) (bool, error)
	Now           func() int64
}

// ServeBackupStore serves the `p4.backup.store` local contract on host.
// Upstream: apps/p4/plugins/backup/store.ts:140-272.
func ServeBackupStore(h host.FacetHost, opts StoreOptions) error {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	targetsReg := opts.Targets
	if targetsReg == nil {
		targetsReg = NewTargetRegistry()
	}

	return h.Serve(
		BackupStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			settingsDoc := self.Document(SettingsDocument).(*documents.Singleton)
			countsDoc := self.Document(CountsDocument).(*documents.Singleton)
			targetRows := self.Table(TargetTable)
			sessionRows := self.Table(SessionsTable)

			targetQuery := self.Query(
				targetRows,
				store.NewQuery(TargetTable).Where(func(r, _ store.ColumnRefs) store.Condition {
					return store.Eq(r["slot"], targetSlotPI)
				}),
				1,
			)

			enabledW := self.Derive(
				[]any{settingsDoc},
				func(vals []any) (delta.JsonValue, error) {
					if obj, ok := vals[0].(*delta.JsonObject); ok && obj != nil {
						if b, ok := obj.Value("enabled").(bool); ok {
							return b, nil
						}
					}
					return false, nil
				},
			)

			targetW := self.Derive(
				[]any{targetQuery},
				func(vals []any) (delta.JsonValue, error) {
					if arr, ok := vals[0].([]any); ok && len(arr) > 0 {
						if r, ok := arr[0].(*delta.JsonObject); ok && r != nil {
							return delta.JsonObjectOf(
								"target", jsonString(r, "target"),
								"type", jsonString(r, "type"),
								"settings", r.Value("settings"),
							), nil
						}
					}
					return nil, nil
				},
			)

			statesQueries := self.Queries(
				sessionRows,
				host.QueriesOptions{
					Reads: []string{"session", "state", "changedAt"},
					Map: func(r store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"session", rowString(r, "session"),
							"state", r["state"],
							"changedAt", rowInt64(r, "changedAt"),
						), nil
					},
				},
				map[string]host.QueryBuilder{
					"one": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							return store.NewQuery(SessionsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.And(
										store.Eq(r["session"], jsonString(a, "session")),
										store.Ne(r["kind"], "none"),
									)
								})
						},
					},
					"inState": {
						Build: func(args delta.JsonValue) *store.Query {
							a, _ := args.(*delta.JsonObject)
							return store.NewQuery(SessionsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.Eq(r["kind"], jsonString(a, "state"))
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["changedAt"] }, "asc")
						},
					},
				},
			)

			forget := func(ctx context.Context, session string) error {
				_, err := self.Tx(func(tx documents.Tx) (any, error) {
					row, err := tx.Get(sessionRows, map[string]any{"session": session})
					if err != nil || row == nil {
						return nil, err
					}
					if err := tx.Delete(sessionRows, map[string]any{"session": session}); err != nil {
						return nil, err
					}
					prevKind := StateKind(rowString(row, "kind"))
					if prevKind.Valid() {
						draft, err := tx.Draft(countsDoc)
						if err != nil {
							return nil, err
						}
						recountDraft(draft, prevKind, "")
					}
					return nil, nil
				}, ctx)
				return err
			}
			countsW := self.Derive([]any{countsDoc}, func(vals []any) (delta.JsonValue, error) {
				return vals[0], nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"enabled": enabledW,
					"target":  targetW,
					"counts":  countsW,
				},
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"states": statesQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"setEnabled": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						on, ok := args.(bool)
						if !ok {
							return nil, data.Invalid("args", "backup: setEnabled requires bool")
						}
						_, err := settingsDoc.Change(ctx, func(draft *delta.Object) (any, error) {
							draft.Set("enabled", on)
							return nil, nil
						})
						return nil, err
					},
					"setTarget": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						if args == nil {
							_, err := self.Tx(func(tx documents.Tx) (any, error) {
								return nil, tx.Delete(targetRows, map[string]any{"slot": targetSlotPI})
							}, ctx)
							return nil, err
						}
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: setTarget requires TargetChoice or null")
						}
						choice := TargetChoice{
							Type:     jsonString(obj, "type"),
							Settings: deltaToGoValue(obj.Value("settings")),
						}
						opened, err := targetsReg.OpenChoice(ctx, choice)
						if err != nil {
							return nil, err
						}
						if opened.Kind != "open" {
							code := ErrInvalidTarget
							if opened.Kind == "unreachable" {
								code = ErrUnreachable
							}
							return nil, data.NewPluginError(code, "backup: target could not be opened", messageToJSON(*opened.Message))
						}
						_ = opened.Target.Close(ctx)

						targetType, _ := targetsReg.Get(choice.Type)
						_, err = self.Tx(func(tx documents.Tx) (any, error) {
							prev, err := tx.Get(targetRows, map[string]any{"slot": targetSlotPI})
							if err != nil {
								return nil, err
							}
							var targetID BackupTargetID
							if prev != nil && rowString(prev, "type") == choice.Type &&
								targetType.SamePlace != nil && targetType.SamePlace(deltaToGoValue(prev["settings"]), choice.Settings) {
								targetID = BackupTargetID(rowString(prev, "target"))
							} else {
								targetID = BackupTargetID(uuid.NewString())
							}
							return nil, tx.Put(targetRows, map[string]any{
								"slot":     targetSlotPI,
								"target":   string(targetID),
								"type":     choice.Type,
								"settings": obj.Value("settings"),
							})
						}, ctx)
						return nil, err
					},
					"report": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: report requires object arguments")
						}
						session := jsonString(obj, "session")
						statusObj, _ := obj.Value("status").(*delta.JsonObject)
						if statusObj == nil {
							return nil, data.Invalid("args", "backup: report missing status")
						}
						stateObj, _ := statusObj.Value("state").(*delta.JsonObject)
						if stateObj == nil {
							return nil, data.Invalid("args", "backup: report missing status.state")
						}
						kindStr := jsonString(stateObj, "kind")
						if kindStr == "uploading" {
							return nil, nil
						}
						newState := decodeBackupState(stateObj)
						if !newState.Kind.Valid() {
							return nil, data.Invalid("args", fmt.Sprintf("backup: invalid state kind %q", kindStr))
						}
						if opts.SessionExists != nil {
							exists, err := opts.SessionExists(ctx, session)
							if err != nil {
								return nil, err
							}
							if !exists {
								return nil, forget(ctx, session)
							}
						}
						now := nowFn()
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							prev, err := tx.Get(sessionRows, map[string]any{"session": session})
							if err != nil {
								return nil, err
							}
							var prevKind StateKind
							var prevState *BackupState
							if prev != nil {
								pk := StateKind(rowString(prev, "kind"))
								if pk.Valid() {
									prevKind = pk
									if so, ok := prev["state"].(*delta.JsonObject); ok && so != nil {
										ps := decodeBackupState(so)
										prevState = &ps
									}
								}
							}
							if prevState != nil && sameBackupState(*prevState, newState) {
								return nil, nil
							}
							changedAt := now
							if prev != nil && prevKind == newState.Kind {
								changedAt = rowInt64(prev, "changedAt")
							}
							if err := tx.Put(sessionRows, map[string]any{
								"session":   session,
								"kind":      string(newState.Kind),
								"state":     stateObj,
								"changedAt": changedAt,
							}); err != nil {
								return nil, err
							}
							if prevKind != newState.Kind {
								draft, err := tx.Draft(countsDoc)
								if err != nil {
									return nil, err
								}
								recountDraft(draft, prevKind, newState.Kind)
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"has": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return false, data.Invalid("args", "backup: has requires object arguments")
						}
						session := jsonString(obj, "session")
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(sessionRows, map[string]any{"session": session})
							return row != nil, err
						}, ctx)
						if err != nil {
							return false, err
						}
						return res.(bool), nil
					},
					"track": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: track requires object arguments")
						}
						session := jsonString(obj, "session")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(sessionRows, map[string]any{"session": session})
							if err != nil || row != nil {
								return nil, err
							}
							return nil, tx.Put(sessionRows, map[string]any{
								"session":   session,
								"kind":      "none",
								"changedAt": int64(0),
							})
						}, ctx)
						return nil, err
					},
					"forget": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: forget requires object arguments")
						}
						return nil, forget(ctx, jsonString(obj, "session"))
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func sameBackupState(a, b BackupState) bool {
	return a.Kind == b.Kind && a.Reason == b.Reason && a.Error == b.Error
}

func recountDraft(counts *delta.Object, from, to StateKind) {
	if from.Valid() {
		cur := anyInt64(counts.Get(string(from)))
		if cur > 0 {
			counts.Set(string(from), int(cur-1))
		}
	}
	if to.Valid() {
		cur := anyInt64(counts.Get(string(to)))
		counts.Set(string(to), int(cur+1))
	}
}

func anyInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		x, _ := n.Int64()
		return x
	default:
		return 0
	}
}

// StoreClient wraps a *host.Reference to BackupStore with typed Go helpers.
type StoreClient struct {
	ref *host.Reference
}

// NewStoreClient wraps a *host.Reference obtained from host.Get(ctx, BackupStore, ...).
func NewStoreClient(ref *host.Reference) *StoreClient {
	return &StoreClient{ref: ref}
}

func (c *StoreClient) Ref() *host.Reference { return c.ref }

func (c *StoreClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Enabled returns the current enabled flag.
func (c *StoreClient) Enabled() bool {
	m := c.ref.Member("enabled")
	if m == nil {
		return false
	}
	v, err := m.Value()
	if err != nil {
		return false
	}
	b, _ := v.(bool)
	return b
}

// SetEnabled sets the backup enabled flag.
func (c *StoreClient) SetEnabled(ctx context.Context, on bool) error {
	_, err := c.ref.Call("setEnabled", on, ctx)
	return err
}

// Target returns the currently chosen target, or nil if none is set.
func (c *StoreClient) Target() *ChosenTarget {
	m := c.ref.Member("target")
	if m == nil {
		return nil
	}
	v, err := m.Value()
	if err != nil {
		return nil
	}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	return &ChosenTarget{
		Target:   BackupTargetID(jsonString(obj, "target")),
		Type:     jsonString(obj, "type"),
		Settings: deltaToGoValue(obj.Value("settings")),
	}
}

// SetTarget validates and sets the backup target (or clears it when choice is nil).
func (c *StoreClient) SetTarget(ctx context.Context, choice *TargetChoice) error {
	if choice == nil {
		_, err := c.ref.Call("setTarget", nil, ctx)
		return err
	}
	_, err := c.ref.Call("setTarget", delta.JsonObjectOf(
		"type", choice.Type,
		"settings", goValueToDelta(choice.Settings),
	), ctx)
	return err
}

// Counts returns the current session counts per state.
func (c *StoreClient) Counts() Counts {
	m := c.ref.Member("counts")
	if m == nil {
		return Counts{}
	}
	v, err := m.Value()
	if err != nil {
		return Counts{}
	}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return Counts{}
	}
	return Counts{
		Synced:   int(jsonInt64(obj, "synced")),
		Retrying: int(jsonInt64(obj, "retrying")),
		Paused:   int(jsonInt64(obj, "paused")),
		Stopped:  int(jsonInt64(obj, "stopped")),
	}
}

// Report records a session's reported BackupStatus.
func (c *StoreClient) Report(ctx context.Context, session string, status BackupStatus) error {
	_, err := c.ref.Call("report", delta.JsonObjectOf(
		"session", session,
		"status", encodeBackupStatus(status),
	), ctx)
	return err
}

// Has reports whether session has a tracking row in BackupStore.
func (c *StoreClient) Has(ctx context.Context, session string) (bool, error) {
	res, err := c.ref.Call("has", delta.JsonObjectOf("session", session), ctx)
	if err != nil {
		return false, err
	}
	b, _ := res.(bool)
	return b, nil
}

// Track inserts an initial untyped tracking row for session if none exists.
func (c *StoreClient) Track(ctx context.Context, session string) error {
	_, err := c.ref.Call("track", delta.JsonObjectOf("session", session), ctx)
	return err
}

// Forget removes session's row and decrements its count. Idempotent.
func (c *StoreClient) Forget(ctx context.Context, session string) error {
	_, err := c.ref.Call("forget", delta.JsonObjectOf("session", session), ctx)
	return err
}

// StateOne returns a session's stored SessionBackupRow, or nil if none.
func (c *StoreClient) StateOne(ctx context.Context, session string) (*SessionBackupRow, error) {
	q := c.ref.Queries("states")["one"]
	page, err := q.Page(delta.JsonObjectOf("session", session), 1, ctx, contracts.QueryPageOptions{})
	if err != nil || len(page.Items) == 0 {
		return nil, err
	}
	row := decodeSessionBackupRow(page.Items[0])
	return &row, nil
}

// StatesInState pages sessions in state kind, oldest changedAt first.
func (c *StoreClient) StatesInState(ctx context.Context, kind StateKind, limit int, after string) ([]SessionBackupRow, string, error) {
	q := c.ref.Queries("states")["inState"]
	var opts contracts.QueryPageOptions
	if after != "" {
		opts.After = &after
	}
	page, err := q.Page(delta.JsonObjectOf("state", string(kind)), int64(limit), ctx, opts)
	if err != nil {
		return nil, "", err
	}
	out := make([]SessionBackupRow, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, decodeSessionBackupRow(item))
	}
	next := ""
	if page.Next != nil {
		next = *page.Next
	}
	return out, next, nil
}

// ServeDevice serves `p4.backup.device` (`BackupDevice`) on host.
// Upstream: apps/p4/plugins/backup/device.ts:22-32.
func ServeDevice(h host.FacetHost, dataDir string) error {
	return h.Serve(
		BackupDevice,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			dev := self.Writable("")
			self.Open(
				func(_ context.Context) (any, error) {
					id, err := ReadOrCreateDeviceID(dataDir)
					if err != nil {
						return nil, err
					}
					dev.Set(string(id))
					return nil, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error { return nil },
			)
			devW := self.Derive([]any{dev}, func(vals []any) (delta.JsonValue, error) {
				s, _ := vals[0].(string)
				return s, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"device": devW,
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func messageToJSON(m contracts.MessageData) *delta.JsonObject {
	return delta.JsonObjectOf("message", delta.JsonObjectOf(
		"namespace", m.Namespace,
		"key", m.Key,
		"params", m.Params,
	))
}

func encodeBackupStatus(s BackupStatus) *delta.JsonObject {
	stateKV := []any{"kind", s.State.Kind}
	if s.State.Reason != "" {
		stateKV = append(stateKV, "reason", s.State.Reason)
	}
	if s.State.Error != "" {
		stateKV = append(stateKV, "error", s.State.Error)
	}
	kv := []any{
		"state", delta.JsonObjectOf(stateKV...),
		"reportedAt", s.ReportedAt,
	}
	if s.SyncedHead != nil {
		kv = append(kv, "syncedHead", *s.SyncedHead)
	}
	return delta.JsonObjectOf(kv...)
}

func decodeBackupState(obj *delta.JsonObject) BackupState {
	if obj == nil {
		return BackupState{}
	}
	return BackupState{
		Kind:   StateKind(jsonString(obj, "kind")),
		Reason: jsonString(obj, "reason"),
		Error:  jsonString(obj, "error"),
	}
}

func decodeSessionBackupRow(v any) SessionBackupRow {
	obj, _ := v.(*delta.JsonObject)
	stateObj, _ := obj.Value("state").(*delta.JsonObject)
	return SessionBackupRow{
		Session:   jsonString(obj, "session"),
		State:     decodeBackupState(stateObj),
		ChangedAt: jsonInt64(obj, "changedAt"),
	}
}

func deltaToGoValue(v any) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		m := make(map[string]any, x.Len())
		for _, k := range x.Keys() {
			m[k] = deltaToGoValue(x.Value(k))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = deltaToGoValue(elem)
		}
		return out
	default:
		return v
	}
}

func goValueToDelta(v any) any {
	switch x := v.(type) {
	case FolderSettings:
		return delta.JsonObjectOf("machine", x.Machine, "path", x.Path)
	case *FolderSettings:
		if x == nil {
			return nil
		}
		return delta.JsonObjectOf("machine", x.Machine, "path", x.Path)
	case map[string]any:
		obj := delta.NewJsonObject(len(x))
		for k, val := range x {
			obj.Set(k, goValueToDelta(val))
		}
		return obj
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = goValueToDelta(elem)
		}
		return out
	default:
		return v
	}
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
