package runtime

// Slice 5: REST projections of the sessions plugin's `p4.sessions.defaults` thing
// (DefaultsMake / DefaultsSettings, upstream apps/p4/plugins/sessions/defaults-form.tsx)
// and the notes plugin's `p4.notes.notes` notebooks (NotesScreen / NotesSettings,
// upstream apps/p4/plugins/notes/notes-view.tsx + notes-settings.tsx). Both read and
// write through the live Chord stores (`p4.sessions.defaults-store`, `p4.notes.store`)
// and enforce the caller's ticks from *things.World, exactly as the Chord thing
// contracts admit them.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/notes"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
)

// ErrChordStoreUnavailable reports that the Chord host serving the sessions/notes
// stores is not running, so session defaults and notebooks cannot be read or written.
var ErrChordStoreUnavailable = errors.New("this needs the PiG Roam server's Chord host, which is not running")

// Bounds for session defaults fields (sessions/contract.ts ModelChoice + Location).
const (
	maxDefaultsIDLen   = 200
	maxDefaultsNameLen = 200
	storeCallTimeout   = 10 * time.Second
)

var sessionThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// bindNotesStore attaches the live NotesStore to a notes.Service and re-registers
// NotesKind's making/deleted hooks on the World with that store.
func (r *Runtime) bindNotesStore(ctx context.Context, h chordhost.Host) {
	if r == nil || h == nil || r.thingsWorld == nil {
		return
	}
	ref, err := h.Get(ctx, notes.NotesStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		return
	}
	svc := notes.NewService(notes.NewStoreClient(ref), nil, r.thingsWorld)
	svc.RegisterWithWorld(r.thingsWorld)
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		ref.Release()
		return
	}
	prevRef := r.notesStoreRef
	r.notesStoreRef = ref
	r.notesService = svc
	r.mu.Unlock()
	if prevRef != nil {
		prevRef.Release()
	}
}

func (r *Runtime) chordHost() chordhost.Host {
	app := r.ChordApp()
	if app == nil || app.Host == nil {
		return nil
	}
	return app.Host
}

func (r *Runtime) notesSvc() *notes.Service {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.notesService
}

func (r *Runtime) bindBackupService(ctx context.Context, h chordhost.Host) {
	if r == nil || h == nil || r.thingsWorld == nil {
		return
	}
	storeRef, err := h.Get(ctx, backup.BackupStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		return
	}
	var cuRef *chordhost.Reference
	var cuClient *backup.CatchUpClient
	if ref, err := h.Get(ctx, backup.CatchUpContract, delta.NewJsonObject(0), chordhost.GetOptions{}); err == nil {
		cuRef = ref
		cuClient = backup.NewCatchUpClient(cuRef)
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		storeRef.Release()
		if cuRef != nil {
			cuRef.Release()
		}
		return
	}
	targets := r.backupTargets
	prevStoreRef := r.backupStoreRef
	prevCURef := r.backupCatchUpRef
	r.backupStoreRef = storeRef
	r.backupCatchUpRef = cuRef
	svc := &backup.Service{
		Store:   backup.NewStoreClient(storeRef),
		CatchUp: cuClient,
		Targets: targets,
		World:   r.thingsWorld,
	}
	r.backupService = svc
	r.mu.Unlock()
	if prevStoreRef != nil {
		prevStoreRef.Release()
	}
	if prevCURef != nil {
		prevCURef.Release()
	}
}

func (r *Runtime) backupSvc() *backup.Service {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.backupService
}

// ─── Session defaults ────────────────────────────────────────────────────────

// SessionDefaultsMachine is one machine new sessions may work on at a place.
type SessionDefaultsMachine struct {
	Thing string `json:"thing"`
	Name  string `json:"name"`
}

// SessionDefaultsSnapshot is what a person sees of the session defaults reaching a workspace.
type SessionDefaultsSnapshot struct {
	Workspace string `json:"workspace"`
	// Thing is the nearest non-hidden `p4.sessions.defaults` thing the caller may read ("" when none).
	Thing string `json:"thing"`
	Name  string `json:"name"`
	// Depth is 0 when the thing is linked here, 1 for the parent, ...
	Depth int `json:"depth"`
	// Here is true when the nearest defaults are linked at this workspace (not inherited).
	Here bool `json:"here"`
	// First is true when no defaults reach here and the built-in first defaults apply.
	First    bool                     `json:"first"`
	Defaults sessions.SessionDefaults `json:"defaults"`
	// CanEdit is true when the caller holds Edit on the nearest thing.
	CanEdit bool `json:"canEdit"`
	// MayMake is true when the caller may make a SessionDefaults thing here (none linked here yet).
	MayMake  bool                     `json:"mayMake"`
	Machines []SessionDefaultsMachine `json:"machines"`
}

// SessionDefaultsFields is a partial update (`setFields`): only the fields with Has* set change.
type SessionDefaultsFields struct {
	HasModel    bool
	Model       *sessions.ModelChoice
	HasLocation bool
	Location    *sessions.Location
	HasShared   bool
	Shared      bool
}

func requireCaller(caller things.Caller) error {
	if caller.Kind == "" {
		return things.Denied("things: caller required", things.Message(things.MsgNotGiven))
	}
	return nil
}

// usableMachines lists the machines (ThisDevice and anything implementing the machine
// interface) reaching workspace for caller.
func usableMachines(w *things.World, caller things.Caller, workspace string) []SessionDefaultsMachine {
	rows, err := w.ThingsList(caller, workspace, things.NoKind, "")
	if err != nil {
		return []SessionDefaultsMachine{}
	}
	out := []SessionDefaultsMachine{}
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Hidden || seen[row.Thing] {
			continue
		}
		if row.Kind == sessions.ThisDeviceKindName || row.Implements == "p4.environments.machine" {
			seen[row.Thing] = true
			out = append(out, SessionDefaultsMachine{Thing: row.Thing, Name: row.Name})
		}
	}
	slices.SortFunc(out, func(a, b SessionDefaultsMachine) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// nearestDefaultsRow picks the nearest non-hidden SessionDefaults row the caller holds
// read or edit on (lowest depth; the last one at equal depth, matching findLast).
func nearestDefaultsRow(rows []things.ThingListRow) *things.ThingListRow {
	var nearest *things.ThingListRow
	for i := range rows {
		row := &rows[i]
		if row.Hidden || row.Kind != sessions.SessionDefaultsKind.Name {
			continue
		}
		if !slices.Contains(row.Ticks, "read") && !slices.Contains(row.Ticks, "edit") {
			continue
		}
		if nearest == nil || row.Depth <= nearest.Depth {
			nearest = row
		}
	}
	return nearest
}

func (r *Runtime) withDefaultsStore(ctx context.Context, fn func(callCtx context.Context, ref *chordhost.Reference) error) error {
	h := r.chordHost()
	if h == nil {
		return ErrChordStoreUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, storeCallTimeout)
	defer cancel()
	ref, err := h.Get(callCtx, sessions.DefaultsStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		return err
	}
	defer ref.Release()
	return fn(callCtx, ref)
}

func readStoredDefaults(ctx context.Context, ref *chordhost.Reference, thing string) (sessions.SessionDefaults, error) {
	q, ok := ref.Queries("defaults")["ofSessionDefaults"]
	if !ok {
		return sessions.FirstDefaults, errors.New("sessions: defaults store has no ofSessionDefaults query")
	}
	page, err := q.Page(delta.JsonObjectOf("sessionDefaults", thing), 1, ctx, contracts.QueryPageOptions{})
	if err != nil {
		return sessions.FirstDefaults, err
	}
	if len(page.Items) == 0 {
		return sessions.FirstDefaults, nil
	}
	return sessions.ParseSessionDefaults(page.Items[0]), nil
}

// SessionDefaultsAt returns the session defaults reaching workspace for caller
// (upstream useNearestDefaults + DefaultsSettings read side).
func (r *Runtime) SessionDefaultsAt(ctx context.Context, caller things.Caller, workspace string) (SessionDefaultsSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return SessionDefaultsSnapshot{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	rows, err := w.ThingsList(caller, ws, sessions.SessionDefaultsKind.Name, "")
	if err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	snap := SessionDefaultsSnapshot{
		Workspace: ws,
		First:     true,
		Defaults:  sessions.FirstDefaults,
		Machines:  usableMachines(w, caller, ws),
	}
	linkedHere := false
	for _, row := range rows {
		if row.Kind == sessions.SessionDefaultsKind.Name && row.Depth == 0 {
			linkedHere = true
		}
	}
	if ans := w.Answers(ws, caller)[ws]; ans != nil && !linkedHere {
		snap.MayMake = things.MayMake(ans.Makes, sessions.SessionDefaultsKind.Name)
	}
	nearest := nearestDefaultsRow(rows)
	if nearest == nil {
		return snap, nil
	}
	snap.Thing = nearest.Thing
	snap.Name = nearest.Name
	snap.Depth = nearest.Depth
	snap.Here = nearest.Depth == 0
	snap.First = false
	snap.CanEdit = slices.Contains(nearest.Ticks, "edit")
	err = r.withDefaultsStore(ctx, func(callCtx context.Context, ref *chordhost.Reference) error {
		d, err := readStoredDefaults(callCtx, ref, nearest.Thing)
		if err != nil {
			return err
		}
		snap.Defaults = d
		return nil
	})
	if err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	return snap, nil
}

// validateModelChoice bounds a ModelChoice (provider/model ids and a known thinking level).
func validateModelChoice(m *sessions.ModelChoice) error {
	if m == nil {
		return nil
	}
	provider := strings.TrimSpace(string(m.Provider))
	model := strings.TrimSpace(string(m.Model))
	if provider == "" || model == "" || len(provider) > maxDefaultsIDLen || len(model) > maxDefaultsIDLen ||
		strings.ContainsRune(provider, 0) || strings.ContainsRune(model, 0) {
		return things.InvalidArgs("sessions: a model needs a provider and a model id (1..200 characters each)")
	}
	if !slices.Contains(sessionThinkingLevels, string(m.Thinking)) {
		return things.InvalidArgs("sessions: unknown thinking level " + string(m.Thinking))
	}
	m.Provider = sessions.ProviderID(provider)
	m.Model = sessions.ModelID(model)
	return nil
}

// validateLocation requires a usable machine and a full folder path ("The folder must be a full path.").
func validateLocation(l *sessions.Location, machines []SessionDefaultsMachine) error {
	if l == nil {
		return nil
	}
	machine := strings.TrimSpace(string(l.Machine))
	usable := false
	for _, m := range machines {
		if m.Thing == machine {
			usable = true
			break
		}
	}
	if !usable {
		return things.InvalidArgs("sessions: that machine is not usable here")
	}
	folder, err := ValidateAbsFolderPath(string(l.Folder))
	if err != nil {
		return things.InvalidArgs("The folder must be a full path.")
	}
	l.Machine = sessions.MachineID(machine)
	l.Folder = sessions.FolderPath(folder)
	return nil
}

// SetSessionDefaultsFields applies `fields` to the SessionDefaults thing `thing` at
// workspace (upstream `edit.setFields`: only the named fields change), requiring Edit.
func (r *Runtime) SetSessionDefaultsFields(ctx context.Context, caller things.Caller, workspace, thing string, fields SessionDefaultsFields) (SessionDefaultsSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return SessionDefaultsSnapshot{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	rows, err := w.ThingsList(caller, ws, sessions.SessionDefaultsKind.Name, "")
	if err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	var target *things.ThingListRow
	for i := range rows {
		if rows[i].Thing == thing && rows[i].Kind == sessions.SessionDefaultsKind.Name {
			target = &rows[i]
			break
		}
	}
	if target == nil {
		return SessionDefaultsSnapshot{}, things.Denied("things: not given", things.Message(things.MsgNotGiven))
	}
	if !slices.Contains(target.Ticks, "edit") {
		return SessionDefaultsSnapshot{}, things.Denied("sessions: you may not edit these session defaults", things.Message(things.MsgNotGiven))
	}
	if fields.HasModel {
		if err := validateModelChoice(fields.Model); err != nil {
			return SessionDefaultsSnapshot{}, err
		}
	}
	if fields.HasLocation {
		if err := validateLocation(fields.Location, usableMachines(w, caller, ws)); err != nil {
			return SessionDefaultsSnapshot{}, err
		}
	}
	r.defaultsMu.Lock()
	err = r.withDefaultsStore(ctx, func(callCtx context.Context, ref *chordhost.Reference) error {
		cur, err := readStoredDefaults(callCtx, ref, thing)
		if err != nil {
			return err
		}
		if fields.HasModel {
			cur.Model = fields.Model
		}
		if fields.HasLocation {
			cur.Location = fields.Location
		}
		if fields.HasShared {
			cur.Shared = fields.Shared
		}
		_, err = ref.Call("set", delta.JsonObjectOf("sessionDefaults", thing, "defaults", cur.ToJSON()), callCtx)
		return err
	})
	r.defaultsMu.Unlock()
	if err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	return r.SessionDefaultsAt(ctx, caller, ws)
}

// MakeSessionDefaults makes a SessionDefaults thing at workspace carrying `defaults`
// (upstream DefaultsMake: the whole defaults handed to the making hook).
func (r *Runtime) MakeSessionDefaults(ctx context.Context, caller things.Caller, workspace, name string, defaults sessions.SessionDefaults) (SessionDefaultsSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return SessionDefaultsSnapshot{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	if r.chordHost() == nil {
		return SessionDefaultsSnapshot{}, ErrChordStoreUnavailable
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Session defaults"
	}
	if len(name) > maxDefaultsNameLen {
		return SessionDefaultsSnapshot{}, things.InvalidArgs("things: name must be 1..200 chars")
	}
	if err := validateModelChoice(defaults.Model); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	if err := validateLocation(defaults.Location, usableMachines(w, caller, ws)); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	input := delta.JsonObjectOf("defaults", defaults.ToJSON())
	if _, err := w.MakeThing(caller, ws, sessions.SessionDefaultsKind.Name, name, input, things.Without{}, false); err != nil {
		return SessionDefaultsSnapshot{}, err
	}
	return r.SessionDefaultsAt(ctx, caller, ws)
}

// ─── Notebooks ──────────────────────────────────────────────────────────────

// NotebookRow is one notebook (`p4.notes.notes` thing) reaching a workspace.
type NotebookRow struct {
	Thing    string `json:"thing"`
	Name     string `json:"name"`
	Depth    int    `json:"depth"`
	Here     bool   `json:"here"`
	CanRead  bool   `json:"canRead"`
	CanWrite bool   `json:"canWrite"`
}

// NotebooksSnapshot lists the notebooks a caller sees at a workspace.
type NotebooksSnapshot struct {
	Workspace string        `json:"workspace"`
	Notebooks []NotebookRow `json:"notebooks"`
	MayMake   bool          `json:"mayMake"`
}

// NotesPageAnswer is one stateless page of a notebook plus the caller's Write tick.
type NotesPageAnswer struct {
	Workspace string       `json:"workspace"`
	Notebook  string       `json:"notebook"`
	Order     string       `json:"order"`
	Rows      []notes.Note `json:"rows"`
	Next      string       `json:"next,omitempty"`
	CanWrite  bool         `json:"canWrite"`
}

func notebookTicks(row things.ThingListRow) (bool, bool) {
	write := slices.Contains(row.Ticks, notes.TickWrite)
	read := write || slices.Contains(row.Ticks, notes.TickRead)
	return read, write
}

// ListNotebooks returns the non-hidden notebooks reaching workspace for caller.
func (r *Runtime) ListNotebooks(caller things.Caller, workspace string) (NotebooksSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return NotebooksSnapshot{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return NotebooksSnapshot{}, err
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	rows, err := w.ThingsList(caller, ws, notes.NotesKind.Name, "")
	if err != nil {
		return NotebooksSnapshot{}, err
	}
	snap := NotebooksSnapshot{Workspace: ws, Notebooks: []NotebookRow{}}
	for _, row := range rows {
		if row.Hidden || row.Kind != notes.NotesKind.Name {
			continue
		}
		read, write := notebookTicks(row)
		if !read {
			continue
		}
		snap.Notebooks = append(snap.Notebooks, NotebookRow{
			Thing: row.Thing, Name: row.Name, Depth: row.Depth, Here: row.Depth == 0,
			CanRead: read, CanWrite: write,
		})
	}
	slices.SortStableFunc(snap.Notebooks, func(a, b NotebookRow) int {
		if a.Depth != b.Depth {
			return a.Depth - b.Depth
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if ans := w.Answers(ws, caller)[ws]; ans != nil {
		snap.MayMake = things.MayMake(ans.Makes, notes.NotesKind.Name)
	}
	return snap, nil
}

// MakeNotebook makes a notebook at workspace, optionally with a first note (upstream
// NotesKind input `{text?}`), authored by the caller.
func (r *Runtime) MakeNotebook(ctx context.Context, caller things.Caller, workspace, name, firstText string) (NotebookRow, error) {
	w := r.ThingsWorld()
	if w == nil {
		return NotebookRow{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return NotebookRow{}, err
	}
	svc := r.notesSvc()
	if svc == nil {
		return NotebookRow{}, ErrChordStoreUnavailable
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxDefaultsNameLen {
		return NotebookRow{}, things.InvalidArgs("things: name must be 1..200 chars")
	}
	if firstText != "" {
		if strings.TrimSpace(firstText) == "" || len(firstText) < notes.NoteTextMin || len(firstText) > notes.NoteTextMax {
			return NotebookRow{}, things.InvalidArgs("notes: a note is 1..10000 characters")
		}
	}
	thing, err := w.MakeThing(caller, ws, notes.NotesKind.Name, name, nil, things.Without{}, false)
	if err != nil {
		return NotebookRow{}, err
	}
	if firstText != "" {
		if err := svc.MakingWithCaller(ctx, thing, map[string]any{"text": firstText}, caller); err != nil {
			_, _ = w.UnlinkThing(things.ServerCaller(), ws, thing, "delete")
			return NotebookRow{}, err
		}
	}
	snap, err := r.ListNotebooks(caller, ws)
	if err != nil {
		return NotebookRow{}, err
	}
	for _, nb := range snap.Notebooks {
		if nb.Thing == thing {
			return nb, nil
		}
	}
	return NotebookRow{Thing: thing, Name: name, Here: true}, nil
}

// notebookAt resolves a notebook row reaching workspace for caller (non-oracle: a notebook
// the caller cannot see answers "not given").
func (r *Runtime) notebookAt(caller things.Caller, workspace, notebook string) (*notes.Service, string, NotebookRow, error) {
	w := r.ThingsWorld()
	if w == nil {
		return nil, "", NotebookRow{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return nil, "", NotebookRow{}, err
	}
	svc := r.notesSvc()
	if svc == nil {
		return nil, "", NotebookRow{}, ErrChordStoreUnavailable
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	snap, err := r.ListNotebooks(caller, ws)
	if err != nil {
		return nil, "", NotebookRow{}, err
	}
	for _, nb := range snap.Notebooks {
		if nb.Thing == notebook {
			return svc, ws, nb, nil
		}
	}
	return nil, "", NotebookRow{}, things.Denied("things: not given", things.Message(things.MsgNotGiven))
}

func requireWrite(nb NotebookRow) error {
	if !nb.CanWrite {
		return things.Denied("notes: you may not write in this notebook", things.Message(things.MsgNotGiven))
	}
	return nil
}

// NotesPage reads one page of a notebook in its current order (cursor `after`).
func (r *Runtime) NotesPage(ctx context.Context, caller things.Caller, workspace, notebook, after string) (NotesPageAnswer, error) {
	svc, ws, nb, err := r.notebookAt(caller, workspace, notebook)
	if err != nil {
		return NotesPageAnswer{}, err
	}
	var afterPtr *string
	if after != "" {
		afterPtr = &after
	}
	page, err := svc.Page(ctx, things.ServerCaller(), ws, notebook, afterPtr)
	if err != nil {
		return NotesPageAnswer{}, err
	}
	rows := page.Rows
	if rows == nil {
		rows = []notes.Note{}
	}
	return NotesPageAnswer{
		Workspace: ws, Notebook: notebook, Order: string(page.Order), Rows: rows, Next: page.Next, CanWrite: nb.CanWrite,
	}, nil
}

// AddNote adds a note to notebook authored by caller (requires Write).
func (r *Runtime) AddNote(ctx context.Context, caller things.Caller, workspace, notebook, text string) (string, error) {
	svc, ws, nb, err := r.notebookAt(caller, workspace, notebook)
	if err != nil {
		return "", err
	}
	if err := requireWrite(nb); err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" || len(text) > notes.NoteTextMax {
		return "", things.InvalidArgs("notes: a note is 1..10000 characters")
	}
	return svc.Add(ctx, caller, ws, notebook, text)
}

// EditNote replaces a note's text (requires Write); the note's author becomes the caller.
func (r *Runtime) EditNote(ctx context.Context, caller things.Caller, workspace, notebook, note, text string) error {
	svc, ws, nb, err := r.notebookAt(caller, workspace, notebook)
	if err != nil {
		return err
	}
	if err := requireWrite(nb); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" || len(text) > notes.NoteTextMax {
		return things.InvalidArgs("notes: a note is 1..10000 characters")
	}
	return svc.Edit(ctx, caller, ws, notebook, note, text)
}

// RemoveNote deletes a note (requires Write).
func (r *Runtime) RemoveNote(ctx context.Context, caller things.Caller, workspace, notebook, note string) error {
	svc, ws, nb, err := r.notebookAt(caller, workspace, notebook)
	if err != nil {
		return err
	}
	if err := requireWrite(nb); err != nil {
		return err
	}
	return svc.Remove(ctx, things.ServerCaller(), ws, notebook, note)
}

// SetNotesOrder sets a notebook's order ("newest" | "oldest"; requires Write).
func (r *Runtime) SetNotesOrder(ctx context.Context, caller things.Caller, workspace, notebook, order string) error {
	svc, ws, nb, err := r.notebookAt(caller, workspace, notebook)
	if err != nil {
		return err
	}
	if err := requireWrite(nb); err != nil {
		return err
	}
	o := notes.NotesOrder(order)
	if !o.Valid() {
		return things.InvalidArgs("notes: order is newest or oldest")
	}
	return svc.SetOrder(ctx, things.ServerCaller(), ws, notebook, o)
}

// ─── Follow-folder move option (apps/p4/plugins/sessions/follow-folder.ts) ───

// FollowFolderOffer describes the optional post-move folder relocation for a
// SessionWorkspace moved into a workspace whose nearest defaults specify a folder.
type FollowFolderOffer struct {
	Offered     bool   `json:"offered"`
	Key         string `json:"key,omitempty"`
	Label       string `json:"label,omitempty"`
	Machine     string `json:"machine,omitempty"`
	MachineName string `json:"machineName,omitempty"`
	Folder      string `json:"folder,omitempty"`
}

func (r *Runtime) resolveSessionDefaultsForFollow(ctx context.Context, caller things.Caller, workspace, toParent string) (string, string, SessionDefaultsSnapshot, error) {
	w := r.ThingsWorld()
	if w == nil {
		return "", "", SessionDefaultsSnapshot{}, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return "", "", SessionDefaultsSnapshot{}, err
	}
	ws := strings.TrimSpace(workspace)
	dest := strings.TrimSpace(toParent)
	if ws == "" || dest == "" {
		return "", "", SessionDefaultsSnapshot{}, things.InvalidArgs("sessions: workspace and to are required")
	}
	wsInfo, err := w.WorkspaceInfo(caller, ws)
	if err != nil || wsInfo == nil || !wsInfo.Present {
		return "", "", SessionDefaultsSnapshot{}, things.Denied("things: not given", things.Message(things.MsgNotGiven))
	}
	if wsInfo.Kind != sessions.SessionWorkspace.Name {
		return "", "", SessionDefaultsSnapshot{}, nil
	}
	// Caller must hold configure on the session's AgentKind thing.
	agentRows, err := w.ThingsList(caller, ws, sessions.AgentKind.Name, "")
	if err != nil {
		return "", "", SessionDefaultsSnapshot{}, err
	}
	var agentThing string
	for _, row := range agentRows {
		if row.Kind == sessions.AgentKind.Name && slices.Contains(row.Ticks, "configure") {
			agentThing = row.Thing
			break
		}
	}
	if agentThing == "" {
		return "", "", SessionDefaultsSnapshot{}, nil
	}
	snap, err := r.SessionDefaultsAt(ctx, caller, dest)
	if err != nil {
		return "", "", SessionDefaultsSnapshot{}, err
	}
	return ws, agentThing, snap, nil
}

func (r *Runtime) readAgentLocation(ctx context.Context, sessionWS string) (machine string, folder string, mainConv string) {
	h := r.chordHost()
	if h == nil {
		return "", "", ""
	}
	callCtx, cancel := context.WithTimeout(ctx, storeCallTimeout)
	defer cancel()
	ref, err := h.Get(callCtx, sessions.AgentStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		return "", "", ""
	}
	defer ref.Release()
	q, ok := ref.Queries("agents")["ofSession"]
	if !ok {
		return "", "", ""
	}
	page, err := q.Page(delta.JsonObjectOf("session", sessionWS), 1, callCtx, contracts.QueryPageOptions{})
	if err != nil || len(page.Items) == 0 {
		return "", "", ""
	}
	row, _ := page.Items[0].(*delta.JsonObject)
	if row == nil {
		return "", "", ""
	}
	mainConv, _ = row.Value("mainConversation").(string)
	if loc, ok := row.Value("location").(*delta.JsonObject); ok && loc != nil {
		if inner, ok := loc.Value("location").(*delta.JsonObject); ok && inner != nil {
			machine, _ = inner.Value("machine").(string)
			folder, _ = inner.Value("folder").(string)
		} else {
			machine, _ = loc.Value("machine").(string)
			folder, _ = loc.Value("folder").(string)
		}
	}
	return machine, folder, mainConv
}

// CheckFollowFolder reports whether moving session workspace `workspace` under `toParent`
// should offer switching its working folder to `toParent`'s nearest session defaults.
func (r *Runtime) CheckFollowFolder(ctx context.Context, caller things.Caller, workspace, toParent string) (FollowFolderOffer, error) {
	ws, agentThing, snap, err := r.resolveSessionDefaultsForFollow(ctx, caller, workspace, toParent)
	if err != nil {
		return FollowFolderOffer{}, err
	}
	if ws == "" || agentThing == "" || snap.Defaults.Location == nil {
		return FollowFolderOffer{Offered: false}, nil
	}
	targetMachine := string(snap.Defaults.Location.Machine)
	targetFolder := string(snap.Defaults.Location.Folder)
	if targetMachine == "" || targetFolder == "" {
		return FollowFolderOffer{Offered: false}, nil
	}
	machineName := ""
	for _, m := range snap.Machines {
		if m.Thing == targetMachine {
			machineName = m.Name
			break
		}
	}
	if machineName == "" {
		return FollowFolderOffer{Offered: false}, nil
	}
	curMachine, curFolder, _ := r.readAgentLocation(ctx, ws)
	if curMachine == targetMachine && curFolder == targetFolder {
		return FollowFolderOffer{Offered: false}, nil
	}
	return FollowFolderOffer{
		Offered:     true,
		Key:         "followFolder",
		Label:       "Work in the new place's folder (" + machineName + ":" + targetFolder + ")",
		Machine:     targetMachine,
		MachineName: machineName,
		Folder:      targetFolder,
	}, nil
}

// ApplyFollowFolder updates a moved SessionWorkspace's AgentStore location to match
// the nearest defaults at `toParent`.
func (r *Runtime) ApplyFollowFolder(ctx context.Context, caller things.Caller, workspace, toParent string) (FollowFolderOffer, error) {
	ws, agentThing, snap, err := r.resolveSessionDefaultsForFollow(ctx, caller, workspace, toParent)
	if err != nil {
		return FollowFolderOffer{}, err
	}
	if ws == "" || agentThing == "" {
		return FollowFolderOffer{}, things.Denied("sessions: you may not configure this session's agents", things.Message(things.MsgNotGiven))
	}
	if snap.Defaults.Location == nil {
		return FollowFolderOffer{Offered: false}, nil
	}
	h := r.chordHost()
	if h == nil {
		return FollowFolderOffer{}, ErrChordStoreUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, storeCallTimeout)
	defer cancel()
	ref, err := h.Get(callCtx, sessions.AgentStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		return FollowFolderOffer{}, err
	}
	defer ref.Release()
	_, _, mainConv := r.readAgentLocation(callCtx, ws)
	args := delta.JsonObjectOf(
		"agentThing", agentThing,
		"location", sessions.LocationToJSON(snap.Defaults.Location),
	)
	if mainConv != "" {
		args.Set("conversation", mainConv)
	}
	if _, err := ref.Call("moveLocation", args, callCtx); err != nil {
		return FollowFolderOffer{}, err
	}
	machineName := string(snap.Defaults.Location.Machine)
	for _, m := range snap.Machines {
		if m.Thing == string(snap.Defaults.Location.Machine) {
			machineName = m.Name
			break
		}
	}
	return FollowFolderOffer{
		Offered:     true,
		Key:         "followFolder",
		Machine:     string(snap.Defaults.Location.Machine),
		MachineName: machineName,
		Folder:      string(snap.Defaults.Location.Folder),
	}, nil
}

// ─── Backup settings (apps/p4/plugins/backup/backup-settings.tsx) ────────────

// BackupSettingsSnapshot is the BackupSettings view state for a caller at a workspace.
type BackupSettingsSnapshot struct {
	Workspace string                   `json:"workspace"`
	BackupID  string                   `json:"backupId"`
	CanManage bool                     `json:"canManage"`
	Enabled   bool                     `json:"enabled"`
	Target    *backup.ChosenTarget     `json:"target"`
	Server    *backup.BackupStatus     `json:"server"`
	Counts    backup.Counts            `json:"counts"`
	Machines  []SessionDefaultsMachine `json:"machines"`
}

// BackupSessionItem is one row in a collapsible BackupSettings state fold.
type BackupSessionItem struct {
	Session   string             `json:"session"`
	Name      string             `json:"name"`
	State     backup.BackupState `json:"state"`
	ChangedAt int64              `json:"changedAt"`
}

// BackupSessionsPage is one page of sessions in a given backup state.
type BackupSessionsPage struct {
	State string              `json:"state"`
	Rows  []BackupSessionItem `json:"rows"`
	Next  string              `json:"next,omitempty"`
	More  bool                `json:"moreAfter"`
}

func (r *Runtime) resolveBackupThing(caller things.Caller, workspace string) (*backup.Service, string, string, bool, error) {
	w := r.ThingsWorld()
	if w == nil {
		return nil, "", "", false, errors.New("things world not initialized")
	}
	if err := requireCaller(caller); err != nil {
		return nil, "", "", false, err
	}
	svc := r.backupSvc()
	if svc == nil || svc.Store == nil {
		return nil, "", "", false, ErrChordStoreUnavailable
	}
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		ws = w.Pi()
	}
	rows, err := w.ThingsList(caller, ws, backup.BackupKind.Name, "")
	if err != nil {
		return nil, "", "", false, err
	}
	for _, row := range rows {
		if row.Kind == backup.BackupKind.Name && !row.Hidden {
			return svc, ws, row.Thing, slices.Contains(row.Ticks, backup.TickManage), nil
		}
	}
	return nil, "", "", false, things.Denied("things: not given", things.Message(things.MsgNotGiven))
}

// BackupSettings returns the BackupSettings overview, usable machines, and Manage permission.
func (r *Runtime) BackupSettings(caller things.Caller, workspace string) (BackupSettingsSnapshot, error) {
	svc, ws, backupID, canManage, err := r.resolveBackupThing(caller, workspace)
	if err != nil {
		return BackupSettingsSnapshot{}, err
	}
	snap := BackupSettingsSnapshot{
		Workspace: ws,
		BackupID:  backupID,
		CanManage: canManage,
		Machines:  usableMachines(r.ThingsWorld(), caller, ws),
	}
	if !canManage {
		return snap, nil
	}
	ov, err := svc.Overview(caller, ws, backupID)
	if err != nil {
		return BackupSettingsSnapshot{}, err
	}
	snap.Enabled = ov.Enabled
	snap.Target = ov.Target
	snap.Server = ov.Server
	snap.Counts = ov.Counts
	return snap, nil
}

// SetBackupEnabled enables or pauses continuous backup (requires Manage on BackupKind).
func (r *Runtime) SetBackupEnabled(ctx context.Context, caller things.Caller, workspace string, enabled bool) (BackupSettingsSnapshot, error) {
	svc, ws, backupID, canManage, err := r.resolveBackupThing(caller, workspace)
	if err != nil {
		return BackupSettingsSnapshot{}, err
	}
	if !canManage {
		return BackupSettingsSnapshot{}, things.Denied("backup: Manage on the backup thing only", things.Message(things.MsgNotGiven))
	}
	if err := svc.SetEnabled(ctx, caller, ws, backupID, enabled); err != nil {
		return BackupSettingsSnapshot{}, err
	}
	return r.BackupSettings(caller, ws)
}

// SetBackupTarget configures or clears the folder backup target (requires Manage).
func (r *Runtime) SetBackupTarget(ctx context.Context, caller things.Caller, workspace, machine, folder string) (BackupSettingsSnapshot, error) {
	svc, ws, backupID, canManage, err := r.resolveBackupThing(caller, workspace)
	if err != nil {
		return BackupSettingsSnapshot{}, err
	}
	if !canManage {
		return BackupSettingsSnapshot{}, things.Denied("backup: Manage on the backup thing only", things.Message(things.MsgNotGiven))
	}
	machine = strings.TrimSpace(machine)
	folder = strings.TrimSpace(folder)
	if machine == "" && folder == "" {
		if err := svc.SetTarget(ctx, caller, ws, backupID, nil); err != nil {
			return BackupSettingsSnapshot{}, err
		}
		return r.BackupSettings(caller, ws)
	}
	machines := usableMachines(r.ThingsWorld(), caller, ws)
	usable := false
	for _, m := range machines {
		if m.Thing == machine {
			usable = true
			break
		}
	}
	if !usable {
		return BackupSettingsSnapshot{}, things.InvalidArgs("backup: choose a usable machine")
	}
	cleanFolder, err := ValidateAbsFolderPath(folder)
	if err != nil {
		return BackupSettingsSnapshot{}, things.InvalidArgs("The folder must be a full path.")
	}
	choice := &backup.TargetChoice{
		Type: "folder",
		Settings: map[string]any{
			"machine": machine,
			"path":    cleanFolder,
		},
	}
	if err := svc.SetTarget(ctx, caller, ws, backupID, choice); err != nil {
		return BackupSettingsSnapshot{}, err
	}
	return r.BackupSettings(caller, ws)
}

// ListBackupSessions returns one paginated slice of backup session rows in `state`.
func (r *Runtime) ListBackupSessions(ctx context.Context, caller things.Caller, workspace, state, after string, limit int) (BackupSessionsPage, error) {
	svc, _, _, canManage, err := r.resolveBackupThing(caller, workspace)
	if err != nil {
		return BackupSessionsPage{}, err
	}
	if !canManage {
		return BackupSessionsPage{}, things.Denied("backup: Manage on the backup thing only", things.Message(things.MsgNotGiven))
	}
	sk := backup.StateKind(strings.TrimSpace(state))
	if !sk.Valid() {
		return BackupSessionsPage{}, things.InvalidArgs("backup: state must be synced, retrying, paused, or stopped")
	}
	if limit <= 0 || limit > backup.BackupsListPageSize {
		limit = backup.BackupsListPageSize
	}
	rows, next, err := svc.Store.StatesInState(ctx, sk, limit, after)
	if err != nil {
		return BackupSessionsPage{}, err
	}
	w := r.ThingsWorld()
	out := make([]BackupSessionItem, 0, len(rows))
	for _, row := range rows {
		name := row.Session
		if w != nil {
			if info, infoErr := w.WorkspaceInfo(caller, row.Session); infoErr == nil && info != nil && info.Name != "" {
				name = info.Name
			}
		}
		out = append(out, BackupSessionItem{
			Session:   row.Session,
			Name:      name,
			State:     row.State,
			ChangedAt: row.ChangedAt,
		})
	}
	return BackupSessionsPage{
		State: string(sk),
		Rows:  out,
		Next:  next,
		More:  next != "",
	}, nil
}
