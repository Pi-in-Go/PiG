package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

const serverStorePrefix = "server-"

// RestoreRefusedCode classifies why RestorePi refused to start.
type RestoreRefusedCode string

const (
	RestoreRefusedNotEmpty        RestoreRefusedCode = "not_empty"
	RestoreRefusedNoBackups       RestoreRefusedCode = "no_backups"
	RestoreRefusedMultipleDevices RestoreRefusedCode = "multiple_devices"
	RestoreRefusedUnknownDevice   RestoreRefusedCode = "unknown_device"
)

// RestoreRefusedError is returned by RestorePi when preconditions fail
// (non-empty dataDir, no backups at target, ambiguous multi-device target).
// Upstream: apps/p4/plugins/backup/restore.ts:50-58.
type RestoreRefusedError struct {
	Code    RestoreRefusedCode
	Message string
	Devices []string
}

func (e *RestoreRefusedError) Error() string { return e.Message }

// Restored describes a completed whole-Pi restore.
// Upstream: apps/p4/plugins/backup/restore.ts:47.
type Restored struct {
	Device   string
	Sessions []string
}

// BackupsAt returns the sorted list of device IDs that have a published
// `server-<device>` store at remote.
// Upstream: apps/p4/plugins/backup/restore.ts:39-41.
func BackupsAt(ctx context.Context, remote chordsync.SessionSyncStore) ([]string, error) {
	stores, err := listAllStores(ctx, remote)
	if err != nil {
		return nil, err
	}
	return devicesInStores(stores), nil
}

// RestorePi restores a whole Pi from remote into an empty (or non-existent)
// dataDir before its server starts:
//   - refuses if dataDir already contains any entries
//   - picks device (or the sole device at remote; refuses if none or ambiguous)
//   - pulls `server-<device>` into `<dataDir>/server/store.sqlite`
//   - pulls every session (excluding server stores & conflicted copies `<id>.<copy>`)
//     whose latest slot belongs to device into `<dataDir>/workers/<session>/store.sqlite`
//   - writes per-target sync bookmarks under `<dataDir>/workers/<session>/backup/<targetId>/`
//     when a target ID is present in the restored server store.
//
// Upstream: apps/p4/plugins/backup/restore.ts:65-248.
func RestorePi(
	ctx context.Context,
	dataDir string,
	remote chordsync.SessionSyncStore,
	files chordsync.SyncFileSystem,
	device string,
) (Restored, error) {
	if files == nil {
		files = LocalSyncFS{}
	}
	if err := ensureEmptyDataDir(dataDir); err != nil {
		return Restored{}, err
	}
	stores, err := listAllStores(ctx, remote)
	if err != nil {
		return Restored{}, err
	}
	chosenDevice, err := chooseDevice(stores, device)
	if err != nil {
		return Restored{}, err
	}

	serverDir := filepath.Join(dataDir, "server")
	if err := os.MkdirAll(serverDir, 0o700); err != nil {
		return Restored{}, err
	}
	serverStorePath := filepath.Join(serverDir, "store.sqlite")
	// Server store does not keep sync state: restored Pi gets its own fresh DeviceID.
	tmpStateDir := filepath.Join(serverDir, ".restore-tmp")
	tmpState := chordsync.NewFileSyncStateStore(files, tmpStateDir)
	if _, err := pullStoreFile(ctx, serverStorePrefix+chosenDevice, remote, serverStorePath, tmpState); err != nil {
		return Restored{}, err
	}
	_ = os.RemoveAll(tmpStateDir)

	targetID := readTargetIDFromServerStore(serverStorePath)

	// Find candidate sessions whose latest slot was written by chosenDevice.
	cands := candidateSessions(stores)
	var owned []string
	for _, sess := range cands {
		listing, err := remote.List(ctx, sess)
		if err != nil {
			return Restored{}, err
		}
		last, ok := lastSlotOf(listing)
		if ok && last.Device == chosenDevice {
			owned = append(owned, sess)
		}
	}
	slices.Sort(owned)

	// Pull up to 4 sessions concurrently; stop handing out on first error.
	if err := pullSessionsConcurrently(ctx, owned, func(sess string) error {
		workerDir := filepath.Join(dataDir, "workers", sess)
		if err := os.MkdirAll(workerDir, 0o700); err != nil {
			return err
		}
		storePath := filepath.Join(workerDir, "store.sqlite")
		var stateStore *chordsync.FileSyncStateStore
		if targetID != "" {
			stateStore = chordsync.NewFileSyncStateStore(files, BookmarksDir(workerDir, targetID))
		} else {
			tmpDir := filepath.Join(workerDir, ".restore-tmp")
			stateStore = chordsync.NewFileSyncStateStore(files, tmpDir)
			defer func() { _ = os.RemoveAll(tmpDir) }()
		}
		_, err := pullStoreFile(ctx, sess, remote, storePath, stateStore)
		return err
	}); err != nil {
		return Restored{}, err
	}

	return Restored{Device: chosenDevice, Sessions: owned}, nil
}

func ensureEmptyDataDir(dataDir string) error {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(entries) > 0 {
		return &RestoreRefusedError{
			Code:    RestoreRefusedNotEmpty,
			Message: fmt.Sprintf("backup: restore target directory %s is not empty", dataDir),
		}
	}
	return nil
}

func listAllStores(ctx context.Context, remote chordsync.SessionSyncStore) (map[string]chordsync.Seq, error) {
	out := make(map[string]chordsync.Seq)
	var cursor *string
	for {
		changes, err := remote.Sessions(ctx, cursor)
		if err != nil {
			return nil, err
		}
		for _, s := range changes.Sessions {
			out[s.ID] = s.Head
		}
		if !changes.More || changes.Cursor == "" || (cursor != nil && changes.Cursor == *cursor) {
			break
		}
		next := changes.Cursor
		cursor = &next
	}
	return out, nil
}

func devicesInStores(stores map[string]chordsync.Seq) []string {
	var out []string
	for name, head := range stores {
		if strings.HasPrefix(name, serverStorePrefix) && head > chordsync.LogStart {
			out = append(out, strings.TrimPrefix(name, serverStorePrefix))
		}
	}
	slices.Sort(out)
	return out
}

func chooseDevice(stores map[string]chordsync.Seq, requested string) (string, error) {
	devices := devicesInStores(stores)
	if len(devices) == 0 {
		return "", &RestoreRefusedError{
			Code:    RestoreRefusedNoBackups,
			Message: "backup: no PiG Roam backup found at target",
		}
	}
	if requested != "" {
		if !slices.Contains(devices, requested) {
			return "", &RestoreRefusedError{
				Code:    RestoreRefusedUnknownDevice,
				Message: fmt.Sprintf("backup: no backup for device %q at target", requested),
				Devices: devices,
			}
		}
		return requested, nil
	}
	if len(devices) > 1 {
		return "", &RestoreRefusedError{
			Code:    RestoreRefusedMultipleDevices,
			Message: fmt.Sprintf("backup: multiple devices at target (%s); specify device", strings.Join(devices, ", ")),
			Devices: devices,
		}
	}
	return devices[0], nil
}
func candidateSessions(stores map[string]chordsync.Seq) []string {
	var out []string
	for name, head := range stores {
		if head <= chordsync.LogStart {
			continue
		}
		if strings.HasPrefix(name, serverStorePrefix) {
			continue
		}
		if strings.ContainsRune(name, '.') {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func lastSlotOf(listing chordsync.RemoteListing) (chordsync.BatchInfo, bool) {
	if len(listing.Batches) == 0 {
		return chordsync.BatchInfo{}, false
	}
	best := listing.Batches[0]
	for _, b := range listing.Batches[1:] {
		if b.After > best.After {
			best = b
		}
	}
	return best, true
}

func pullStoreFile(
	ctx context.Context,
	remoteName string,
	remote chordsync.SessionSyncStore,
	storePath string,
	stateStore chordsync.SyncStateStore,
) (chordsync.Seq, error) {
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(storePath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return 0, err
	}
	backend := store.SqliteBackend(db)
	res, err := chordsync.PullSession(ctx, chordsync.PullOptions{
		SessionID: remoteName,
		Store:     remote,
		Local:     chordsync.LocalCopy{Kind: chordsync.LocalCopyEmpty, Backend: backend},
		State:     stateStore,
	})
	if err != nil {
		_ = db.Close()
		return 0, err
	}
	if res.Store != nil {
		_ = res.Store.Close(ctx)
	}
	return res.Head, nil
}

func readTargetIDFromServerStore(serverStorePath string) BackupTargetID {
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(serverStorePath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	// Chord table SQLite name format is "<plugin>:<tableName>" or "<tableName>".
	for _, tbl := range []string{
		`p4.backup:p4.backup.target`,
		`p4.backup.target:p4.backup.target`,
		`p4.backup.target`,
	} {
		row, err := db.Get(fmt.Sprintf(`SELECT "target" FROM %q WHERE "slot" = ?`, tbl), targetSlotPI)
		if err == nil && row != nil {
			if t, ok := row["target"].(string); ok && t != "" {
				return BackupTargetID(t)
			}
		}
	}
	return ""
}

func pullSessionsConcurrently(ctx context.Context, sessions []string, fn func(string) error) error {
	const atOnce = 4
	if len(sessions) == 0 {
		return nil
	}
	var (
		mu       sync.Mutex
		nextIdx  int
		firstErr error
		wg       sync.WaitGroup
	)
	workers := atOnce
	if len(sessions) < workers {
		workers = len(sessions)
	}
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || nextIdx >= len(sessions) || ctx.Err() != nil {
					mu.Unlock()
					return
				}
				sess := sessions[nextIdx]
				nextIdx++
				mu.Unlock()

				if err := fn(sess); err != nil {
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
