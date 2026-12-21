package things

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/sqlite"
)

// Admission & version fence (apps/p4/plugins/things/admission.ts),
// OneThing background seeder (apps/p4/plugins/things/one.ts),
// Summary versioning & lazy migration (apps/p4/plugins/things/summaries.ts),
// and durable job runner execution for the 6 Things jobs
// (retire, making, made, remove, gone, sign-out).

// ThingAdmitted is the admitted payload for a Thing contract (admission.ts:31).
type ThingAdmitted struct {
	Granted []string `json:"granted"`
	Caller  Caller   `json:"caller"`
	Name    string   `json:"name"`
}

// AdmitDecision is the result of AdmitThing (admission.ts:34).
type AdmitDecision struct {
	Allowed  bool
	Admitted *ThingAdmitted
	Ticks    []string // shorthand copy of Admitted.Granted when Allowed
	Reason   string   // denial reason when !Allowed
	Err      error    // Denied with MsgNotGiven or MsgCatchingUp
}

// AdmitThing evaluates live admission for (workspace, thingID) under (kindName, contractVersion)
// with the version fence (apps/p4/plugins/things/admission.ts:47-114).
//   - Server gets all declared ticks while the thing row exists and its kind matches.
//   - Persons and agents get their Gives ticks; wrong kind -> non-oracle MsgNotGiven;
//     version mismatch during plugin reload -> MsgCatchingUp.
func (w *World) AdmitThing(caller Caller, workspace, thingID, kindName string, contractVersion int) AdmitDecision {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind == "server" {
		row := w.things[thingID]
		if row == nil || row.Kind != kindName {
			return AdmitDecision{
				Allowed: false,
				Reason:  "things: nothing given here",
				Err:     Denied("things: nothing given here", Message(MsgNotGiven)),
			}
		}
		all := append([]string(nil), w.lookup.TicksOf(kindName)...)
		return AdmitDecision{
			Allowed: true,
			Ticks:   all,
			Admitted: &ThingAdmitted{
				Granted: all,
				Caller:  caller,
				Name:    row.Name,
			},
		}
	}

	answers := w.answersLocked(workspace, caller)
	ans := answers[thingID]
	if ans == nil || ans.Kind != kindName {
		return AdmitDecision{
			Allowed: false,
			Reason:  "things: nothing given here",
			Err:     Denied("things: nothing given here", Message(MsgNotGiven)),
		}
	}
	if contractVersion > 0 && ans.Version != contractVersion {
		return AdmitDecision{
			Allowed: false,
			Reason:  "things: the kind's grants are being read again",
			Err:     Denied("things: the kind's grants are being read again", Message(MsgCatchingUp)),
		}
	}
	granted := append([]string(nil), ans.Ticks...)
	return AdmitDecision{
		Allowed: true,
		Ticks:   granted,
		Admitted: &ThingAdmitted{
			Granted: granted,
			Caller:  caller,
			Name:    ans.Name,
		},
	}
}

// OneSeeding manages automatic creation of each kind's singleton `one` thing fixed in Pi
// (apps/p4/plugins/things/one.ts:34-120).
// Deduplicated per kind; retries on registration change; reports failure once per registration.
type OneSeeding struct {
	world    *World
	mu       sync.Mutex
	inFlight map[string]chan struct{}
	failed   map[string]*KindInfo // kind -> registration pointer that failed
	onError  func(kind string, err error)
}

// NewOneSeeding creates a OneSeeding coordinator for w.
func NewOneSeeding(w *World, onError func(kind string, err error)) *OneSeeding {
	return &OneSeeding{
		world:    w,
		inFlight: make(map[string]chan struct{}),
		failed:   make(map[string]*KindInfo),
		onError:  onError,
	}
}

// Thing returns (or creates fixed in Pi) kindName's singleton `one` thing (one.ts:49).
func (s *OneSeeding) Thing(kindName string) (string, error) {
	for {
		s.mu.Lock()
		if ch, ok := s.inFlight[kindName]; ok {
			s.mu.Unlock()
			<-ch
			// Re-check once in-flight attempt finishes.
			if id := s.world.OneThingID(kindName); id != "" {
				return id, nil
			}
			continue
		}
		ch := make(chan struct{})
		s.inFlight[kindName] = ch
		s.mu.Unlock()

		id, err := s.seedOne(kindName)

		s.mu.Lock()
		delete(s.inFlight, kindName)
		close(ch)
		s.mu.Unlock()
		return id, err
	}
}

// All ensures every registered kind declaring `One` has its singleton thing in Pi (one.ts:65).
func (s *OneSeeding) All() {
	s.world.mu.RLock()
	var kinds []string
	for name, info := range s.world.kinds {
		if info.One != nil {
			kinds = append(kinds, name)
		}
	}
	s.world.mu.RUnlock()
	for _, k := range kinds {
		_, _ = s.Thing(k)
	}
}

func (s *OneSeeding) seedOne(kindName string) (string, error) {
	for {
		s.world.mu.RLock()
		info := s.world.kinds[kindName]
		piID := s.world.piID
		s.world.mu.RUnlock()

		if info == nil || info.One == nil {
			return "", InvalidArgs(fmt.Sprintf("things: %s has no one thing", kindName))
		}
		if existing := s.world.OneThingID(kindName); existing != "" {
			return existing, nil
		}
		id, err := s.world.makeOneThing(piID, kindName, info.One.Name, info.One.Input)
		if err == nil {
			return id, nil
		}
		// If registration changed while making, retry with new registration.
		s.world.mu.RLock()
		cur := s.world.kinds[kindName]
		s.world.mu.RUnlock()
		if cur != info {
			continue
		}
		s.mu.Lock()
		if s.failed[kindName] != info {
			s.failed[kindName] = info
			fn := s.onError
			s.mu.Unlock()
			if fn != nil {
				fn(kindName, err)
			}
		} else {
			s.mu.Unlock()
		}
		return "", err
	}
}

// OneThingID returns the live thing ID made by kindName's plugin in Pi, or "" if none exists
// (apps/p4/plugins/things/one.ts:129).
func (w *World) OneThingID(kindName string) string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	pluginKey := SourceKey(PluginSource(PluginOfName(kindName)))
	for _, th := range w.things {
		if th.Kind == kindName && th.MadeByKey == pluginKey {
			return th.Thing
		}
	}
	return ""
}

func (w *World) makeOneThing(piID, kindName, name string, input any) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pluginSrc := PluginSource(PluginOfName(kindName))
	pluginKey := SourceKey(pluginSrc)
	for _, th := range w.things {
		if th.Kind == kindName && th.MadeByKey == pluginKey {
			return th.Thing, nil
		}
	}
	w.mu.Unlock()
	id, err := w.MakeThing(ServerCaller(), piID, kindName, name, input, Without{}, true)
	w.mu.Lock()
	if err != nil {
		return "", err
	}
	srcJSON, _ := json.Marshal(pluginSrc)
	if err := w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(
			`UPDATE "p4.things.things" SET "madeBy" = ?, "madeByKey" = ? WHERE "thing" = ?`,
			string(srcJSON), pluginKey, id,
		)
	}); err != nil {
		return "", err
	}
	if err := w.reloadLiveLocked(); err != nil {
		return "", err
	}
	return id, nil
}
func jsonValueFromAny(v any) (delta.JsonValue, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return delta.DecodeJson(b)
}

func anyFromJSONValue(v delta.JsonValue) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

// readSummaryLocked lazily migrates an older stored summary to the kind's current summary version
// (apps/p4/plugins/things/summaries.ts:40-146).
func (w *World) readSummaryLocked(kind string, raw any, storedVersion int) any {
	if raw == nil {
		return nil
	}
	info := w.kinds[kind]
	if info == nil || info.Summary == nil {
		return raw
	}
	if storedVersion == info.Summary.Version || storedVersion <= 0 {
		return raw
	}
	if info.Summary.Migrate != nil {
		if jv, err := jsonValueFromAny(raw); err == nil {
			if migrated, err := info.Summary.Migrate(jv, storedVersion); err == nil {
				return anyFromJSONValue(migrated)
			}
		}
	}
	return raw
}

// ReadSummary returns the summary for rowID lazily migrated to its kind's current summary version.
func (w *World) ReadSummary(rowID string) any {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if th := w.things[rowID]; th != nil {
		return w.readSummaryLocked(th.Kind, th.Summary, int(th.SummaryVersion))
	}
	if ws := w.workspaces[rowID]; ws != nil {
		return w.readSummaryLocked(ws.Kind, ws.Summary, int(ws.SummaryVersion))
	}
	return nil
}

// JobRunner executes the 6 durable Things background jobs (retire, making, made, remove, gone, sign-out).
type JobRunner struct {
	world         *World
	retireSecrets func(ctx context.Context, thingID string) error
}

// NewJobRunner creates a JobRunner bound to w.
func NewJobRunner(w *World, retireSecrets func(ctx context.Context, thingID string) error) *JobRunner {
	return &JobRunner{world: w, retireSecrets: retireSecrets}
}

// RunPending drains and executes all currently queued jobs on w (including cascading jobs like remove -> retire/gone).
func (r *JobRunner) RunPending(ctx context.Context) error {
	for {
		jobs := r.world.DrainJobs()
		if len(jobs) == 0 {
			return nil
		}
		for _, job := range jobs {
			if err := r.RunOne(ctx, job); err != nil {
				return err
			}
		}
	}
}

// RunOne executes a single Things JobRecord.
func (r *JobRunner) RunOne(ctx context.Context, job JobRecord) error {
	switch job.Kind {
	case JobRetire:
		thingID, _ := job.Payload["thing"].(string)
		kindName, _ := job.Payload["kind"].(string)
		r.world.mu.RLock()
		h := r.world.hooks[kindName]
		r.world.mu.RUnlock()
		if h != nil && h.Deleted != nil {
			if err := h.Deleted(thingID); err != nil {
				return err
			}
		}
		if r.retireSecrets != nil && thingID != "" {
			if err := r.retireSecrets(ctx, thingID); err != nil {
				return err
			}
		}
		return nil

	case JobMade:
		thingID, _ := job.Payload["thing"].(string)
		kindName, _ := job.Payload["kind"].(string)
		wsID, _ := job.Payload["workspace"].(string)
		r.world.mu.RLock()
		h := r.world.hooks[kindName]
		r.world.mu.RUnlock()
		if h != nil && h.Made != nil {
			return h.Made(thingID, wsID)
		}
		return nil

	case JobMaking:
		// An abandoned making job triggers retirement of the partially created thing.
		thingID, _ := job.Payload["thing"].(string)
		kindName, _ := job.Payload["kind"].(string)
		r.world.mu.RLock()
		_, exists := r.world.things[thingID]
		r.world.mu.RUnlock()
		if !exists && thingID != "" {
			return r.RunOne(ctx, JobRecord{
				Kind:    JobRetire,
				Payload: map[string]any{"thing": thingID, "kind": kindName},
			})
		}
		return nil

	case JobRemove:
		wsID, _ := job.Payload["workspace"].(string)
		pathText, _ := job.Payload["pathText"].(string)
		return r.clearRemovedSubtree(wsID, pathText)

	case JobGone:
		wsID, _ := job.Payload["workspace"].(string)
		r.world.mu.RLock()
		hooks := make([]*KindHookSet, 0, len(r.world.hooks))
		for _, h := range r.world.hooks {
			if h != nil && h.WorkspaceGone != nil {
				hooks = append(hooks, h)
			}
		}
		r.world.mu.RUnlock()
		for _, h := range hooks {
			if err := h.WorkspaceGone(wsID); err != nil {
				return err
			}
		}
		return nil

	case JobSignOut:
		personID, _ := job.Payload["person"].(string)
		r.world.mu.RLock()
		cbs := append([]func(string) error(nil), r.world.signOutHooks...)
		r.world.mu.RUnlock()
		for _, cb := range cbs {
			if err := cb(personID); err != nil {
				return err
			}
		}
		return nil

	default:
		return nil
	}
}

func (r *JobRunner) clearRemovedSubtree(rootWS, pathText string) error {
	r.world.mu.Lock()
	defer r.world.mu.Unlock()
	if pathText == "" {
		pathText = "/" + rootWS + "/"
	}
	// Collect remaining descendants in SQLite (deepest-first by pathText length).
	rows, err := r.world.db.All(
		`SELECT "workspace","kind","pathText" FROM "p4.things.workspaces" WHERE "pathText" LIKE ? ORDER BY LENGTH("pathText") DESC`,
		pathText+"%",
	)
	if err != nil {
		return err
	}
	wsIDs := make([]string, 0, len(rows)+1)
	for _, row := range rows {
		wsIDs = append(wsIDs, asString(row["workspace"]))
	}
	if rootWS != "" && !slices.Contains(wsIDs, rootWS) {
		wsIDs = append(wsIDs, rootWS)
	}

	var retiredThings []JobRecord
	if err := r.world.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		for _, wsID := range wsIDs {
			// Find links in this workspace to decrement linkCount or retire things.
			lRows, lErr := tx.All(`SELECT "thing","kind" FROM "p4.things.links" WHERE "workspace" = ?`, wsID)
			if lErr != nil {
				return lErr
			}
			for _, lr := range lRows {
				tid := asString(lr["thing"])
				tkind := asString(lr["kind"])
				if err := tx.Run(`DELETE FROM "p4.things.links" WHERE "workspace" = ? AND "thing" = ?`, wsID, tid); err != nil {
					return err
				}
				rem, rErr := tx.All(`SELECT COUNT(*) AS cnt FROM "p4.things.links" WHERE "thing" = ?`, tid)
				if rErr != nil {
					return rErr
				}
				if len(rem) > 0 && asInt64(rem[0]["cnt"]) == 0 {
					_ = tx.Run(`DELETE FROM "p4.things.things" WHERE "thing" = ?`, tid)
					_ = tx.Run(`DELETE FROM "p4.things.ticks" WHERE "thing" = ?`, tid)
					_ = tx.Run(`DELETE FROM "p4.things.marks" WHERE "row" = ?`, tid)
					retiredThings = append(retiredThings, JobRecord{
						Kind:    JobRetire,
						Payload: map[string]any{"thing": tid, "kind": tkind},
					})
				} else {
					_ = tx.Run(`UPDATE "p4.things.things" SET "linkCount" = MAX(0, "linkCount" - 1) WHERE "thing" = ?`, tid)
				}
			}
			_ = tx.Run(`DELETE FROM "p4.things.workspace-members" WHERE "workspace" = ?`, wsID)
			_ = tx.Run(`DELETE FROM "p4.things.switches" WHERE "workspace" = ?`, wsID)
			_ = tx.Run(`DELETE FROM "p4.things.ticks" WHERE "workspace" = ?`, wsID)
			_ = tx.Run(`DELETE FROM "p4.things.marks" WHERE "row" = ?`, wsID)
			_ = tx.Run(`DELETE FROM "p4.things.invites" WHERE "workspace" = ?`, wsID)
			_ = tx.Run(`DELETE FROM "p4.things.workspaces" WHERE "workspace" = ?`, wsID)
		}
		return nil
	}); err != nil {
		return err
	}
	r.world.pendingJobs = append(r.world.pendingJobs, retiredThings...)
	for _, wsID := range wsIDs {
		r.world.pendingJobs = append(r.world.pendingJobs, JobRecord{
			Kind:    JobGone,
			Payload: map[string]any{"workspace": wsID},
		})
	}
	return r.world.reloadLiveLocked()
}
