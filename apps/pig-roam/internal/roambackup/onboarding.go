package roambackup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// RestartAfter is how long after a restore's answer the server restarts into the staged Pi.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`RESTART_AFTER_MS = 200`).
const RestartAfter = 200 * time.Millisecond

// SessionWorkspaceKind is the workspace kind of sessions in Pi (`pi.sessions.session`).
const SessionWorkspaceKind = "pi.sessions.session"

const (
	stagedDirName     = "staged"
	stagedComplete    = ".complete"
	serverStorePrefix = "server-"
)

// StagedDir returns the staging folder inside dataDir (`<dataDir>/staged`).
// Upstream: apps/p4/src/files.ts (`stagedDir`).
func StagedDir(dataDir string) string {
	return filepath.Join(dataDir, stagedDirName)
}

// CompleteStaged writes the `.complete` marker inside dataDir's staging folder atomically (mode 0600).
// Upstream: apps/p4/src/files.ts (`completeStaged`).
func CompleteStaged(dataDir string) error {
	staged := StagedDir(dataDir)
	if err := base.PrivateDirectory(staged); err != nil {
		return err
	}
	return base.WritePrivate(filepath.Join(staged, stagedComplete), "")
}

// TakeStaged applies staged data marked `.complete` into dataDir (replacing entries by name)
// or drops an unmarked staging directory.
// Upstream: apps/p4/src/files.ts (`takeStaged`).
func TakeStaged(dataDir string) error {
	staged := StagedDir(dataDir)
	entries, err := os.ReadDir(staged)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	hasComplete := false
	for _, e := range entries {
		if e.Name() == stagedComplete {
			hasComplete = true
			break
		}
	}
	if hasComplete {
		for _, e := range entries {
			if e.Name() == stagedComplete {
				continue
			}
			dst := filepath.Join(dataDir, e.Name())
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
			if err := os.Rename(filepath.Join(staged, e.Name()), dst); err != nil {
				return err
			}
		}
		if d, err := os.Open(dataDir); err == nil {
			if runtime.GOOS != "windows" {
				_ = d.Sync()
			}
			_ = d.Close()
		}
	}
	return os.RemoveAll(staged)
}

// OpenTarget is an opened backup target: its Chord SessionSyncStore, this Pi's DeviceID,
// session deletion (preserving conflicted copies), and cleanup.
// Upstream: apps/p4/plugins/backup/targets.ts (`OpenTarget`).
type OpenTarget struct {
	Remote        chordsync.SessionSyncStore
	Device        DeviceID
	DeleteSession func(ctx context.Context, session string) error
	Close         func(ctx context.Context) error
}

// Opened is the outcome of opening a BackupTargetType with settings.
// Upstream: apps/p4/plugins/backup/targets.ts (`Opened`).
type Opened struct {
	Kind    string                 // "open" | "unreachable" | "invalid"
	Target  *OpenTarget            // set when Kind == "open"
	Message *contracts.MessageData // set when Kind != "open"
}

// BackupTargetType is a pluggable backup destination type contributed to BackupTargetsRegistry.
// Upstream: apps/p4/plugins/backup/targets.ts (`BackupTargetType`).
type BackupTargetType struct {
	Type      string
	Label     contracts.MessageData
	Validate  func(settings any) error
	Complete  func(ctx context.Context, settings any) (any, error)
	Open      func(ctx context.Context, settings any) (Opened, error)
	SamePlace func(a, b any) bool
}

// TargetRegistry holds registered BackupTargetTypes with first-by-plugin-name wins.
// Upstream: apps/p4/plugins/backup/targets.ts (`serveTargets`, `completeChoice`, `openChoice`).
type TargetRegistry struct {
	mu     sync.RWMutex
	types  map[string]BackupTargetType
	owners map[string]string
}

// NewTargetRegistry creates an empty TargetRegistry.
func NewTargetRegistry() *TargetRegistry {
	return &TargetRegistry{
		types:  make(map[string]BackupTargetType),
		owners: make(map[string]string),
	}
}

// Register adds t contributed by pluginName; first-registered wins on duplicate type name.
func (r *TargetRegistry) Register(pluginName string, t BackupTargetType) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.types[t.Type]; exists {
		return false
	}
	r.types[t.Type] = t
	r.owners[t.Type] = pluginName
	return true
}

// Get returns the BackupTargetType registered under typeName.
func (r *TargetRegistry) Get(typeName string) (BackupTargetType, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.types[typeName]
	return t, ok
}

// CompleteChoice runs the target type's Complete hook once choice's settings pass validation.
func (r *TargetRegistry) CompleteChoice(ctx context.Context, choice TargetChoice) (TargetChoice, error) {
	t, ok := r.Get(choice.Type)
	if !ok {
		return choice, nil
	}
	if t.Validate != nil && t.Validate(choice.Settings) != nil {
		return choice, nil
	}
	if t.Complete == nil {
		return choice, nil
	}
	completed, err := t.Complete(ctx, choice.Settings)
	if err != nil {
		return TargetChoice{}, err
	}
	choice.Settings = completed
	return choice, nil
}

// OpenChoice validates choice against its registered BackupTargetType and opens it.
func (r *TargetRegistry) OpenChoice(ctx context.Context, choice TargetChoice) (Opened, error) {
	t, ok := r.Get(choice.Type)
	if !ok {
		msg := Message(MsgNoTargetType, choice.Type)
		return Opened{Kind: "invalid", Message: &msg}, nil
	}
	if t.Validate != nil {
		if err := t.Validate(choice.Settings); err != nil {
			msg := Message(MsgBadTargetSettings, err.Error())
			return Opened{Kind: "invalid", Message: &msg}, nil
		}
	}
	return t.Open(ctx, choice.Settings)
}

// OpenOwnersTarget opens choice via reg, or returns a PluginError with code
// ErrNoTarget, ErrUnreachable, or ErrInvalidTarget carrying the owner-facing MessageData.
// Upstream: apps/p4/plugins/backup/uploads.ts (`openOwnersTarget`).
func OpenOwnersTarget(ctx context.Context, choice *TargetChoice, reg *TargetRegistry) (*OpenTarget, error) {
	if choice == nil {
		return nil, data.NewPluginError(ErrNoTarget, "backup: no target chosen", messageDetails(Message(MsgNoTarget)))
	}
	if reg == nil {
		msg := Message(MsgNoTargetType, choice.Type)
		return nil, data.NewPluginError(ErrInvalidTarget, "backup: target unusable", messageDetails(msg))
	}
	opened, err := reg.OpenChoice(ctx, *choice)
	if err != nil {
		return nil, err
	}
	switch opened.Kind {
	case "open":
		return opened.Target, nil
	case "unreachable":
		return nil, data.NewPluginError(ErrUnreachable, "backup: target not reachable", messageDetails(*opened.Message))
	default:
		return nil, data.NewPluginError(ErrInvalidTarget, "backup: target unusable", messageDetails(*opened.Message))
	}
}

// FolderSettings is the settings shape for the built-in "folder" backup target type.
// Upstream: apps/p4/plugins/backup/folder.ts.
type FolderSettings struct {
	Machine string `json:"machine"`
	Path    string `json:"path"`
}

func parseFolderSettings(raw any) (FolderSettings, error) {
	switch v := raw.(type) {
	case FolderSettings:
		return validateFolderSettings(v)
	case *FolderSettings:
		if v == nil {
			return FolderSettings{}, errors.New("settings is null")
		}
		return validateFolderSettings(*v)
	case map[string]any:
		m, _ := v["machine"].(string)
		p, _ := v["path"].(string)
		return validateFolderSettings(FolderSettings{Machine: m, Path: p})
	case *delta.JsonObject:
		if v == nil {
			return FolderSettings{}, errors.New("settings is null")
		}
		m, _ := v.Value("machine").(string)
		p, _ := v.Value("path").(string)
		return validateFolderSettings(FolderSettings{Machine: m, Path: p})
	default:
		return FolderSettings{}, errors.New("folder settings must be an object with machine and path")
	}
}

func validateFolderSettings(s FolderSettings) (FolderSettings, error) {
	if len(s.Machine) < 1 || len(s.Machine) > 200 {
		return FolderSettings{}, errors.New("machine must be 1..200 chars")
	}
	if len(s.Path) < 1 || len(s.Path) > 4096 {
		return FolderSettings{}, errors.New("path must be 1..4096 chars")
	}
	return s, nil
}

func normalizeFolderPlace(p string) string {
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		return p[:len(p)-1]
	}
	return p
}

// NewFolderTargetType constructs the built-in "folder" BackupTargetType using `pi.backup` messages.
// Upstream: apps/p4/plugins/backup/folder.ts.
func NewFolderTargetType(reach backup.MachineReach, deviceFn func(ctx context.Context) (DeviceID, error)) BackupTargetType {
	return BackupTargetType{
		Type:  "folder",
		Label: Message(MsgFolder),
		Validate: func(settings any) error {
			_, err := parseFolderSettings(settings)
			return err
		},
		SamePlace: func(a, b any) bool {
			fa, errA := parseFolderSettings(a)
			fb, errB := parseFolderSettings(b)
			if errA != nil || errB != nil {
				return false
			}
			return fa.Machine == fb.Machine && normalizeFolderPlace(fa.Path) == normalizeFolderPlace(fb.Path)
		},
		Open: func(ctx context.Context, raw any) (Opened, error) {
			settings, err := parseFolderSettings(raw)
			if err != nil {
				msg := Message(MsgBadTargetSettings, err.Error())
				return Opened{Kind: "invalid", Message: &msg}, nil
			}
			if !strings.HasPrefix(settings.Path, "/") && !filepath.IsAbs(settings.Path) {
				msg := Message(MsgNotAbsolute, settings.Path)
				return Opened{Kind: "invalid", Message: &msg}, nil
			}
			mh, err := reach(ctx, settings.Machine)
			if err != nil {
				if ctx.Err() != nil {
					return Opened{}, ctx.Err()
				}
				msg := Message(MsgMachineUnavailable)
				return Opened{Kind: "unreachable", Message: &msg}, nil
			}
			if mh == nil {
				msg := Message(MsgMachineUnavailable)
				return Opened{Kind: "unreachable", Message: &msg}, nil
			}
			realPath, err := mh.CanonicalPath(ctx, settings.Path)
			if err != nil {
				return classifyFolderOpenErr(ctx, err, settings.Path)
			}
			for _, hidden := range mh.Hidden {
				if isSubPath(realPath, hidden) {
					msg := Message(MsgInsidePiData)
					return Opened{Kind: "invalid", Message: &msg}, nil
				}
			}
			kind, err := mh.StatKind(ctx, realPath)
			if err != nil {
				return classifyFolderOpenErr(ctx, err, settings.Path)
			}
			if kind != chordsync.SyncDirectory {
				msg := Message(MsgNotAFolder, settings.Path)
				return Opened{Kind: "invalid", Message: &msg}, nil
			}
			dev, err := deviceFn(ctx)
			if err != nil {
				return Opened{}, err
			}
			remote := chordsync.NewFileSystemSyncRemote(mh.FS, realPath)
			return Opened{
				Kind: "open",
				Target: &OpenTarget{
					Remote: remote,
					Device: dev,
					DeleteSession: func(ctx context.Context, session string) error {
						checked, err := chordsync.CheckSessionID(session)
						if err != nil {
							return err
						}
						targetPath, err := mh.FS.JoinPath(ctx, []string{realPath, checked})
						if err != nil {
							return err
						}
						return mh.FS.Remove(ctx, targetPath, true, true)
					},
					Close: func(context.Context) error { return nil },
				},
			}, nil
		},
	}
}

func classifyFolderOpenErr(ctx context.Context, err error, p string) (Opened, error) {
	if ctx.Err() != nil {
		return Opened{}, ctx.Err()
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		msg := Message(MsgFolderMissing, p)
		return Opened{Kind: "unreachable", Message: &msg}, nil
	}
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, os.ErrPermission) {
		msg := Message(MsgNoAccess, p)
		return Opened{Kind: "invalid", Message: &msg}, nil
	}
	msg := Message(MsgMachineUnavailable)
	return Opened{Kind: "unreachable", Message: &msg}, nil
}

func isSubPath(p, dir string) bool {
	cp := filepath.Clean(p)
	cd := filepath.Clean(dir)
	if cp == cd {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(cd, sep) {
		cd += sep
	}
	return strings.HasPrefix(cp, cd)
}

// RestoreRefusedError is returned by RestorePi when preconditions fail
// (non-empty dataDir, no backups at target, ambiguous multi-device target, or unknown device).
// Upstream: apps/p4/plugins/backup/restore.ts (`RestoreRefused`).
type RestoreRefusedError struct {
	Message string
	Devices []string
}

func (e *RestoreRefusedError) Error() string { return e.Message }

// Restored describes a completed whole-Pi restore.
// Upstream: apps/p4/plugins/backup/restore.ts (`Restored`).
type Restored struct {
	Device   string
	Sessions []string
}

type storeEntry struct {
	head chordsync.Seq
	meta *delta.JsonObject
}

// BackupsAt returns the Pis' backups at remote, each with its device id and machine name (nil when absent),
// sorted by device id.
// Upstream: apps/p4/plugins/backup/restore.ts (`backupsAt`).
func BackupsAt(ctx context.Context, remote chordsync.SessionSyncStore) ([]PiBackup, error) {
	stores, err := storesAt(ctx, remote)
	if err != nil {
		return nil, err
	}
	devices := devicesIn(stores)
	out := make([]PiBackup, 0, len(devices))
	for _, dev := range devices {
		entry := stores[serverStorePrefix+dev]
		var name *string
		if entry.meta != nil {
			if raw, ok := entry.meta.Value("name").(string); ok {
				s := raw
				name = &s
			}
		}
		out = append(out, PiBackup{Device: dev, Name: name})
	}
	return out, nil
}

// RestorePi restores device's Pi from remote into an empty (or non-existent) dataDir.
// Upstream: apps/p4/plugins/backup/restore.ts (`restorePi`).
func RestorePi(
	ctx context.Context,
	dataDir string,
	remote chordsync.SessionSyncStore,
	files chordsync.SyncFileSystem,
	device string,
) (Restored, error) {
	if files == nil {
		files = backup.LocalSyncFS{}
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Restored{}, err
	}
	if len(entries) > 0 {
		return Restored{}, &RestoreRefusedError{
			Message: fmt.Sprintf("pig-roam: %s is not empty: a restore writes a new PiG Roam only", dataDir),
		}
	}
	stores, err := storesAt(ctx, remote)
	if err != nil {
		return Restored{}, err
	}
	from, err := chooseRestoreDevice(stores, device)
	if err != nil {
		return Restored{}, err
	}

	scratch, err := os.MkdirTemp("", "p4-restore-*")
	if err != nil {
		return Restored{}, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	serverDir := filepath.Join(dataDir, "server")
	if err := base.PrivateDirectory(serverDir); err != nil {
		return Restored{}, err
	}
	serverStorePath := filepath.Join(serverDir, "store.sqlite")
	pulled, err := pullStoreIntoFile(ctx, serverStorePrefix+from, remote, serverStorePath, chordsync.NewFileSyncStateStore(files, scratch))
	if err != nil {
		return Restored{}, err
	}
	if pulled == chordsync.LogStart {
		return Restored{}, &RestoreRefusedError{
			Message: fmt.Sprintf("pig-roam: the backup of device %s holds nothing", from),
			Devices: devicesIn(stores),
		}
	}

	targetID := targetIDInServerStore(serverStorePath)
	cands := candidateSessionNames(stores)
	var (
		mu       sync.Mutex
		sessions []string
	)
	if err := runInTurns(ctx, cands, 4, func(session string) error {
		listing, err := remote.List(ctx, session)
		if err != nil {
			return err
		}
		last, ok := lastSlotIn(listing)
		if !ok || last.Device != from {
			return nil
		}
		dir := filepath.Join(dataDir, "workers", session)
		if err := base.PrivateDirectory(dir); err != nil {
			return err
		}
		stateDir := scratch
		if targetID != "" {
			stateDir = BookmarksOf(dir, targetID)
		}
		if _, err := pullStoreIntoFile(ctx, session, remote, filepath.Join(dir, "store.sqlite"), chordsync.NewFileSyncStateStore(files, stateDir)); err != nil {
			return err
		}
		mu.Lock()
		sessions = append(sessions, session)
		mu.Unlock()
		return nil
	}); err != nil {
		return Restored{}, err
	}
	slices.Sort(sessions)
	return Restored{Device: from, Sessions: sessions}, nil
}

func storesAt(ctx context.Context, remote chordsync.SessionSyncStore) (map[string]storeEntry, error) {
	out := make(map[string]storeEntry)
	var cursor *string
	for {
		changes, err := remote.Sessions(ctx, cursor)
		if err != nil {
			return nil, err
		}
		for _, s := range changes.Sessions {
			out[s.ID] = storeEntry{head: s.Head, meta: s.Meta}
		}
		if !changes.More || changes.Cursor == "" || (cursor != nil && changes.Cursor == *cursor) {
			return out, nil
		}
		next := changes.Cursor
		cursor = &next
	}
}

func devicesIn(stores map[string]storeEntry) []string {
	var out []string
	for name, entry := range stores {
		if strings.HasPrefix(name, serverStorePrefix) && entry.head != chordsync.LogStart {
			out = append(out, strings.TrimPrefix(name, serverStorePrefix))
		}
	}
	slices.Sort(out)
	return out
}

func chooseRestoreDevice(stores map[string]storeEntry, requested string) (string, error) {
	devices := devicesIn(stores)
	if requested != "" {
		if slices.Contains(devices, requested) {
			return requested, nil
		}
		return "", &RestoreRefusedError{
			Message: fmt.Sprintf("pig-roam: no backup of device %s here", requested),
			Devices: devices,
		}
	}
	if len(devices) == 1 {
		return devices[0], nil
	}
	msg := "pig-roam: several PiG Roam backups here: choose one with --device"
	if len(devices) == 0 {
		msg = "pig-roam: no PiG Roam backup here"
	}
	return "", &RestoreRefusedError{Message: msg, Devices: devices}
}

func candidateSessionNames(stores map[string]storeEntry) []string {
	var out []string
	for name, entry := range stores {
		if entry.head == chordsync.LogStart || strings.HasPrefix(name, serverStorePrefix) || strings.ContainsRune(name, '.') {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func lastSlotIn(listing chordsync.RemoteListing) (chordsync.BatchInfo, bool) {
	if len(listing.Batches) == 0 {
		return chordsync.BatchInfo{}, false
	}
	last := listing.Batches[0]
	for _, b := range listing.Batches[1:] {
		if b.After > last.After {
			last = b
		}
	}
	return last, true
}

func pullStoreIntoFile(
	ctx context.Context,
	name string,
	remote chordsync.SessionSyncStore,
	path string,
	stateStore chordsync.SyncStateStore,
) (chordsync.Seq, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(path, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return 0, err
	}
	backend := store.SqliteBackend(db)
	res, err := chordsync.PullSession(ctx, chordsync.PullOptions{
		SessionID: name,
		Store:     remote,
		Local:     chordsync.LocalCopy{Kind: chordsync.LocalCopyEmpty, Backend: backend},
		State:     stateStore,
	})
	if err != nil {
		_ = db.Close()
		return 0, err
	}
	head := res.Head
	if res.Store != nil {
		head = res.Store.LastSeq()
		_ = res.Store.Close(ctx)
	}
	return head, nil
}

func targetIDInServerStore(serverStorePath string) BackupTargetID {
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(serverStorePath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	for _, tbl := range []string{
		PluginID("store") + ":" + PluginID("target"),
		PluginName + ":" + PluginID("target"),
		PluginID("target"),
		"p4.backup:p4.backup.target",
		"p4.backup.target",
	} {
		row, err := db.Get(fmt.Sprintf(`SELECT "target" FROM %q LIMIT 1`, tbl))
		if err == nil && row != nil {
			if t, ok := row["target"].(string); ok && t != "" {
				return BackupTargetID(t)
			}
		}
	}
	return ""
}

func runInTurns(ctx context.Context, items []string, atOnce int, each func(string) error) error {
	if len(items) == 0 {
		return nil
	}
	var (
		mu       sync.Mutex
		next     int
		firstErr error
		wg       sync.WaitGroup
	)
	workers := min(atOnce, len(items))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || next >= len(items) || ctx.Err() != nil {
					mu.Unlock()
					return
				}
				item := items[next]
				next++
				mu.Unlock()
				if err := each(item); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// HasSessionWorkspaceInWorld returns a function checking whether world has any workspace
// of any of the given session workspace kinds (live or archived).
func HasSessionWorkspaceInWorld(w *things.World, kinds ...string) func(ctx context.Context) (bool, error) {
	if len(kinds) == 0 {
		kinds = []string{SessionWorkspaceKind, "p4.sessions.session"}
	}
	return func(_ context.Context) (bool, error) {
		if w == nil || w.DB() == nil {
			return false, nil
		}
		for _, kind := range kinds {
			row, err := w.DB().Get(`SELECT 1 AS found FROM "p4.things.workspaces" WHERE "kind" = ? LIMIT 1`, kind)
			if err != nil {
				return false, err
			}
			if row != nil {
				return true, nil
			}
		}
		return false, nil
	}
}

// OnboardingOptions configures NewOnboardingService.
// Upstream: apps/p4/plugins/backup/onboarding.ts.
type OnboardingOptions struct {
	DataDir             string
	HasSessionWorkspace func(ctx context.Context) (bool, error)
	Targets             *TargetRegistry
	Files               chordsync.SyncFileSystem
	Restart             func()
	RestartAfter        time.Duration
}

// OnboardingService implements `pi.backup.onboarding`: checking whether this Pi is new,
// listing backups in a target, and staging a whole-Pi restore followed by a server restart.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`serveOnboarding`).
type OnboardingService struct {
	opts OnboardingOptions

	mu           sync.Mutex
	restoring    bool
	restartTimer *time.Timer
}

// NewOnboardingService constructs an OnboardingService.
func NewOnboardingService(opts OnboardingOptions) *OnboardingService {
	if opts.Files == nil {
		opts.Files = backup.LocalSyncFS{}
	}
	if opts.RestartAfter <= 0 {
		opts.RestartAfter = RestartAfter
	}
	return &OnboardingService{opts: opts}
}

// Close cancels any scheduled restart timer so no background timer leaks after shutdown.
func (o *OnboardingService) Close() {
	o.mu.Lock()
	if o.restartTimer != nil {
		o.restartTimer.Stop()
		o.restartTimer = nil
	}
	o.mu.Unlock()
}

// IsNew reports whether this Pi has no session anywhere (live or archived).
// Upstream: apps/p4/plugins/backup/onboarding.ts (`isNew`).
func (o *OnboardingService) IsNew(ctx context.Context) (bool, error) {
	used, err := o.used(ctx)
	if err != nil {
		return false, err
	}
	return !used, nil
}

// BackupsIn lists the Pis' backups in choice, closing the target afterwards.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`backupsIn`).
func (o *OnboardingService) BackupsIn(ctx context.Context, choice TargetChoice) ([]PiBackup, error) {
	var found []PiBackup
	err := o.withTarget(ctx, choice, func(target *OpenTarget) error {
		var err error
		found, err = BackupsAt(ctx, target.Remote)
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Restore stages device's backup from choice into `<dataDir>/staged`, marks it complete,
// and schedules a server restart after RestartAfter.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`restore`).
func (o *OnboardingService) Restore(ctx context.Context, choice TargetChoice, device string) error {
	o.mu.Lock()
	if o.restoring {
		o.mu.Unlock()
		return data.Invalid("args", "backup: a restore is under way or done", messageDetails(Message(MsgRestoring)))
	}
	o.restoring = true
	o.mu.Unlock()

	reset := func() {
		o.mu.Lock()
		o.restoring = false
		o.mu.Unlock()
	}

	used, err := o.used(ctx)
	if err != nil {
		reset()
		return err
	}
	if used {
		reset()
		return data.Invalid("args", "backup: this PiG Roam is not new", messageDetails(Message(MsgNotNewPi)))
	}
	if err := o.restoreStaged(ctx, choice, device); err != nil {
		reset()
		return err
	}

	if o.opts.Restart != nil {
		restart := o.opts.Restart
		delay := o.opts.RestartAfter
		o.mu.Lock()
		o.restartTimer = time.AfterFunc(delay, restart)
		o.mu.Unlock()
	}
	return nil
}

func (o *OnboardingService) used(ctx context.Context) (bool, error) {
	if o.opts.HasSessionWorkspace == nil {
		return false, nil
	}
	return o.opts.HasSessionWorkspace(ctx)
}

func (o *OnboardingService) restoreStaged(ctx context.Context, choice TargetChoice, device string) error {
	staged := StagedDir(o.opts.DataDir)
	if err := os.RemoveAll(staged); err != nil {
		return err
	}
	if err := o.withTarget(ctx, choice, func(target *OpenTarget) error {
		_, err := RestorePi(ctx, staged, target.Remote, o.opts.Files, device)
		if err != nil {
			var refused *RestoreRefusedError
			if errors.As(err, &refused) {
				return data.Invalid("args", "backup: "+refused.Message, messageDetails(Message(MsgNoBackupThere, device)))
			}
			return err
		}
		return nil
	}); err != nil {
		_ = os.RemoveAll(staged)
		return err
	}
	return CompleteStaged(o.opts.DataDir)
}

func (o *OnboardingService) withTarget(ctx context.Context, choice TargetChoice, use func(*OpenTarget) error) error {
	target, err := OpenOwnersTarget(ctx, &choice, o.opts.Targets)
	if err != nil {
		return err
	}
	defer func() {
		if target.Close != nil {
			_ = target.Close(ctx)
		}
	}()
	return use(target)
}

// ServeOnboarding serves OnboardingContract (`pi.backup.onboarding`) on a Chord FacetHost.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`serveOnboarding`).
func ServeOnboarding(h host.FacetHost, svc *OnboardingService) error {
	return h.Serve(
		OnboardingContract,
		host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"isNew": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return svc.IsNew(ctx)
					},
					"backupsIn": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						choice, err := targetChoiceFromJSON(args)
						if err != nil {
							return nil, err
						}
						backups, err := svc.BackupsIn(ctx, choice)
						if err != nil {
							return nil, err
						}
						return piBackupsToJSON(backups), nil
					},
					"restore": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "backup: restore requires object arguments")
						}
						choice, err := targetChoiceFromJSON(obj.Value("target"))
						if err != nil {
							return nil, err
						}
						dev, _ := obj.Value("device").(string)
						if err := svc.Restore(ctx, choice, dev); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func messageDetails(m contracts.MessageData) *delta.JsonObject {
	params := m.Params
	if params == nil {
		params = []any{}
	}
	return delta.JsonObjectOf(
		"message",
		delta.JsonObjectOf(
			"namespace", m.Namespace,
			"key", m.Key,
			"params", params,
		),
	)
}

func targetChoiceFromJSON(raw delta.JsonValue) (TargetChoice, error) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return TargetChoice{}, data.Invalid("args", "backup: target choice must be an object")
	}
	typ, _ := obj.Value("type").(string)
	if len(typ) < 1 || len(typ) > 100 {
		return TargetChoice{}, data.Invalid("args", "backup: target type must be 1..100 chars")
	}
	return TargetChoice{Type: typ, Settings: obj.Value("settings")}, nil
}

func piBackupsToJSON(backups []PiBackup) []any {
	out := make([]any, 0, len(backups))
	for _, b := range backups {
		var nameVal any
		if b.Name != nil {
			nameVal = *b.Name
		}
		out = append(out, delta.JsonObjectOf("device", b.Device, "name", nameVal))
	}
	return out
}
