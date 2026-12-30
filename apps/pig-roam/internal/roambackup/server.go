package roambackup

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
	"github.com/google/uuid"
)

// NoManageMessage is the denial text for callers without Manage on the backup thing.
// Upstream: apps/p4/plugins/backup/server.ts (`NO_MANAGE`).
const NoManageMessage = "backup: Manage on the backup thing only"

// WorkerOnlyMessage is the denial text for non-worker principals opening SessionBackup.
// Upstream: apps/p4/plugins/backup/server.ts.
const WorkerOnlyMessage = "backup: a session's worker only"

// ListPageSize is how many sessions BackupsList loads at a time.
// Upstream: apps/p4/plugins/backup/server.ts (`PAGE = 50`).
const ListPageSize = 50

// Principal identifies a caller reaching the backup server facet (person, worker, or server).
type Principal struct {
	Kind    string // "person" | "worker" | "server"
	Person  string
	Name    string
	Session string
}

// PersonPrincipal constructs a person Principal.
func PersonPrincipal(person, name string) Principal {
	return Principal{Kind: "person", Person: person, Name: name}
}

// WorkerPrincipal constructs a session worker Principal.
func WorkerPrincipal(session string) Principal {
	return Principal{Kind: "worker", Session: session}
}

func (p Principal) toThingsCaller() things.Caller {
	switch p.Kind {
	case "server":
		return things.Caller{Kind: "server"}
	case "person":
		return things.Caller{Kind: "person", Person: p.Person}
	default:
		return things.Caller{Kind: "agent", Session: p.Session}
	}
}

// Persisted Chord tables and documents for `pi.backup.store`.
// Upstream: apps/p4/plugins/backup/store.ts.
var (
	SettingsDocument = mustDefineDocument(PluginID("settings"), documents.DocumentOptions{
		Schema:         contracts.Obj(contracts.Prop("enabled", contracts.Bool())),
		Version:        1,
		Initial:        func() *delta.JsonObject { return delta.JsonObjectOf("enabled", false) },
		Persist:        true,
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
	})

	CountsDocument = mustDefineDocument(PluginID("counts"), documents.DocumentOptions{
		Schema:  CountsSchema,
		Version: 1,
		Initial: func() *delta.JsonObject {
			return delta.JsonObjectOf("synced", 0, "retrying", 0, "paused", 0, "stopped", 0)
		},
		Persist:        true,
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool { return true },
	})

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
)

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("roambackup: define table %s: %v", name, err))
	}
	return def
}

func mustDefineDocument(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("roambackup: define document %s: %v", name, err))
	}
	return def
}

// StoreService manages the Pi's backup settings (`enabled`, `target`), per-session stored states,
// and state counts.
// Upstream: apps/p4/plugins/backup/store.ts (`BackupStore`).
type StoreService struct {
	targets       *TargetRegistry
	sessionExists func(ctx context.Context, session string) (bool, error)
	now           func() int64

	mu       sync.RWMutex
	enabled  bool
	target   *ChosenTarget
	counts   Counts
	sessions map[string]*storedSessionRow
}

type storedSessionRow struct {
	session   string
	kind      string // StateKind or "none"
	state     *BackupState
	changedAt int64
}

// StoreServiceOptions configures NewStoreService.
type StoreServiceOptions struct {
	Targets       *TargetRegistry
	SessionExists func(ctx context.Context, session string) (bool, error)
	Now           func() int64
}

// NewStoreService constructs an in-memory StoreService aligned with `pi.backup.store`.
func NewStoreService(opts StoreServiceOptions) *StoreService {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	return &StoreService{
		targets:       opts.Targets,
		sessionExists: opts.SessionExists,
		now:           nowFn,
		sessions:      make(map[string]*storedSessionRow),
	}
}

func (s *StoreService) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enabled
}

func (s *StoreService) SetEnabled(on bool) {
	s.mu.Lock()
	s.enabled = on
	s.mu.Unlock()
}

func (s *StoreService) Target() *ChosenTarget {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.target == nil {
		return nil
	}
	cp := *s.target
	return &cp
}

// SetTarget validates, completes, and opens choice once before persisting; keeps the existing
// BackupTargetID when the new choice names the same place, or allocates a new BackupTargetID otherwise.
func (s *StoreService) SetTarget(ctx context.Context, choice *TargetChoice) error {
	if choice == nil {
		s.mu.Lock()
		s.target = nil
		s.mu.Unlock()
		return nil
	}
	completed := *choice
	if s.targets != nil {
		var err error
		completed, err = s.targets.CompleteChoice(ctx, *choice)
		if err != nil {
			return err
		}
		opened, err := s.targets.OpenChoice(ctx, completed)
		if err != nil {
			return err
		}
		if opened.Kind != "open" {
			return data.Invalid("args", fmt.Sprintf("backup: target %s did not open", completed.Type), messageDetails(*opened.Message))
		}
		if opened.Target != nil && opened.Target.Close != nil {
			_ = opened.Target.Close(ctx)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var targetID BackupTargetID
	if s.target != nil && s.target.Type == completed.Type && s.targets != nil {
		if tt, ok := s.targets.Get(completed.Type); ok && tt.SamePlace != nil && tt.SamePlace(s.target.Settings, completed.Settings) {
			targetID = s.target.Target
		}
	}
	if targetID == "" {
		targetID = BackupTargetID(uuid.NewString())
	}
	s.target = &ChosenTarget{
		Target:   targetID,
		Type:     completed.Type,
		Settings: completed.Settings,
	}
	return nil
}

func (s *StoreService) Counts() Counts {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.counts
}

// Track records that session's upload has begun if it does not yet have a row.
func (s *StoreService) Track(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[session]; !exists {
		s.sessions[session] = &storedSessionRow{session: session, kind: "none"}
	}
}

// Has reports whether session has a backup row.
func (s *StoreService) Has(session string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.sessions[session]
	return ok
}

// Report persists session's state when it is not `uploading` and differs from the stored state,
// updating Counts atomically.
func (s *StoreService) Report(ctx context.Context, session string, status BackupStatus) error {
	if status.State.Kind == "uploading" {
		return nil
	}
	kind := StateKind(status.State.Kind)
	if !kind.Valid() {
		return data.Invalid("args", fmt.Sprintf("backup: invalid state kind %q", status.State.Kind))
	}
	if s.sessionExists != nil {
		ok, err := s.sessionExists(ctx, session)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
	}
	nextState := BackupState{Kind: kind, Reason: status.State.Reason, Error: status.State.Error}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.sessions[session]
	if prev != nil && prev.state != nil && *prev.state == nextState {
		return nil
	}
	changedAt := status.ReportedAt
	if changedAt == 0 {
		changedAt = s.now()
	}
	if prev != nil && prev.state != nil {
		if prev.state.Kind == nextState.Kind {
			changedAt = prev.changedAt
		} else {
			adjustCount(&s.counts, prev.state.Kind, -1)
			adjustCount(&s.counts, nextState.Kind, 1)
		}
	} else {
		adjustCount(&s.counts, nextState.Kind, 1)
	}
	s.sessions[session] = &storedSessionRow{
		session:   session,
		kind:      string(nextState.Kind),
		state:     &nextState,
		changedAt: changedAt,
	}
	return nil
}

// Forget removes session's row and decrements Counts if it had a stored state.
func (s *StoreService) Forget(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.sessions[session]
	if prev == nil {
		return
	}
	if prev.state != nil {
		adjustCount(&s.counts, prev.state.Kind, -1)
	}
	delete(s.sessions, session)
}

// StatesInState returns rows in state kind ordered by changedAt ascending (longest in state first),
// up to limit, plus whether more rows exist after the page.
func (s *StoreService) StatesInState(kind StateKind, limit int) ([]SessionBackupRow, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var matched []SessionBackupRow
	for _, r := range s.sessions {
		if r.state != nil && r.state.Kind == kind {
			matched = append(matched, SessionBackupRow{
				Session:   r.session,
				State:     *r.state,
				ChangedAt: r.changedAt,
			})
		}
	}
	slices.SortFunc(matched, func(a, b SessionBackupRow) int {
		if a.ChangedAt != b.ChangedAt {
			if a.ChangedAt < b.ChangedAt {
				return -1
			}
			return 1
		}
		if a.Session < b.Session {
			return -1
		}
		if a.Session > b.Session {
			return 1
		}
		return 0
	})
	if limit > 0 && len(matched) > limit {
		return matched[:limit], true
	}
	return matched, false
}

func adjustCount(c *Counts, kind StateKind, delta int) {
	switch kind {
	case StateSynced:
		c.Synced += delta
	case StateRetrying:
		c.Retrying += delta
	case StatePaused:
		c.Paused += delta
	case StateStopped:
		c.Stopped += delta
	}
}

// UploadsService implements per-session serialized upload lanes over StreamedUpload.
// Upstream: apps/p4/plugins/backup/uploads.ts (`Uploads`).
type UploadsService struct {
	store         *StoreService
	targets       *TargetRegistry
	sessionExists func(ctx context.Context, session string) (bool, error)
	idleTimeout   time.Duration

	mu    sync.Mutex
	lanes map[string]*sessionUploadLane
}

type activeSlotUpload struct {
	id        UploadID
	streamed  *StreamedUpload
	finishing bool
}

type sessionUploadLane struct {
	mu      sync.Mutex
	curMu   sync.Mutex
	current *activeSlotUpload
}

// UploadsServiceOptions configures NewUploadsService.
type UploadsServiceOptions struct {
	Store         *StoreService
	Targets       *TargetRegistry
	SessionExists func(ctx context.Context, session string) (bool, error)
	IdleTimeout   time.Duration
}

// NewUploadsService constructs an UploadsService.
func NewUploadsService(opts UploadsServiceOptions) *UploadsService {
	idle := opts.IdleTimeout
	if idle <= 0 {
		idle = UploadIdleTimeout
	}
	return &UploadsService{
		store:         opts.Store,
		targets:       opts.Targets,
		sessionExists: opts.SessionExists,
		idleTimeout:   idle,
		lanes:         make(map[string]*sessionUploadLane),
	}
}

func (u *UploadsService) laneFor(session string) *sessionUploadLane {
	u.mu.Lock()
	defer u.mu.Unlock()
	l := u.lanes[session]
	if l == nil {
		l = &sessionUploadLane{}
		u.lanes[session] = l
	}
	return l
}

// Begin starts a streamed slot upload for session in its serialized lane.
func (u *UploadsService) Begin(ctx context.Context, session string, args BeginArgs) (Begun, error) {
	if args.Copy != "" && !args.Copy.Valid() {
		return Begun{}, data.Invalid("args", fmt.Sprintf("backup: invalid copy id %q", args.Copy))
	}
	lane := u.laneFor(session)
	lane.mu.Lock()
	defer lane.mu.Unlock()

	if u.sessionExists != nil {
		ok, err := u.sessionExists(ctx, session)
		if err != nil {
			return Begun{}, err
		}
		if !ok {
			return Begun{}, data.NewPluginError(ErrSessionGone, "backup: the session is deleted", messageDetails(Message(MsgNoSession)))
		}
	}
	if u.store != nil {
		u.store.Track(session)
	}
	settleLane(lane)

	var choice *TargetChoice
	if u.store != nil {
		if t := u.store.Target(); t != nil {
			c := TargetChoice{Type: t.Type, Settings: t.Settings}
			choice = &c
		}
	}
	target, err := OpenOwnersTarget(ctx, choice, u.targets)
	if err != nil {
		return Begun{}, err
	}

	remoteName := CopyName(session, args.Copy)
	streamed := NewStreamedUpload(session, func(body chordsync.SyncBody) (chordsync.PutBatchResult, error) {
		defer func() {
			if target.Close != nil {
				_ = target.Close(context.Background())
			}
		}()
		return target.Remote.PutBatch(
			context.Background(),
			remoteName,
			args.After,
			args.To,
			string(target.Device),
			body,
			chordsync.PutBatchOptions{Archive: args.Archive},
		)
	})
	if err := streamed.Ready(ctx); err != nil {
		streamed.Abort()
		_, _ = streamed.Result()
		return Begun{}, err
	}
	if streamed.Answered() {
		res, err := streamed.Result()
		if err != nil {
			return Begun{}, err
		}
		pr := putResultFromChord(res)
		return Begun{Kind: "result", Result: &pr}, nil
	}

	id := UploadID(uuid.NewString())
	cur := &activeSlotUpload{id: id, streamed: streamed}
	lane.curMu.Lock()
	lane.current = cur
	lane.curMu.Unlock()

	streamed.Watch(func() {
		lane.curMu.Lock()
		if lane.current == cur && !cur.finishing {
			cur.streamed.Abort()
		}
		lane.curMu.Unlock()
	}, u.idleTimeout)

	return Begun{Kind: "upload", Upload: id}, nil
}

// Append pushes one chunk (<= ChunkBytes) to session's active upload.
func (u *UploadsService) Append(ctx context.Context, session string, upload UploadID, chunk []byte) error {
	if len(chunk) > ChunkBytes {
		return data.Invalid("args", fmt.Sprintf("backup: chunk size %d exceeds %d", len(chunk), ChunkBytes))
	}
	lane := u.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	lane.curMu.Unlock()
	if cur == nil || cur.id != upload || cur.finishing {
		return data.Invalid("args", "backup: no such upload")
	}
	return cur.streamed.Push(ctx, chunk)
}

// Finish marks session's active upload finishing, ends its stream, and returns the PutResult.
func (u *UploadsService) Finish(ctx context.Context, session string, upload UploadID) (PutResult, error) {
	lane := u.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	if cur == nil || cur.id != upload || cur.finishing {
		lane.curMu.Unlock()
		return PutResult{}, data.Invalid("args", "backup: no such upload")
	}
	cur.finishing = true
	lane.curMu.Unlock()

	res, err := cur.streamed.End(ctx)
	lane.curMu.Lock()
	if lane.current == cur {
		lane.current = nil
	}
	lane.curMu.Unlock()
	if err != nil {
		return PutResult{}, err
	}
	return putResultFromChord(res), nil
}

// Abort aborts session's active upload if it matches and is not finishing.
func (u *UploadsService) Abort(_ context.Context, session string, upload UploadID) error {
	lane := u.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	if cur == nil || cur.id != upload || cur.finishing {
		lane.curMu.Unlock()
		return nil
	}
	lane.curMu.Unlock()
	cur.streamed.Abort()
	_, _ = cur.streamed.Result()
	lane.curMu.Lock()
	if lane.current == cur {
		lane.current = nil
	}
	lane.curMu.Unlock()
	return nil
}

// Describe writes CopyMeta for `<name>.<copy>` at the owner's target, filling copyOf and from on the server.
func (u *UploadsService) Describe(ctx context.Context, name string, copyID CopyID, at string) error {
	if !copyID.Valid() {
		return data.Invalid("args", fmt.Sprintf("backup: invalid copy id %q", copyID))
	}
	var choice *TargetChoice
	if u.store != nil {
		if t := u.store.Target(); t != nil {
			c := TargetChoice{Type: t.Type, Settings: t.Settings}
			choice = &c
		}
	}
	target, err := OpenOwnersTarget(ctx, choice, u.targets)
	if err != nil {
		return err
	}
	defer func() {
		if target.Close != nil {
			_ = target.Close(ctx)
		}
	}()
	meta := delta.JsonObjectOf(
		"copyOf", name,
		"reason", "diverged",
		"from", string(target.Device),
		"at", at,
	)
	return target.Remote.PutMeta(ctx, CopyName(name, copyID), meta)
}

// Drain waits for any active upload in session's lane to settle, aborting non-finishing uploads.
func (u *UploadsService) Drain(_ context.Context, session string) {
	lane := u.laneFor(session)
	lane.mu.Lock()
	defer lane.mu.Unlock()
	settleLane(lane)
}

// Close aborts all active uploads.
func (u *UploadsService) Close() {
	u.mu.Lock()
	lanes := make([]*sessionUploadLane, 0, len(u.lanes))
	for _, l := range u.lanes {
		lanes = append(lanes, l)
	}
	u.lanes = make(map[string]*sessionUploadLane)
	u.mu.Unlock()
	for _, l := range lanes {
		settleLane(l)
	}
}

func settleLane(lane *sessionUploadLane) {
	lane.curMu.Lock()
	cur := lane.current
	lane.curMu.Unlock()
	if cur == nil {
		return
	}
	if !cur.finishing {
		cur.streamed.Abort()
	}
	_, _ = cur.streamed.Result()
	lane.curMu.Lock()
	if lane.current == cur {
		lane.current = nil
	}
	lane.curMu.Unlock()
}

// CatchUpHook is called when a session worker reports its status (or when a session is forgotten).
type CatchUpHook interface {
	Reported(ctx context.Context, session string, status BackupStatus, target BackupTargetID) error
	Forget(ctx context.Context, session string) error
}

// ServerBackupHook abstracts the server store's own backup (`server-backup.ts`).
type ServerBackupHook interface {
	Status() *BackupStatus
	Upload(ctx context.Context) error
}

// OverviewState is the BackupKind state snapshot (`enabled`, `target`, `server`, `counts`).
type OverviewState struct {
	Enabled bool          `json:"enabled"`
	Target  *ChosenTarget `json:"target"`
	Server  *BackupStatus `json:"server"`
	Counts  Counts        `json:"counts"`
}

// Service wires the backup plugin's server facet: BackupKind, BackupsList, SessionBackup,
// Onboarding, Commands, Store, Uploads, and workspaceGone deletion.
// Upstream: apps/p4/plugins/backup/server.ts.
type Service struct {
	DataDir      string
	Device       DeviceID
	Store        *StoreService
	Uploads      *UploadsService
	Targets      *TargetRegistry
	Onboarding   *OnboardingService
	Commands     *Commands
	CatchUp      CatchUpHook
	ServerBackup ServerBackupHook
	World        *things.World
}

// ServiceOptions configures NewService.
type ServiceOptions struct {
	DataDir      string
	Targets      *TargetRegistry
	World        *things.World
	Files        chordsync.SyncFileSystem
	MachineReach backup.MachineReach
	ListMachines func(ctx context.Context) ([]MachineEntry, error)
	ThisDevice   func() string
	Restart      func()
	RestartAfter time.Duration
	CatchUp      CatchUpHook
	ServerBackup ServerBackupHook
	Now          func() int64
}

// NewService constructs a fully wired backup Service for dataDir (reading or creating `backup-device.json`,
// registering the built-in folder target when MachineReach is provided, and wiring Store, Uploads,
// Onboarding, and Commands).
func NewService(opts ServiceOptions) (*Service, error) {
	var dev DeviceID
	if opts.DataDir != "" {
		d, err := backup.ReadOrCreateDeviceID(opts.DataDir)
		if err != nil {
			return nil, err
		}
		dev = DeviceID(d)
	}
	targets := opts.Targets
	if targets == nil {
		targets = NewTargetRegistry()
	}
	if opts.MachineReach != nil {
		targets.Register(PluginName, NewFolderTargetType(opts.MachineReach, func(context.Context) (DeviceID, error) {
			return dev, nil
		}))
	}
	var sessionExists func(ctx context.Context, session string) (bool, error)
	if opts.World != nil {
		w := opts.World
		sessionExists = func(_ context.Context, session string) (bool, error) {
			info, err := w.WorkspaceInfo(things.Caller{Kind: "server"}, session)
			if err != nil {
				return false, nil
			}
			return info != nil, nil
		}
	}
	st := NewStoreService(StoreServiceOptions{
		Targets:       targets,
		SessionExists: sessionExists,
		Now:           opts.Now,
	})
	up := NewUploadsService(UploadsServiceOptions{
		Store:         st,
		Targets:       targets,
		SessionExists: sessionExists,
	})
	onb := NewOnboardingService(OnboardingOptions{
		DataDir:             opts.DataDir,
		HasSessionWorkspace: HasSessionWorkspaceInWorld(opts.World),
		Targets:             targets,
		Files:               opts.Files,
		Restart:             opts.Restart,
		RestartAfter:        opts.RestartAfter,
	})
	cmds := NewCommands(CommandsOptions{
		ListMachines: opts.ListMachines,
		ThisDevice:   opts.ThisDevice,
		Onboarding:   onb,
	})
	svc := &Service{
		DataDir:      opts.DataDir,
		Device:       dev,
		Store:        st,
		Uploads:      up,
		Targets:      targets,
		Onboarding:   onb,
		Commands:     cmds,
		CatchUp:      opts.CatchUp,
		ServerBackup: opts.ServerBackup,
		World:        opts.World,
	}
	if opts.World != nil {
		svc.RegisterWithWorld(opts.World)
	}
	return svc, nil
}

// Close releases active uploads and cancels any pending onboarding restart timer.
func (s *Service) Close() {
	if s.Uploads != nil {
		s.Uploads.Close()
	}
	if s.Onboarding != nil {
		s.Onboarding.Close()
	}
}

// RegisterWithWorld registers LiveSessionsSelection and BackupKind (with its workspaceGone deletion hook)
// on world.
// Upstream: apps/p4/plugins/backup/server.ts (`thingServer(host, BackupKind, ...)`).
func (s *Service) RegisterWithWorld(world *things.World) {
	if world == nil {
		return
	}
	s.World = world
	world.RegisterSelection(LiveSessionsSelection)
	world.RegisterKind(BackupKind, &things.KindHookSet{
		WorkspaceGone: func(workspaceID string) error {
			return s.DeleteBackupOf(context.Background(), workspaceID)
		},
	})
	_, _ = things.NewOneSeeding(world, nil).Thing(BackupKind.Name)
}

// DeleteBackupOf drains session's upload lane, deletes its backup at the target (preserving copies),
// and forgets its catch-up and state rows.
// Upstream: apps/p4/plugins/backup/deletions.ts.
func (s *Service) DeleteBackupOf(ctx context.Context, session string) error {
	if s.Uploads != nil {
		s.Uploads.Drain(ctx, session)
	}
	if s.Store != nil && s.Store.Has(session) {
		if chosen := s.Store.Target(); chosen != nil {
			choice := TargetChoice{Type: chosen.Type, Settings: chosen.Settings}
			target, err := OpenOwnersTarget(ctx, &choice, s.Targets)
			if err != nil {
				return err
			}
			delErr := target.DeleteSession(ctx, session)
			if target.Close != nil {
				_ = target.Close(ctx)
			}
			if delErr != nil {
				return delErr
			}
		}
	}
	if s.CatchUp != nil {
		if err := s.CatchUp.Forget(ctx, session); err != nil {
			return err
		}
	}
	if s.Store != nil {
		s.Store.Forget(session)
	}
	return nil
}

// CheckManage enforces that principal holds the `manage` tick on backupID in workspace.
// Upstream: apps/p4/plugins/backup/server.ts (`NO_MANAGE`, `givesTo`).
func (s *Service) CheckManage(principal Principal, workspace, backupID string) error {
	if principal.Kind == "server" {
		return nil
	}
	if principal.Kind != "person" {
		return data.Forbidden(NoManageMessage)
	}
	if s.World == nil {
		return data.Forbidden(NoManageMessage)
	}
	ans := s.World.Answers(workspace, principal.toThingsCaller())[backupID]
	if ans == nil || ans.Kind != BackupKind.Name || !slices.Contains(ans.Ticks, TickManage) {
		return data.Forbidden(NoManageMessage)
	}
	return nil
}

// Overview returns BackupKind's state snapshot for a caller holding Manage.
func (s *Service) Overview(principal Principal, workspace, backupID string) (OverviewState, error) {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return OverviewState{}, err
	}
	var srv *BackupStatus
	if s.ServerBackup != nil {
		srv = s.ServerBackup.Status()
	}
	return OverviewState{
		Enabled: s.Store.Enabled(),
		Target:  s.Store.Target(),
		Server:  srv,
		Counts:  s.Store.Counts(),
	}, nil
}

// SetEnabled sets BackupStore.enabled for a caller holding Manage.
func (s *Service) SetEnabled(principal Principal, workspace, backupID string, on bool) error {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return err
	}
	s.Store.SetEnabled(on)
	return nil
}

// SetTarget sets BackupStore.target for a caller holding Manage.
func (s *Service) SetTarget(ctx context.Context, principal Principal, workspace, backupID string, choice *TargetChoice) error {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return err
	}
	return s.Store.SetTarget(ctx, choice)
}

// IsNew reports whether this Pi is new for a caller holding Manage.
func (s *Service) IsNew(ctx context.Context, principal Principal, workspace, backupID string) (bool, error) {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return false, err
	}
	return s.Onboarding.IsNew(ctx)
}

// BackupsIn lists the backups in choice for a caller holding Manage.
func (s *Service) BackupsIn(ctx context.Context, principal Principal, workspace, backupID string, choice TargetChoice) ([]PiBackup, error) {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return nil, err
	}
	return s.Onboarding.BackupsIn(ctx, choice)
}

// Restore stages a whole-Pi restore for a caller holding Manage.
func (s *Service) Restore(ctx context.Context, principal Principal, workspace, backupID string, choice TargetChoice, device string) error {
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return err
	}
	return s.Onboarding.Restore(ctx, choice, device)
}

// BackupsListSession is a per-screen paginated view of sessions in one StateKind (`BackupsList`).
// Upstream: apps/p4/plugins/backup/server.ts (`host.serve(BackupsList, ...)`).
type BackupsListSession struct {
	mu        sync.Mutex
	svc       *Service
	principal Principal
	workspace string
	backupID  string
	state     StateKind
	pages     int
}

// OpenBackupsList admits principal via Manage on backupID in workspace and returns a paginated list session.
func (s *Service) OpenBackupsList(principal Principal, workspace, backupID string, state StateKind) (*BackupsListSession, error) {
	if !state.Valid() {
		return nil, data.Invalid("args", fmt.Sprintf("backup: invalid state %q", state))
	}
	if err := s.CheckManage(principal, workspace, backupID); err != nil {
		return nil, err
	}
	return &BackupsListSession{
		svc:       s,
		principal: principal,
		workspace: workspace,
		backupID:  backupID,
		state:     state,
		pages:     1,
	}, nil
}

// ListValue returns the currently loaded pages of BackupsList (re-checking live Manage admission).
func (l *BackupsListSession) ListValue() ([]SessionBackupRow, bool, error) {
	if err := l.svc.CheckManage(l.principal, l.workspace, l.backupID); err != nil {
		return nil, false, err
	}
	l.mu.Lock()
	limit := l.pages * ListPageSize
	l.mu.Unlock()
	rows, more := l.svc.Store.StatesInState(l.state, limit)
	return rows, more, nil
}

// More loads one additional page into BackupsList.
func (l *BackupsListSession) More() {
	l.mu.Lock()
	l.pages++
	l.mu.Unlock()
}

// WorkerSession is a session worker's admitted handle to SessionBackup (`pi.backup.session`).
// Every call operates strictly on the worker's admitted session, never an argument.
// Upstream: apps/p4/plugins/backup/server.ts (`host.serve(SessionBackup, ...)`).
type WorkerSession struct {
	svc     *Service
	session string
}

var _ SessionBackupRemote = (*WorkerSession)(nil)

// OpenWorkerSession admits a session worker principal (`kind == "worker"`) and rejects all others.
func (s *Service) OpenWorkerSession(principal Principal) (*WorkerSession, error) {
	if principal.Kind != "worker" || principal.Session == "" {
		return nil, data.Forbidden(WorkerOnlyMessage)
	}
	return &WorkerSession{svc: s, session: principal.Session}, nil
}

func (w *WorkerSession) Session() string { return w.session }
func (w *WorkerSession) Enabled() bool   { return w.svc.Store.Enabled() }
func (w *WorkerSession) Device() DeviceID {
	return w.svc.Device
}

func (w *WorkerSession) Target() BackupTargetID {
	if t := w.svc.Store.Target(); t != nil {
		return t.Target
	}
	return ""
}

// Report records the worker's BackupStatus in the store and notifies catch-up.
func (w *WorkerSession) Report(ctx context.Context, status BackupStatus, target BackupTargetID) error {
	if err := w.svc.Store.Report(ctx, w.session, status); err != nil {
		return err
	}
	if w.svc.CatchUp != nil {
		if err := w.svc.CatchUp.Reported(ctx, w.session, status, target); err != nil {
			return err
		}
	}
	return nil
}

// Begin uploads the server store first (so the session index reaches the target before the slot),
// then begins the worker's slot upload.
func (w *WorkerSession) Begin(ctx context.Context, args BeginArgs) (Begun, error) {
	if w.svc.ServerBackup != nil {
		if err := w.svc.ServerBackup.Upload(ctx); err != nil {
			return Begun{}, err
		}
	}
	return w.svc.Uploads.Begin(ctx, w.session, args)
}

func (w *WorkerSession) Append(ctx context.Context, upload UploadID, chunk []byte) error {
	return w.svc.Uploads.Append(ctx, w.session, upload, chunk)
}

func (w *WorkerSession) Finish(ctx context.Context, upload UploadID) (PutResult, error) {
	return w.svc.Uploads.Finish(ctx, w.session, upload)
}

func (w *WorkerSession) Abort(ctx context.Context, upload UploadID) error {
	return w.svc.Uploads.Abort(ctx, w.session, upload)
}

func (w *WorkerSession) Describe(ctx context.Context, copyID CopyID, at string) error {
	return w.svc.Uploads.Describe(ctx, w.session, copyID, at)
}

// ComposeBackupTargets keeps the first contributed BackupTargetType per type name (first by plugin name wins).
// Upstream: apps/p4/plugins/backup/targets.ts (`serveTargets`).
func ComposeBackupTargets(
	table registries.RegistryTable[BackupTargetType],
	_ registries.ComposeContext,
) (map[string]registries.RegistryEntry[BackupTargetType], error) {
	byName := make(map[string]registries.RegistryEntry[BackupTargetType], len(table))
	for _, item := range table {
		if _, exists := byName[item.Value.Type]; !exists {
			byName[item.Value.Type] = item
		}
	}
	return byName, nil
}

// ServeServerFacet registers BackupTargetsRegistry, OnboardingContract, BackupsList, and SessionBackup
// on a Chord FacetHost backed by svc.
// Upstream: apps/p4/plugins/backup/server.ts.
func ServeServerFacet(h host.FacetHost, svc *Service) error {
	if err := h.Serve(
		base.EraseRegistry(BackupTargetsRegistry),
		registries.RegistryProvider[BackupTargetType, map[string]registries.RegistryEntry[BackupTargetType]]{
			Compose: ComposeBackupTargets,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := ServeOnboarding(h, svc.Onboarding); err != nil {
		return err
	}
	if err := h.Serve(
		BackupsList,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			workspace, _ := params.Value("workspace").(string)
			backupID, _ := params.Value("backup").(string)
			stateKind := StateKind(fmt.Sprint(params.Value("state")))
			sess, err := svc.OpenBackupsList(principalFromChord(principal), workspace, backupID, stateKind)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						sess.More()
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	return h.Serve(
		SessionBackup,
		host.RemoteFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			ws, err := svc.OpenWorkerSession(principalFromChord(principal))
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"report": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						var payload struct {
							Status BackupStatus   `json:"status"`
							Target BackupTargetID `json:"target"`
						}
						if err := decodeJSONValue(args, &payload); err != nil {
							return nil, data.Invalid("args", "backup: invalid report args")
						}
						return nil, ws.Report(ctx, payload.Status, payload.Target)
					},
					"begin": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						var bArgs BeginArgs
						if err := decodeJSONValue(args, &bArgs); err != nil {
							return nil, data.Invalid("args", "backup: invalid begin args")
						}
						begun, err := ws.Begin(ctx, bArgs)
						if err != nil {
							return nil, err
						}
						return encodeJSONValue(begun)
					},
					"describe": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						var dArgs struct {
							Copy CopyID `json:"copy"`
							At   string `json:"at"`
						}
						if err := decodeJSONValue(args, &dArgs); err != nil {
							return nil, data.Invalid("args", "backup: invalid describe args")
						}
						return nil, ws.Describe(ctx, dArgs.Copy, dArgs.At)
					},
					"append": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: invalid append args")
						}
						uploadID, _ := obj.Value("upload").(string)
						rawBytes, _ := obj.Value("bytes").([]byte)
						return nil, ws.Append(ctx, UploadID(uploadID), rawBytes)
					},
					"finish": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: invalid finish args")
						}
						uploadID, _ := obj.Value("upload").(string)
						res, err := ws.Finish(ctx, UploadID(uploadID))
						if err != nil {
							return nil, err
						}
						return encodeJSONValue(res)
					},
					"abort": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: invalid abort args")
						}
						uploadID, _ := obj.Value("upload").(string)
						return nil, ws.Abort(ctx, UploadID(uploadID))
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func principalFromChord(p data.Principal) Principal {
	if p == nil {
		return Principal{}
	}
	kind, _ := p.Value("kind").(string)
	person, _ := p.Value("person").(string)
	name, _ := p.Value("name").(string)
	session, _ := p.Value("session").(string)
	return Principal{Kind: kind, Person: person, Name: name, Session: session}
}

func decodeJSONValue(v delta.JsonValue, dst any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func encodeJSONValue(v any) (delta.JsonValue, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
