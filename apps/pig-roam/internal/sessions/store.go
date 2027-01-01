package sessions

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
)

// AgentRowSchema is the schema of one AgentStore.agents query item (store.ts:71).
var AgentRowSchema = contracts.Obj(
	contracts.Prop("agentThing", AgentThingIDSchema),
	contracts.Prop("session", SessionIDSchema),
	contracts.Prop("createdAt", EpochMsSchema),
	contracts.Prop("model", ModelChoiceOrNullSchema),
	contracts.Prop("location", LocationOrNullSchema),
	contracts.Prop("incarnation", contracts.Str()),
	contracts.Prop("seq", contracts.Int()),
	contracts.Prop("run", RunStateSchema),
	contracts.Prop("busy", contracts.Int()),
	contracts.Prop("lastMessageAt", EpochMsSchema),
	contracts.Prop("answeredAt", EpochMsSchema),
	contracts.Prop("wakeAt", EpochMsSchema),
)

// ChoiceRowSchema is the schema of one AgentStore.agentChoices / settingChoices item (store.ts:93).
var ChoiceRowSchema = contracts.Obj(
	contracts.Prop("session", SessionIDSchema),
	contracts.Prop("agentThing", AgentThingIDSchema),
	contracts.Prop("machine", contracts.Str()),
	contracts.Prop("provider", contracts.Str()),
)

// AgentStore is the local contract `p4.sessions.store` v2
// (upstream apps/p4/plugins/sessions/store.ts:104).
var AgentStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 2,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("agents", contracts.Queries(AgentRowSchema, []contracts.Property{
			contracts.Prop("one", contracts.Obj(contracts.Prop("agentThing", AgentThingIDSchema))),
			contracts.Prop("all", contracts.Obj()),
			contracts.Prop("ofSession", contracts.Obj(contracts.Prop("session", SessionIDSchema))),
			contracts.Prop("pending", contracts.Obj()),
		})),
		contracts.Mem("settings", contracts.Queries(ConversationSettingSchema, []contracts.Property{
			contracts.Prop("ofAgentThing", contracts.Obj(contracts.Prop("agentThing", AgentThingIDSchema))),
		})),
		contracts.Mem("conversations", contracts.Queries(ConversationInfoSchema, []contracts.Property{
			contracts.Prop("ofAgentThing", contracts.Obj(contracts.Prop("agentThing", AgentThingIDSchema))),
		})),
		contracts.Mem("insert", contracts.NewMethod(contracts.Obj(
			contracts.Prop("agentThing", AgentThingIDSchema),
			contracts.Prop("session", SessionIDSchema),
			contracts.Prop("model", ModelChoiceOrNullSchema),
			contracts.Prop("location", StartLocationSchema),
		))),
		contracts.Mem("remove", contracts.NewMethod(contracts.Obj(
			contracts.Prop("agentThing", AgentThingIDSchema),
		))),
		contracts.Mem("setModel", contracts.NewMethod(contracts.Obj(
			contracts.Prop("agentThing", AgentThingIDSchema),
			contracts.Prop("conversation", contracts.Opt(ConversationKeySchema)),
			contracts.Prop("model", ModelChoiceOrNullSchema),
		))),
		contracts.Mem("moveLocation", contracts.NewMethod(contracts.Obj(
			contracts.Prop("agentThing", AgentThingIDSchema),
			contracts.Prop("conversation", contracts.Opt(ConversationKeySchema)),
			contracts.Prop("location", LocationOrNullSchema),
		))),
		contracts.Mem("setCompaction", contracts.NewMethod(contracts.Obj(
			contracts.Prop("agentThing", AgentThingIDSchema),
			contracts.Prop("conversation", ConversationKeySchema),
			contracts.Prop("compaction", CompactionOrNullSchema),
		))),
		contracts.Mem("report", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("session", SessionIDSchema),
				contracts.Prop("incarnation", contracts.Str()),
				contracts.Prop("report", ReportSchema),
			),
			ReportAnswerSchema,
		)),
		contracts.Mem("agentChoices", contracts.Queries(ChoiceRowSchema, []contracts.Property{
			contracts.Prop("byMachine", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("byProvider", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("ofWorkspaces", contracts.Obj(contracts.Prop("workspaces", contracts.Arr(WorkspaceIDSchema)))),
		})),
		contracts.Mem("settingChoices", contracts.Queries(ChoiceRowSchema, []contracts.Property{
			contracts.Prop("byMachine", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("byProvider", contracts.Obj(contracts.Prop("things", contracts.Arr(ThingIDSchema)))),
			contracts.Prop("ofAgentThings", contracts.Obj(contracts.Prop("agentThings", contracts.Arr(AgentThingIDSchema)))),
		})),
	},
})

// FenceDecision is the outcome of Fence (upstream apps/p4/plugins/sessions/store.ts:524).
type FenceDecision string

const (
	FenceApply     FenceDecision = "apply"
	FenceSendWhole FenceDecision = "sendWhole"
	FenceBehind    FenceDecision = "behind"
	FenceStale     FenceDecision = "stale"
)

// Fence decides whether a report from worker `incarnation` with kind ("whole"|"changes")
// and sequence `seq` should be applied over a stored row `(rowIncarnation, rowSeq)` given
// whether `incarnation` is currently the session's active worker.
//
// Upstream: apps/p4/plugins/sessions/store.ts:524-534.
func Fence(rowIncarnation string, rowSeq int64, incarnation string, reportKind string, reportSeq int64, current bool) FenceDecision {
	if !current {
		return FenceStale
	}
	if rowIncarnation != incarnation {
		if reportKind == "whole" {
			return FenceApply
		}
		return FenceSendWhole
	}
	if reportSeq <= rowSeq {
		return FenceBehind
	}
	if reportKind == "whole" || reportSeq == rowSeq+1 {
		return FenceApply
	}
	return FenceSendWhole
}

var errStaleReport = errors.New("sessions: stale report")

// StoreDeps supplies the runtime collaborators needed by ServeStore.
type StoreDeps struct {
	// PiID returns the root Pi workspace ID (for <workRoot>/<pi>/<session>).
	PiID func() string
	// WorkRoot returns the work root directory (overrides ServerRuntime.WorkRoot when non-empty).
	WorkRoot func() string
	// CurrentWorker overrides ServerRuntime.CurrentWorker when non-nil.
	CurrentWorker func(session SessionID) (string, bool)
	// Runner overrides ServerRuntime.Runner when non-nil.
	Runner func(ctx context.Context) (base.WorkerRunner, error)
	// Now returns current EpochMs; defaults to base.EpochNow.
	Now func() EpochMs
}

// ServeStore serves `AgentStore` (`p4.sessions.store`) on h.
// Upstream: apps/p4/plugins/sessions/store.ts:171-479.
func ServeStore(h host.FacetHost, deps StoreDeps) error {
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = base.EpochNow
	}
	return h.Serve(
		AgentStore,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			agents := self.Table(AgentsTable)
			settings := self.Table(SettingsTable)
			conversations := self.Table(ConversationsTable)

			getRuntime := func() *base.ServerRuntime {
				rv := plain.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
				if rv == nil {
					return nil
				}
				rt, _ := rv.Value().(*base.ServerRuntime)
				return rt
			}

			workRootOf := func() string {
				if deps.WorkRoot != nil {
					if r := deps.WorkRoot(); r != "" {
						return r
					}
				}
				if rt := getRuntime(); rt != nil {
					return rt.WorkRoot
				}
				return ""
			}

			currentWorkerOf := func(session SessionID) (string, bool) {
				if deps.CurrentWorker != nil {
					return deps.CurrentWorker(session)
				}
				if rt := getRuntime(); rt != nil && rt.CurrentWorker != nil {
					return rt.CurrentWorker(session)
				}
				return "", false
			}

			runnerOf := func(ctx context.Context) (base.WorkerRunner, error) {
				if deps.Runner != nil {
					return deps.Runner(ctx)
				}
				if rt := getRuntime(); rt != nil && rt.Runner != nil {
					return rt.Runner(ctx)
				}
				return nil, nil
			}

			piIDOf := func() string {
				if deps.PiID != nil {
					return deps.PiID()
				}
				return ""
			}

			located := func(session SessionID, start StartLocation) (*Location, error) {
				switch start.Kind {
				case "at":
					return start.Location, nil
				case "ownFolder":
					root := workRootOf()
					pi := piIDOf()
					folder := filepath.Join(root, pi, string(session))
					if err := mkdirPrivate(folder); err != nil {
						return nil, err
					}
					return &Location{Machine: start.Machine, Folder: FolderPath(folder)}, nil
				case "nowhere":
					return nil, nil
				default:
					return nil, invalidArgs(fmt.Sprintf("sessions: unknown start location kind %q", start.Kind))
				}
			}

			onRow := func(agentThing AgentThingID, change func(tx documents.Tx, row store.Row) error, ctx context.Context) error {
				_, err := self.Tx(func(tx documents.Tx) (any, error) {
					row, err := tx.Get(agents, map[string]any{"agentThing": agentThing})
					if err != nil {
						return nil, err
					}
					if row == nil {
						return nil, nil
					}
					if err := change(tx, row); err != nil {
						return nil, err
					}
					return nil, nil
				}, ctx)
				return err
			}

			choose := func(tx documents.Tx, row store.Row, conv ConversationKey, setModel, setLocation, setCompaction bool, modelVal, locVal, compVal delta.JsonValue) error {
				agentThing := rowStr(row, "agentThing")
				session := rowStr(row, "session")
				if conv != MainConversation {
					existingConv, err := tx.Get(conversations, map[string]any{"agentThing": agentThing, "conversation": string(conv)})
					if err != nil {
						return err
					}
					if existingConv == nil {
						return invalidArgs(
							fmt.Sprintf("sessions: %s has no conversation %s", agentThing, conv),
							Msg("noConversation"),
						)
					}
				}
				before, err := tx.Get(settings, map[string]any{"agentThing": agentThing, "conversation": string(conv)})
				if err != nil {
					return err
				}
				modelChoice := unsetChoiceJSON()
				locChoice := unsetChoiceJSON()
				compChoice := unsetChoiceJSON()
				if before != nil {
					if m, ok := before["model"].(*delta.JsonObject); ok && m != nil {
						modelChoice = m
					}
					if l, ok := before["location"].(*delta.JsonObject); ok && l != nil {
						locChoice = l
					}
					if c, ok := before["compaction"].(*delta.JsonObject); ok && c != nil {
						compChoice = c
					}
				}
				if setModel {
					modelChoice = setChoiceJSON(modelVal)
				}
				if setLocation {
					if locVal == nil {
						// Dropped move: conversation follows its owner again.
						locChoice = unsetChoiceJSON()
					} else {
						locChoice = setChoiceJSON(locVal)
					}
				}
				if setCompaction {
					compChoice = setChoiceJSON(compVal)
				}

				if jsonStr(modelChoice, "kind") == "unset" &&
					jsonStr(locChoice, "kind") == "unset" &&
					jsonStr(compChoice, "kind") == "unset" {
					return tx.Delete(settings, map[string]any{"agentThing": agentThing, "conversation": string(conv)})
				}

				machine := NoMachine
				if jsonStr(locChoice, "kind") == "set" {
					machine = MachineOf(ParseLocation(locChoice.Value("value")))
				}
				provider := NoProvider
				if jsonStr(modelChoice, "kind") == "set" {
					provider = ProviderOf(ParseModelChoice(modelChoice.Value("value")))
				}
				return tx.Put(settings, store.Row{
					"agentThing":   agentThing,
					"conversation": string(conv),
					"session":      session,
					"model":        modelChoice,
					"location":     locChoice,
					"compaction":   compChoice,
					"machine":      string(machine),
					"provider":     string(provider),
				})
			}

			ended := func(tx documents.Tx, agentThing AgentThingID, conv ConversationKey) error {
				if err := tx.Delete(conversations, map[string]any{"agentThing": agentThing, "conversation": string(conv)}); err != nil {
					return err
				}
				return tx.Delete(settings, map[string]any{"agentThing": agentThing, "conversation": string(conv)})
			}

			applyReport := func(ctx context.Context, tx documents.Tx, row store.Row, incarnation string, repObj *delta.JsonObject) error {
				agentThing := rowStr(row, "agentThing")
				kind := jsonStr(repObj, "kind")

				if kind == "whole" {
					kept := make(map[ConversationKey]bool)
					if convs, ok := repObj.Value("conversations").([]any); ok {
						for _, raw := range convs {
							if cObj, ok := raw.(*delta.JsonObject); ok && cObj != nil {
								kept[ConversationKey(jsonStr(cObj, "conversation"))] = true
							}
						}
					}
					it := tx.Rows(conversations, store.NewQuery(ConversationsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
						return store.Eq(r["agentThing"], agentThing)
					}))
					for {
						old, ok, err := it.Next(ctx)
						if err != nil {
							return err
						}
						if !ok {
							break
						}
						conv := ConversationKey(rowStr(old, "conversation"))
						if !kept[conv] {
							if err := ended(tx, agentThing, conv); err != nil {
								return err
							}
						}
					}
				} else if endedList, ok := repObj.Value("ended").([]any); ok {
					for _, raw := range endedList {
						if s, ok := raw.(string); ok {
							if err := ended(tx, agentThing, ConversationKey(s)); err != nil {
								return err
							}
						}
					}
				}

				if convs, ok := repObj.Value("conversations").([]any); ok {
					for _, raw := range convs {
						cObj, ok := raw.(*delta.JsonObject)
						if !ok || cObj == nil {
							continue
						}
						if err := tx.Put(conversations, store.Row{
							"agentThing":     agentThing,
							"conversation":   jsonStr(cObj, "conversation"),
							"name":           jsonStr(cObj, "name"),
							"model":          cObj.Value("model"),
							"location":       cObj.Value("location"),
							"run":            cObj.Value("run"),
							"lastActivityAt": jsonInt64(cObj, "lastActivityAt"),
						}); err != nil {
							return err
						}
					}
				}

				busy := rowInt64(row, "busy")
				if v, ok := repObj.Get("busy"); ok && v != nil {
					busy = anyToInt64(v)
				}
				wakeAt := rowInt64(row, "wakeAt")
				if v, ok := repObj.Get("wakeAt"); ok {
					if v == nil {
						wakeAt = int64(NoTime)
					} else {
						wakeAt = anyToInt64(v)
					}
				}
				runVal := row["run"]
				if v, ok := repObj.Get("run"); ok && v != nil {
					runVal = v
				}
				lastMsg := rowInt64(row, "lastMessageAt")
				if v, ok := repObj.Get("lastMessageAt"); ok && v != nil {
					if n := anyToInt64(v); n > lastMsg {
						lastMsg = n
					}
				}
				answeredAt := rowInt64(row, "answeredAt")
				if v, ok := repObj.Get("answeredAt"); ok && v != nil {
					if n := anyToInt64(v); n > answeredAt {
						answeredAt = n
					}
				}
				// A task such as compaction can run without a foreground turn or a timer (apps/roam/plugins/sessions/store.ts:722-732).
				active := rowInt64(row, "active")
				if v, ok := repObj.Get("active"); ok {
					active = 0
					if v == true {
						active = 1
					}
				}
				pending := int64(0)
				if busy > 0 || wakeAt > 0 || active == 1 {
					pending = 1
				}
				return tx.Update(agents, map[string]any{"agentThing": agentThing}, map[string]any{
					"incarnation":   incarnation,
					"seq":           jsonInt64(repObj, "seq"),
					"run":           runVal,
					"busy":          busy,
					"active":        active,
					"pending":       pending,
					"lastMessageAt": lastMsg,
					"answeredAt":    answeredAt,
					"wakeAt":        wakeAt,
				})
			}

			agentsQueries := self.Queries(
				agents,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return agentRowToJSON(row), nil
					},
					Reads: []string{
						"agentThing", "session", "createdAt", "model", "location",
						"incarnation", "seq", "run", "busy", "lastMessageAt", "answeredAt", "wakeAt",
					},
				},
				map[string]host.QueryBuilder{
					"one": {
						Build: func(args delta.JsonValue) *store.Query {
							at := jsonStr(args.(*delta.JsonObject), "agentThing")
							return store.NewQuery(AgentsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
								return store.Eq(r["agentThing"], at)
							})
						},
					},
					"all": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(AgentsTable).OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef {
								return r["agentThing"]
							}, "asc")
						},
					},
					"ofSession": {
						Build: func(args delta.JsonValue) *store.Query {
							sess := jsonStr(args.(*delta.JsonObject), "session")
							return store.NewQuery(AgentsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
								return store.Eq(r["session"], sess)
							})
						},
					},
					"pending": {
						Build: func(_ delta.JsonValue) *store.Query {
							return store.NewQuery(AgentsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.Eq(r["pending"], int64(1))
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef {
									return r["agentThing"]
								}, "asc")
						},
					},
				},
			)

			settingsQueries := self.Queries(
				settings,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return settingRowToJSON(row), nil
					},
					Reads: []string{"conversation", "model", "location", "compaction"},
				},
				map[string]host.QueryBuilder{
					"ofAgentThing": {
						Build: func(args delta.JsonValue) *store.Query {
							at := jsonStr(args.(*delta.JsonObject), "agentThing")
							return store.NewQuery(SettingsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
								return store.Eq(r["agentThing"], at)
							})
						},
					},
				},
			)

			conversationsQueries := self.Queries(
				conversations,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return delta.JsonObjectOf(
							"conversation", rowStr(row, "conversation"),
							"name", rowStr(row, "name"),
							"model", row["model"],
							"location", row["location"],
							"run", row["run"],
							"lastActivityAt", rowInt64(row, "lastActivityAt"),
						), nil
					},
					Reads: []string{"conversation", "name", "model", "location", "run", "lastActivityAt"},
				},
				map[string]host.QueryBuilder{
					"ofAgentThing": {
						Build: func(args delta.JsonValue) *store.Query {
							at := jsonStr(args.(*delta.JsonObject), "agentThing")
							return store.NewQuery(ConversationsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.Eq(r["agentThing"], at)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef {
									return r["lastActivityAt"]
								}, "desc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef {
									return r["conversation"]
								}, "desc")
						},
					},
				},
			)

			agentChoicesQueries := self.Queries(
				agents,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return choiceRowToJSON(row), nil
					},
					Reads: []string{"session", "agentThing", "machine", "provider"},
				},
				map[string]host.QueryBuilder{
					"byMachine": {
						Build: func(args delta.JsonValue) *store.Query {
							things := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(AgentsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["machine"], things)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["machine"] }, "asc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["session"] }, "asc")
						},
					},
					"byProvider": {
						Build: func(args delta.JsonValue) *store.Query {
							things := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(AgentsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["provider"], things)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["provider"] }, "asc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["session"] }, "asc")
						},
					},
					"ofWorkspaces": {
						Build: func(args delta.JsonValue) *store.Query {
							ws := stringSliceFromJSON(args.(*delta.JsonObject), "workspaces")
							return store.NewQuery(AgentsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["session"], ws)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["session"] }, "asc")
						},
					},
				},
			)

			settingChoicesQueries := self.Queries(
				settings,
				host.QueriesOptions{
					Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
						return choiceRowToJSON(row), nil
					},
					Reads: []string{"session", "agentThing", "machine", "provider"},
				},
				map[string]host.QueryBuilder{
					"byMachine": {
						Build: func(args delta.JsonValue) *store.Query {
							things := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(SettingsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["machine"], things)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["machine"] }, "asc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["session"] }, "asc")
						},
					},
					"byProvider": {
						Build: func(args delta.JsonValue) *store.Query {
							things := stringSliceFromJSON(args.(*delta.JsonObject), "things")
							return store.NewQuery(SettingsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["provider"], things)
								}).
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["provider"] }, "asc").
								OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef { return r["session"] }, "asc")
						},
					},
					"ofAgentThings": {
						Build: func(args delta.JsonValue) *store.Query {
							ats := stringSliceFromJSON(args.(*delta.JsonObject), "agentThings")
							return store.NewQuery(SettingsTable).
								Where(func(r, _ store.ColumnRefs) store.Condition {
									return store.InArray(r["agentThing"], ats)
								})
						},
					},
				},
			)

			return contracts.MembersImplementation{
				Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
					"agents":         agentsQueries,
					"settings":       settingsQueries,
					"conversations":  conversationsQueries,
					"agentChoices":   agentChoicesQueries,
					"settingChoices": settingChoicesQueries,
				},
				Methods: map[string]contracts.MethodFunction{
					"insert": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						agentThing := jsonStr(obj, "agentThing")
						session := SessionID(jsonStr(obj, "session"))
						modelVal := obj.Value("model")
						model := ParseModelChoice(modelVal)
						startLoc, err := ParseStartLocation(obj.Value("location"))
						if err != nil {
							return nil, err
						}
						resolved, err := located(session, startLoc)
						if err != nil {
							return nil, err
						}
						_, err = self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(agents, store.Row{
								"agentThing":    agentThing,
								"session":       string(session),
								"createdAt":     int64(nowFn()),
								"model":         modelChoiceToJSON(model),
								"location":      locationToJSON(resolved),
								"machine":       string(MachineOf(resolved)),
								"provider":      string(ProviderOf(model)),
								"incarnation":   "",
								"seq":           int64(0),
								"run":           RunState{Kind: "idle"}.toJSON(),
								"busy":          int64(0),
								"active":        int64(0),
								"pending":       int64(0),
								"lastMessageAt": int64(NoTime),
								"answeredAt":    int64(NoTime),
								"wakeAt":        int64(NoTime),
							})
						}, ctx)
						return nil, err
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						agentThing := jsonStr(args.(*delta.JsonObject), "agentThing")
						row, err := agents.Get(ctx, map[string]any{"agentThing": agentThing})
						if err != nil {
							return nil, err
						}
						if row == nil {
							return nil, nil
						}
						session := SessionID(rowStr(row, "session"))
						runner, err := runnerOf(ctx)
						if err != nil {
							return nil, err
						}
						if runner != nil {
							if err := runner.Remove(session, ctx); err != nil {
								return nil, err
							}
						}
						_, err = self.Tx(func(tx documents.Tx) (any, error) {
							if err := tx.Delete(agents, map[string]any{"agentThing": agentThing}); err != nil {
								return nil, err
							}
							if err := tx.DeleteWhere(settings, func(r store.ColumnRefs) store.Condition {
								return store.Eq(r["agentThing"], agentThing)
							}); err != nil {
								return nil, err
							}
							if err := tx.DeleteWhere(conversations, func(r store.ColumnRefs) store.Condition {
								return store.Eq(r["agentThing"], agentThing)
							}); err != nil {
								return nil, err
							}
							return nil, nil
						}, ctx)
						return nil, err
					},
					"setModel": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						agentThing := jsonStr(obj, "agentThing")
						convStr, hasConv := jsonOptStr(obj, "conversation")
						modelVal := obj.Value("model")
						model := ParseModelChoice(modelVal)
						err := onRow(agentThing, func(tx documents.Tx, row store.Row) error {
							if !hasConv {
								return tx.Update(agents, map[string]any{"agentThing": agentThing}, map[string]any{
									"model":    modelChoiceToJSON(model),
									"provider": string(ProviderOf(model)),
								})
							}
							return choose(tx, row, ConversationKey(convStr), true, false, false, modelChoiceToJSON(model), nil, nil)
						}, ctx)
						return nil, err
					},
					"moveLocation": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						agentThing := jsonStr(obj, "agentThing")
						convStr, hasConv := jsonOptStr(obj, "conversation")
						locVal := obj.Value("location")
						loc := ParseLocation(locVal)
						err := onRow(agentThing, func(tx documents.Tx, row store.Row) error {
							if !hasConv {
								return tx.Update(agents, map[string]any{"agentThing": agentThing}, map[string]any{
									"location": locationToJSON(loc),
									"machine":  string(MachineOf(loc)),
								})
							}
							return choose(tx, row, ConversationKey(convStr), false, true, false, nil, locationToJSON(loc), nil)
						}, ctx)
						return nil, err
					},
					"setCompaction": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						agentThing := jsonStr(obj, "agentThing")
						conv := ConversationKey(jsonStr(obj, "conversation"))
						compVal := obj.Value("compaction")
						err := onRow(agentThing, func(tx documents.Tx, row store.Row) error {
							return choose(tx, row, conv, false, false, true, nil, nil, compVal)
						}, ctx)
						return nil, err
					},
					"report": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						session := SessionID(jsonStr(obj, "session"))
						incarnation := jsonStr(obj, "incarnation")
						repObj := obj.Value("report").(*delta.JsonObject)
						repKind := jsonStr(repObj, "kind")
						repSeq := jsonInt64(repObj, "seq")

						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							page, err := tx.Page(agents, store.NewQuery(AgentsTable).Where(func(r, _ store.ColumnRefs) store.Condition {
								return store.Eq(r["session"], string(session))
							}), 1)
							if err != nil {
								return nil, err
							}
							if len(page.Items) == 0 {
								return delta.JsonObjectOf("kind", "gone"), nil
							}
							row := page.Items[0]
							isCurrent := func() bool {
								cur, ok := currentWorkerOf(session)
								return ok && cur == incarnation
							}
							switch Fence(rowStr(row, "incarnation"), rowInt64(row, "seq"), incarnation, repKind, repSeq, isCurrent()) {
							case FenceSendWhole:
								return delta.JsonObjectOf("kind", "sendWhole"), nil
							case FenceBehind:
								return delta.JsonObjectOf("kind", "behind", "seq", rowInt64(row, "seq")), nil
							case FenceStale:
								return delta.JsonObjectOf("kind", "stale"), nil
							case FenceApply:
							}
							if err := applyReport(ctx, tx, row, incarnation, repObj); err != nil {
								return nil, err
							}
							// Re-check current worker right before commit returns.
							if !isCurrent() {
								return nil, errStaleReport
							}
							return delta.JsonObjectOf("kind", "applied"), nil
						}, ctx)
						if errors.Is(err, errStaleReport) {
							return delta.JsonObjectOf("kind", "stale"), nil
						}
						if err != nil {
							return nil, err
						}
						return res.(delta.JsonValue), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func agentRowToJSON(row store.Row) *delta.JsonObject {
	return delta.JsonObjectOf(
		"agentThing", rowStr(row, "agentThing"),
		"session", rowStr(row, "session"),
		"createdAt", rowInt64(row, "createdAt"),
		"model", row["model"],
		"location", row["location"],
		"incarnation", rowStr(row, "incarnation"),
		"seq", rowInt64(row, "seq"),
		"run", row["run"],
		"busy", rowInt64(row, "busy"),
		"lastMessageAt", rowInt64(row, "lastMessageAt"),
		"answeredAt", rowInt64(row, "answeredAt"),
		"wakeAt", rowInt64(row, "wakeAt"),
	)
}

func settingRowToJSON(row store.Row) *delta.JsonObject {
	obj := delta.JsonObjectOf("conversation", rowStr(row, "conversation"))
	if m, ok := row["model"].(*delta.JsonObject); ok && m != nil && jsonStr(m, "kind") == "set" {
		obj.Set("model", m.Value("value"))
	}
	if l, ok := row["location"].(*delta.JsonObject); ok && l != nil && jsonStr(l, "kind") == "set" {
		obj.Set("location", l.Value("value"))
	}
	if c, ok := row["compaction"].(*delta.JsonObject); ok && c != nil && jsonStr(c, "kind") == "set" {
		obj.Set("compaction", c.Value("value"))
	}
	return obj
}

func choiceRowToJSON(row store.Row) *delta.JsonObject {
	return delta.JsonObjectOf(
		"session", rowStr(row, "session"),
		"agentThing", rowStr(row, "agentThing"),
		"machine", rowStr(row, "machine"),
		"provider", rowStr(row, "provider"),
	)
}

func stringSliceFromJSON(obj *delta.JsonObject, key string) []any {
	raw, _ := obj.Value(key).([]any)
	if len(raw) == 0 {
		return []any{}
	}
	return raw
}
