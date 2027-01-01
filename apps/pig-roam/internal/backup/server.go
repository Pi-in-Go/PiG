package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// Catch-up timing and concurrency constants matching apps/p4/plugins/backup/catch-up.ts.
const (
	CatchUpConcurrency   = 2
	CatchUpRetryMS       = 30 * 60 * 1000
	CatchUpMaxBackoffMS  = 24 * 60 * 60 * 1000
	CatchUpGiveUpMS      = 7 * 24 * 60 * 60 * 1000
	CatchUpSessionWaitMS = 2 * 60 * 1000
	BackupsListPageSize  = 50
)

// CatchUpBackoffMS computes the retry backoff for failure count n:
// 30m, 1h, 2h, 4h, ..., capped at 24h.
// Upstream: apps/p4/plugins/backup/catch-up.ts:462-464.
func CatchUpBackoffMS(failures int) int64 {
	if failures <= 1 {
		return CatchUpRetryMS
	}
	shift := failures - 1
	if shift > 16 {
		shift = 16
	}
	delay := float64(CatchUpRetryMS) * math.Pow(2, float64(shift))
	if delay >= float64(CatchUpMaxBackoffMS) {
		return CatchUpMaxBackoffMS
	}
	return int64(delay)
}

// ServeCatchUp serves `p4.backup.catch-up` (`CatchUpContract`) backed by the
// `p4.backup.caught-up` SQLite table.
// Upstream: apps/p4/plugins/backup/catch-up.ts:135-347.
func ServeCatchUp(h host.FacetHost, storeGetter func() *StoreClient, nowFn func() int64) error {
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	getStore := func() *StoreClient {
		if storeGetter == nil {
			return nil
		}
		return storeGetter()
	}
	return h.Serve(
		CatchUpContract,
		host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			table := self.Table(CaughtUpTable)

			type settleWaiter struct {
				target BackupTargetID
				ch     chan StateKind
			}
			var waitMu sync.Mutex
			waiters := make(map[string][]*settleWaiter)

			notifyWaiters := func(session string, kind StateKind, target BackupTargetID) {
				waitMu.Lock()
				list := waiters[session]
				if len(list) == 0 {
					waitMu.Unlock()
					return
				}
				var remaining []*settleWaiter
				for _, w := range list {
					if w.target == "" || target == "" || w.target == target {
						select {
						case w.ch <- kind:
						default:
						}
					} else {
						remaining = append(remaining, w)
					}
				}
				if len(remaining) == 0 {
					delete(waiters, session)
				} else {
					waiters[session] = remaining
				}
				waitMu.Unlock()
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"reported": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: catch-up reported requires object arguments")
						}
						session := jsonString(obj, "session")
						kind := StateKind(jsonString(obj, "kind"))
						target := BackupTargetID(jsonString(obj, "target"))

						if kind == StateSynced && target != "" {
							_, err := self.Tx(func(tx documents.Tx) (any, error) {
								return nil, tx.Put(table, map[string]any{
									"session":       session,
									"target":        string(target),
									"done":          true,
									"failures":      int64(0),
									"firstFailedAt": int64(0),
									"retryAt":       int64(0),
									"givenUp":       false,
								})
							}, ctx)
							if err != nil {
								return nil, err
							}
						}
						notifyWaiters(session, kind, target)
						return nil, nil
					},
					"pending": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: catch-up pending requires object arguments")
						}
						sessions := extractStrings(obj.Value("sessions"))
						target := jsonString(obj, "target")
						now := nowFn()
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							var pending []any
							for _, sess := range sessions {
								row, err := tx.Get(table, map[string]any{"session": sess})
								if err != nil {
									return nil, err
								}
								if row == nil || rowString(row, "target") != target {
									pending = append(pending, sess)
									continue
								}
								done, _ := row["done"].(bool)
								givenUp, _ := row["givenUp"].(bool)
								retryAt := rowInt64(row, "retryAt")
								if !done && !givenUp && retryAt <= now {
									pending = append(pending, sess)
								}
							}
							return pending, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						return res, nil
					},
					"failed": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: catch-up failed requires object arguments")
						}
						session := jsonString(obj, "session")
						target := jsonString(obj, "target")
						errText := jsonString(obj, "error")
						now := nowFn()
						res, err := self.Tx(func(tx documents.Tx) (any, error) {
							row, err := tx.Get(table, map[string]any{"session": session})
							if err != nil {
								return false, err
							}
							failures := 1
							firstFailedAt := now
							if row != nil && rowString(row, "target") == target {
								failures = int(rowInt64(row, "failures")) + 1
								if prev := rowInt64(row, "firstFailedAt"); prev > 0 {
									firstFailedAt = prev
								}
							}
							givenUp := now-firstFailedAt >= CatchUpGiveUpMS
							retryAt := now + CatchUpBackoffMS(failures)
							if err := tx.Put(table, map[string]any{
								"session":       session,
								"target":        target,
								"done":          false,
								"failures":      int64(failures),
								"firstFailedAt": firstFailedAt,
								"retryAt":       retryAt,
								"givenUp":       givenUp,
							}); err != nil {
								return false, err
							}
							return givenUp, nil
						}, ctx)
						if err != nil {
							return nil, err
						}
						if givenUp, _ := res.(bool); givenUp {
							if bs := getStore(); bs != nil {
								_ = bs.Report(ctx, session, BackupStatus{
									State: BackupStatusState{
										Kind:   string(StateStopped),
										Reason: "catch_up_failed",
										Error:  errText,
									},
									ReportedAt: now,
								})
							}
						}
						return nil, nil
					},
					"settle": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: catch-up settle requires object arguments")
						}
						session := jsonString(obj, "session")
						var curTarget BackupTargetID
						if bs := getStore(); bs != nil {
							if t := bs.Target(); t != nil {
								curTarget = t.Target
							}
						}
						w := &settleWaiter{target: curTarget, ch: make(chan StateKind, 1)}
						waitMu.Lock()
						waiters[session] = append(waiters[session], w)
						waitMu.Unlock()

						select {
						case <-ctx.Done():
							waitMu.Lock()
							list := waiters[session]
							for i, item := range list {
								if item == w {
									waiters[session] = append(list[:i], list[i+1:]...)
									break
								}
							}
							if len(waiters[session]) == 0 {
								delete(waiters, session)
							}
							waitMu.Unlock()
							return nil, ctx.Err()
						case kind := <-w.ch:
							return string(kind), nil
						}
					},
					"forget": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: catch-up forget requires object arguments")
						}
						session := jsonString(obj, "session")
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Delete(table, map[string]any{"session": session})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// CatchUpClient wraps a *host.Reference to CatchUpContract with typed helpers.
type CatchUpClient struct {
	ref *host.Reference
}

// NewCatchUpClient wraps a *host.Reference obtained from host.Get(ctx, CatchUpContract, ...).
func NewCatchUpClient(ref *host.Reference) *CatchUpClient {
	return &CatchUpClient{ref: ref}
}

func (c *CatchUpClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

func (c *CatchUpClient) Reported(ctx context.Context, session string, kind StateKind, target BackupTargetID) error {
	kv := []any{"session", session, "kind", string(kind)}
	if target != "" {
		kv = append(kv, "target", string(target))
	}
	_, err := c.ref.Call("reported", delta.JsonObjectOf(kv...), ctx)
	return err
}

func (c *CatchUpClient) Pending(ctx context.Context, sessions []string, target BackupTargetID) ([]string, error) {
	arr := make([]any, len(sessions))
	for i, s := range sessions {
		arr[i] = s
	}
	res, err := c.ref.Call("pending", delta.JsonObjectOf("sessions", arr, "target", string(target)), ctx)
	if err != nil {
		return nil, err
	}
	return extractStrings(res), nil
}

func (c *CatchUpClient) Failed(ctx context.Context, session string, target BackupTargetID, errText string) error {
	_, err := c.ref.Call("failed", delta.JsonObjectOf("session", session, "target", string(target), "error", errText), ctx)
	return err
}

func (c *CatchUpClient) Settle(ctx context.Context, session string) (StateKind, error) {
	res, err := c.ref.Call("settle", delta.JsonObjectOf("session", session), ctx)
	if err != nil {
		return "", err
	}
	s, _ := res.(string)
	return StateKind(s), nil
}

func (c *CatchUpClient) Forget(ctx context.Context, session string) error {
	_, err := c.ref.Call("forget", delta.JsonObjectOf("session", session), ctx)
	return err
}

// CatchUpPass runs one bounded-concurrency catch-up pass over liveSessions.
func CatchUpPass(
	ctx context.Context,
	catchUp *CatchUpClient,
	target BackupTargetID,
	liveSessions []string,
	wakeFn func(ctx context.Context, session string) (StateKind, error),
) error {
	if target == "" || len(liveSessions) == 0 {
		return nil
	}
	pending, err := catchUp.Pending(ctx, liveSessions, target)
	if err != nil || len(pending) == 0 {
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, CatchUpConcurrency)
	var wg sync.WaitGroup
	for _, sess := range pending {
		if runCtx.Err() != nil {
			break
		}
		select {
		case <-runCtx.Done():
			break
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			defer func() { <-sem }()
			wCtx, wCancel := context.WithTimeout(runCtx, time.Duration(CatchUpSessionWaitMS)*time.Millisecond)
			defer wCancel()
			kind, err := wakeFn(wCtx, sessionID)
			if err != nil {
				if runCtx.Err() == nil {
					_ = catchUp.Failed(context.Background(), sessionID, target, err.Error())
				}
				return
			}
			if kind == StateRetrying {
				cancel()
				return
			}
			if kind == StateStopped {
				_ = catchUp.Failed(context.Background(), sessionID, target, "worker stopped")
			}
		}(sess)
	}
	wg.Wait()
	return nil
}

// DeleteBackupOf drains session's upload lane, deletes `<root>/<session>` at
// the target (keeping conflicted copies), and forgets its catch-up and state rows.
// Upstream: apps/p4/plugins/backup/deletions.ts:73-94.
func DeleteBackupOf(
	ctx context.Context,
	session string,
	backupStore *StoreClient,
	catchUp *CatchUpClient,
	uploads *UploadsRelay,
	targets *TargetRegistry,
) error {
	if uploads != nil {
		if err := uploads.Drain(ctx, session); err != nil {
			return err
		}
	}
	backedUp := false
	if backupStore != nil {
		var err error
		backedUp, err = backupStore.Has(ctx, session)
		if err != nil {
			return err
		}
		if backedUp {
			if choice := backupStore.Target(); choice != nil {
				target, err := OpenOwnersTarget(ctx, choice, targets)
				if err != nil {
					return err
				}
				delErr := target.DeleteSession(ctx, session)
				_ = target.Close(ctx)
				if delErr != nil {
					return delErr
				}
			}
		}
	}
	if catchUp != nil {
		if err := catchUp.Forget(ctx, session); err != nil {
			return err
		}
	}
	if backupStore != nil {
		if err := backupStore.Forget(ctx, session); err != nil {
			return err
		}
	}
	return nil
}

// ServerBackup manages continuous backup of the server's own Chord store as
// `server-<deviceId>` directly to the owner's target.
// Upstream: apps/p4/plugins/backup/server-backup.ts.
type ServerBackup struct {
	serverStore store.Store
	dataDir     string
	backupStore *StoreClient
	targets     *TargetRegistry
	device      DeviceID
	files       chordsync.SyncFileSystem
	now         func() int64

	mu      sync.RWMutex
	status  *BackupStatus
	uploads *StoreUploads
}

// ServerBackupOptions configures NewServerBackup.
type ServerBackupOptions struct {
	ServerStore store.Store
	DataDir     string
	BackupStore *StoreClient
	Targets     *TargetRegistry
	Device      DeviceID
	Files       chordsync.SyncFileSystem
	Now         func() int64
}

type targetDirectRemote struct {
	backupStore *StoreClient
	targets     *TargetRegistry
}

var _ chordsync.SessionSyncStore = (*targetDirectRemote)(nil)

func (r *targetDirectRemote) PutBatch(
	ctx context.Context,
	sessionID string,
	after, to chordsync.Seq,
	device string,
	body chordsync.SyncBody,
	options chordsync.PutBatchOptions,
) (chordsync.PutBatchResult, error) {
	target, err := OpenOwnersTarget(ctx, r.backupStore.Target(), r.targets)
	if err != nil {
		if body != nil {
			_ = body.Close()
		}
		return chordsync.PutBatchResult{}, err
	}
	defer func() { _ = target.Close(ctx) }()
	return target.Remote.PutBatch(ctx, sessionID, after, to, device, body, options)
}

func (r *targetDirectRemote) GetBatch(context.Context, string, chordsync.Seq) (chordsync.SyncBody, error) {
	return nil, errors.New("backup: targetDirectRemote is upload-only")
}
func (r *targetDirectRemote) GetSnapshot(context.Context, string, chordsync.Seq) (chordsync.SyncBody, error) {
	return nil, errors.New("backup: targetDirectRemote is upload-only")
}
func (r *targetDirectRemote) List(context.Context, string) (chordsync.RemoteListing, error) {
	return chordsync.RemoteListing{}, errors.New("backup: targetDirectRemote is upload-only")
}
func (r *targetDirectRemote) Sessions(context.Context, *string) (chordsync.SessionChanges, error) {
	return chordsync.SessionChanges{}, errors.New("backup: targetDirectRemote is upload-only")
}
func (r *targetDirectRemote) GetMeta(context.Context, string) (*chordsync.JsonObject, error) {
	return nil, errors.New("backup: targetDirectRemote is upload-only")
}
func (r *targetDirectRemote) PutMeta(context.Context, string, *chordsync.JsonObject) error {
	return errors.New("backup: targetDirectRemote does not write meta")
}

// NewServerBackup constructs a ServerBackup manager.
func NewServerBackup(opts ServerBackupOptions) *ServerBackup {
	files := opts.Files
	if files == nil {
		files = LocalSyncFS{}
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	sb := &ServerBackup{
		serverStore: opts.ServerStore,
		dataDir:     opts.DataDir,
		backupStore: opts.BackupStore,
		targets:     opts.Targets,
		device:      opts.Device,
		files:       files,
		now:         nowFn,
	}
	remote := &targetDirectRemote{backupStore: opts.BackupStore, targets: opts.Targets}
	storeName := "server-" + string(opts.Device)
	sb.uploads = NewStoreUploads(StoreUploadsOptions{
		Store: opts.ServerStore,
		Dir:   opts.DataDir,
		Files: files,
		Now:   nowFn,
		MakeUploader: func(bookmarksDir string, report func(BackupStatus)) *BackupUploader {
			return NewBackupUploader(BackupUploaderOptions{
				Store:        opts.ServerStore,
				Name:         storeName,
				Device:       opts.Device,
				Remote:       remote,
				BookmarksDir: bookmarksDir,
				Files:        files,
				Report:       report,
				Now:          nowFn,
			})
		},
		Report: func(status BackupStatus, _ BackupTargetID) {
			cp := status
			sb.mu.Lock()
			sb.status = &cp
			sb.mu.Unlock()
		},
	})
	return sb
}

// Status returns the server store's current in-memory BackupStatus (nil before first report).
func (s *ServerBackup) Status() *BackupStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.status == nil {
		return nil
	}
	cp := *s.status
	return &cp
}

// Reconcile synchronizes ServerBackup's StoreUploads with BackupStore's enabled & target.
func (s *ServerBackup) Reconcile(ctx context.Context) error {
	enabled := false
	var targetID BackupTargetID
	if s.backupStore != nil {
		enabled = s.backupStore.Enabled()
		if t := s.backupStore.Target(); t != nil {
			targetID = t.Target
		}
	}
	return s.uploads.Follow(ctx, enabled, targetID)
}

// Upload performs one synchronous upload of the server store if an uploader is active.
func (s *ServerBackup) Upload(ctx context.Context) error {
	up := s.uploads.Uploader()
	if up == nil {
		return nil
	}
	return up.UploadNow(ctx)
}

// Close flushes and closes ServerBackup.
func (s *ServerBackup) Close(ctx context.Context) error {
	return s.uploads.Close(ctx)
}

// Service wires BackupKind, BackupsList, SessionBackup, and workspaceGone deletion.
// Upstream: apps/p4/plugins/backup/server.ts.
type Service struct {
	Store        *StoreClient
	CatchUp      *CatchUpClient
	Uploads      *UploadsRelay
	ServerBackup *ServerBackup
	Targets      *TargetRegistry
	Device       DeviceID
	World        *things.World
}

// RegisterWithWorld registers BackupKind (with its workspaceGone deletion hook)
// and LiveSessionsSelection on world.
func (s *Service) RegisterWithWorld(world *things.World) {
	if world == nil {
		return
	}
	s.World = world
	world.RegisterSelection(LiveSessionsSelection)
	world.RegisterKind(BackupKind, &things.KindHookSet{
		WorkspaceGone: func(workspaceID string) error {
			return DeleteBackupOf(context.Background(), workspaceID, s.Store, s.CatchUp, s.Uploads, s.Targets)
		},
	})
}

// CheckManage enforces that caller holds the people-only `manage` tick on backupID in workspace.
func (s *Service) CheckManage(caller things.Caller, workspace, backupID string) error {
	if s.World == nil || caller.Kind == "server" {
		return nil
	}
	if caller.Kind != "person" {
		return data.Forbidden("backup: Manage on the backup thing only")
	}
	ans := s.World.Answers(workspace, caller)[backupID]
	if ans == nil || !slices.Contains(ans.Ticks, TickManage) {
		return data.Forbidden("backup: Manage on the backup thing only")
	}
	return nil
}

// OverviewState is the BackupKind state snapshot (enabled, target, server, counts).
type OverviewState struct {
	Enabled bool          `json:"enabled"`
	Target  *ChosenTarget `json:"target"`
	Server  *BackupStatus `json:"server"`
	Counts  Counts        `json:"counts"`
}

// Overview returns BackupKind's state for caller.
func (s *Service) Overview(caller things.Caller, workspace, backupID string) (OverviewState, error) {
	if err := s.CheckManage(caller, workspace, backupID); err != nil {
		return OverviewState{}, err
	}
	var srvStatus *BackupStatus
	if s.ServerBackup != nil {
		srvStatus = s.ServerBackup.Status()
	}
	return OverviewState{
		Enabled: s.ServerBackup != nil && s.Store.Enabled(),
		Target:  s.Store.Target(),
		Server:  srvStatus,
		Counts:  s.Store.Counts(),
	}, nil
}

// SetEnabled sets BackupStore.enabled after checking Manage tick.
func (s *Service) SetEnabled(ctx context.Context, caller things.Caller, workspace, backupID string, on bool) error {
	if err := s.CheckManage(caller, workspace, backupID); err != nil {
		return err
	}
	if on && s.ServerBackup == nil {
		return things.InvalidArgs("Scheduled backups are not available. Use Export backup JSON instead.")
	}
	if err := s.Store.SetEnabled(ctx, on); err != nil {
		return err
	}
	if s.ServerBackup != nil {
		_ = s.ServerBackup.Reconcile(ctx)
	}
	return nil
}

// SetTarget validates and sets BackupStore.target after checking Manage tick.
func (s *Service) SetTarget(ctx context.Context, caller things.Caller, workspace, backupID string, choice *TargetChoice) error {
	if err := s.CheckManage(caller, workspace, backupID); err != nil {
		return err
	}
	if err := s.Store.SetTarget(ctx, choice); err != nil {
		return err
	}
	if s.ServerBackup != nil {
		_ = s.ServerBackup.Reconcile(ctx)
	}
	return nil
}

// BackupsListSession is a per-screen paginated view of sessions in one StateKind.
type BackupsListSession struct {
	mu        sync.Mutex
	svc       *Service
	caller    things.Caller
	workspace string
	backupID  string
	state     StateKind
	pages     int
}

// OpenBackupsList admits caller via the Manage tick on backupID and returns a paginated list handle.
func (s *Service) OpenBackupsList(caller things.Caller, workspace, backupID string, state StateKind) (*BackupsListSession, error) {
	if !state.Valid() {
		return nil, data.Invalid("args", fmt.Sprintf("backup: invalid state %q", state))
	}
	if err := s.CheckManage(caller, workspace, backupID); err != nil {
		return nil, err
	}
	return &BackupsListSession{
		svc:       s,
		caller:    caller,
		workspace: workspace,
		backupID:  backupID,
		state:     state,
		pages:     1,
	}, nil
}

// ListValue returns the currently loaded pages of BackupsList.
func (l *BackupsListSession) ListValue(ctx context.Context) ([]SessionBackupRow, bool, error) {
	l.mu.Lock()
	limit := l.pages * BackupsListPageSize
	l.mu.Unlock()
	if err := l.svc.CheckManage(l.caller, l.workspace, l.backupID); err != nil {
		return nil, false, err
	}
	rows, next, err := l.svc.Store.StatesInState(ctx, l.state, limit, "")
	if err != nil {
		return nil, false, err
	}
	return rows, next != "", nil
}

// More loads one additional page into BackupsList.
func (l *BackupsListSession) More() {
	l.mu.Lock()
	l.pages++
	l.mu.Unlock()
}

// WorkerSessionRPC binds SessionBackupRPC to a specific authenticated worker session.
type WorkerSessionRPC struct {
	svc     *Service
	session string
}

// OpenWorkerSession admits a worker principal for session and returns its SessionBackupRPC handle.
func (s *Service) OpenWorkerSession(principal things.Caller) (*WorkerSessionRPC, error) {
	if principal.Kind != "agent" || principal.Session == "" {
		return nil, data.Forbidden("backup: SessionBackup is for session workers only")
	}
	return &WorkerSessionRPC{svc: s, session: principal.Session}, nil
}

func (w *WorkerSessionRPC) Enabled() bool    { return w.svc.Store.Enabled() }
func (w *WorkerSessionRPC) Device() DeviceID { return w.svc.Device }
func (w *WorkerSessionRPC) Target() BackupTargetID {
	if t := w.svc.Store.Target(); t != nil {
		return t.Target
	}
	return ""
}

func (w *WorkerSessionRPC) Report(ctx context.Context, status BackupStatus, target BackupTargetID) error {
	if err := w.svc.Store.Report(ctx, w.session, status); err != nil {
		return err
	}
	if w.svc.CatchUp != nil && StateKind(status.State.Kind).Valid() {
		_ = w.svc.CatchUp.Reported(ctx, w.session, StateKind(status.State.Kind), target)
	}
	return nil
}

func (w *WorkerSessionRPC) Begin(ctx context.Context, after, to int64, archive bool, copyID CopyID) (Begun, error) {
	return w.svc.Uploads.Begin(ctx, w.session, after, to, archive, copyID)
}

func (w *WorkerSessionRPC) Describe(ctx context.Context, copyID CopyID, at string) error {
	return w.svc.Uploads.Describe(ctx, w.session, copyID, at)
}

func (w *WorkerSessionRPC) Append(ctx context.Context, uploadID UploadID, chunk []byte) error {
	return w.svc.Uploads.Append(ctx, w.session, uploadID, chunk)
}

func (w *WorkerSessionRPC) Finish(ctx context.Context, uploadID UploadID) (PutResult, error) {
	return w.svc.Uploads.Finish(ctx, w.session, uploadID)
}

func (w *WorkerSessionRPC) Abort(ctx context.Context, uploadID UploadID) error {
	return w.svc.Uploads.Abort(ctx, w.session, uploadID)
}

func extractStrings(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		if raw, err := json.Marshal(v); err == nil {
			var out []string
			if json.Unmarshal(raw, &out) == nil {
				return out
			}
		}
		return nil
	}
}
