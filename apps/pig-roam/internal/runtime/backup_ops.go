package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
)

const (
	backupBundleFormat = "pig-roam-backup/v1"
)

// BackupChordArchive holds one base64-encoded Chord worker data archive exported via chordApp.ExportData.
type BackupChordArchive struct {
	Kind      string `json:"kind"`
	Key       string `json:"key"`
	Archive64 string `json:"archiveBase64"`
}

// BackupDurableMeta records non-secret Durable SQLite metadata for the backup bundle.
type BackupDurableMeta struct {
	Active            bool `json:"active"`
	ConversationCount int  `json:"conversationCount"`
}

// The field may be absent in older backups. A present but empty field is
// damage, not a request to silently skip plugin data.
type pluginArchive string

func (a *pluginArchive) UnmarshalJSON(p []byte) error {
	var value string
	if err := json.Unmarshal(p, &value); err != nil {
		return err
	}
	if value == "" || *a != "" {
		return errors.New("invalid empty or duplicate plugin archive")
	}
	*a = pluginArchive(value)
	return nil
}

// BackupBundle is the JSON payload exported by GET /api/backup/export and imported by POST /api/backup/import.
// Conversations and plugins may contain sensitive data.
type BackupBundle struct {
	Format           string               `json:"format"`
	ExportedAt       time.Time            `json:"exportedAt"`
	InstanceName     string               `json:"instanceName"`
	ChordActive      bool                 `json:"chordActive"`
	Durable          BackupDurableMeta    `json:"durable"`
	Providers        *ProvidersConfig     `json:"providers,omitempty"`
	Conversations    []BackupConversation `json:"conversations"`
	ChordArchives    []BackupChordArchive `json:"chordArchives,omitempty"`
	PluginsArchive64 pluginArchive        `json:"pluginsArchiveBase64,omitempty"`
	// NotIncluded explicitly states what this backup intentionally omits.
	NotIncluded []string `json:"notIncluded,omitempty"`
}

// BackupImportResult is returned by ImportBackup and POST /api/backup/import.
type BackupImportResult struct {
	OK           bool     `json:"ok"`
	ImportedKeys []string `json:"importedKeys"`
	// Conversations counts the restored ones, Kept those this instance already had.
	Conversations int `json:"conversations"`
	Kept          int `json:"kept"`
	// Missing counts the conversations the backup says existed and does not hold.
	Missing int `json:"missing,omitempty"`
	// PluginsRestored reports that server/plugins.sqlite was restored from the backup.
	PluginsRestored bool `json:"pluginsRestored,omitempty"`
	// PluginsMissing reports that the backup predates server/plugins.sqlite inclusion.
	PluginsMissing bool `json:"pluginsMissing,omitempty"`
}

func (r *Runtime) discoverChordSessionAddresses(chordApp *chordapp.App) ([]contracts.Address, error) {
	seen := map[string]contracts.Address{}
	if chordApp != nil {
		if comp, ok := chordApp.Workers[SessionHostKind.Kind]; ok && comp != nil {
			if stateObj, _ := comp.State().Value().(*delta.JsonObject); stateObj != nil {
				for _, key := range stateObj.Keys() {
					if strings.TrimSpace(key) != "" {
						seen[SessionHostKind.Kind+"|"+key] = contracts.Address{
							Kind: SessionHostKind.Kind,
							Key:  key,
						}
					}
				}
			}
		}
		workerKindDir := filepath.Join(chordApp.DataDir, "workers", SessionHostKind.Kind)
		entries, err := os.ReadDir(workerKindDir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "sha256-") {
					continue
				}
				decoded, err := url.PathUnescape(e.Name())
				if err != nil || strings.TrimSpace(decoded) == "" {
					continue
				}
				addr := contracts.Address{
					Kind: SessionHostKind.Kind,
					Key:  decoded,
				}
				if chordapp.WorkerDirectory(chordApp.DataDir, addr) == filepath.Join(workerKindDir, e.Name()) {
					seen[addr.Kind+"|"+addr.Key] = addr
				}
			}
		}
	}

	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]contracts.Address, 0, len(keys))
	for _, k := range keys {
		out = append(out, seen[k])
	}
	return out, nil
}

// ExportBackup exports Chord worker data (via chordApp.ExportData when Chord is active),
// PiG Roam instance metadata, Durable conversation count, and provider config as clean JSON bytes.
// The vault is excluded. Treat arbitrary plugin content as sensitive.
func (r *Runtime) ExportBackup(ctx context.Context) ([]byte, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	r.mu.Lock()
	name := r.name
	chordApp := r.chordApp
	chordActive := r.chordActive
	chordDir := r.chordDir
	durableActive := r.durableActive
	durableStorage := r.durableStorage
	r.mu.Unlock()

	providersCfg := r.GetProvidersConfig()
	var conversations []BackupConversation
	if durableActive && durableStorage != nil {
		var err error
		if conversations, err = r.exportConversations(ctx); err != nil {
			return nil, err
		}
	}

	notIncluded := make([]string, len(backup.BackupExclusions))
	copy(notIncluded, backup.BackupExclusions)
	bundle := BackupBundle{
		Format:       backupBundleFormat,
		ExportedAt:   time.Now().UTC(),
		InstanceName: name,
		ChordActive:  chordActive,
		Durable: BackupDurableMeta{
			Active:            durableActive,
			ConversationCount: len(conversations),
		},
		Providers:     &providersCfg,
		Conversations: conversations,
		NotIncluded:   notIncluded,
	}

	if !chordActive || chordApp == nil || len(chordApp.Workers) == 0 {
		bundle.NotIncluded = append(bundle.NotIncluded, "Session worker archives (Chord workers unavailable)")
	}
	if !durableActive || durableStorage == nil {
		bundle.NotIncluded = append(bundle.NotIncluded, "Conversations (Durable storage unavailable)")
	}
	if chordActive && chordApp != nil && len(chordApp.Workers) > 0 {
		tmpDir, err := os.MkdirTemp("", "pig-roam-backup-export-*")
		if err != nil {
			return nil, fmt.Errorf("create export temp dir: %w", err)
		}
		defer os.RemoveAll(tmpDir)
		addresses, err := r.discoverChordSessionAddresses(chordApp)
		if err != nil {
			return nil, err
		}
		for i, addr := range addresses {
			archivePath := filepath.Join(tmpDir, fmt.Sprintf("worker-%d.tar", i))
			if err := chordApp.ExportData(addr, archivePath, ctx); err != nil {
				if strings.Contains(err.Error(), "has no data") {
					continue
				}
				return nil, fmt.Errorf("chord export %s/%s: %w", addr.Kind, addr.Key, err)
			}
			rawArchive, err := os.ReadFile(archivePath)
			if err != nil {
				return nil, fmt.Errorf("read chord archive %s/%s: %w", addr.Kind, addr.Key, err)
			}
			bundle.ChordArchives = append(bundle.ChordArchives, BackupChordArchive{
				Kind:      addr.Kind,
				Key:       addr.Key,
				Archive64: base64.StdEncoding.EncodeToString(rawArchive),
			})
		}
	}

	// Stream gzip straight into base64 in the returned buffer. Do not hold
	// the SQLite image, compressed image and multiple JSON copies in RAM.
	var out bytes.Buffer
	if chordDir != "" {
		out.WriteString(`{"pluginsArchiveBase64":"`)
		enc := base64.NewEncoder(base64.StdEncoding, &out)
		seq, err := backup.WritePluginsArchive(ctx, backup.PluginsStorePath(chordDir), enc, backup.DefaultMaxPluginsArchiveBytes)
		if err != nil {
			return nil, fmt.Errorf("export plugins store: %w", err)
		}
		if err := enc.Close(); err != nil {
			return nil, err
		}
		if seq == 0 {
			out.Reset()
		} else {
			out.WriteString(`",`)
		}
	}
	if out.Len() == 0 {
		bundle.NotIncluded = append(bundle.NotIncluded, "JavaScript plugin store (no saved plugin data)")
	}
	body, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	if out.Len() != 0 {
		out.Write(body[1:])
		body = out.Bytes()
	}
	if len(body)+1 > 1<<30 {
		return nil, errors.New("JSON backup exceeds the 1 GiB import limit; stop PiG Roam and copy the entire instance directory instead")
	}
	return append(body, '\n'), nil
}

// ImportBackup validates a JSON backup bundle, restores provider config if present,
// and imports any Chord archives via chordApp.ImportData when Chord is active.
func (r *Runtime) ImportBackup(ctx context.Context, data []byte) (BackupImportResult, error) {
	if r == nil {
		return BackupImportResult{}, errors.New("runtime is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if len(data) == 0 {
		return BackupImportResult{}, errors.New("backup payload is empty")
	}

	var bundle BackupBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return BackupImportResult{}, fmt.Errorf("invalid backup json: %w", err)
	}
	if bundle.Format != backupBundleFormat {
		return BackupImportResult{}, fmt.Errorf("unsupported backup format %q (expected %q)", bundle.Format, backupBundleFormat)
	}

	drafts, err := decodeConversations(bundle.Conversations)
	if err != nil {
		return BackupImportResult{}, err
	}

	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	r.mu.Lock()
	chordApp := r.chordApp
	chordActive := r.chordActive
	chordDir := r.chordDir
	dataDir := r.dataDir
	r.mu.Unlock()

	if len(bundle.ChordArchives) > 0 && (!chordActive || chordApp == nil) {
		return BackupImportResult{}, errors.New("invalid import: chord plugin runtime is not active; cannot import chord archives")
	}
	if bundle.PluginsArchive64 != "" && strings.TrimSpace(chordDir) == "" {
		return BackupImportResult{}, errors.New("chord data directory is not configured: cannot restore plugins store")
	}

	// Stage and validate the plugins store archive before mutating any live state.
	var stagedPluginsPath string
	committedPlugins := false
	if bundle.PluginsArchive64 != "" {
		if len(bundle.PluginsArchive64) > base64.StdEncoding.EncodedLen(int(backup.DefaultMaxPluginsArchiveBytes)) {
			return BackupImportResult{}, errors.New("invalid plugins archive: exceeds import limit")
		}
		parent := filepath.Dir(backup.PluginsStorePath(chordDir))
		if err := os.MkdirAll(parent, 0700); err != nil {
			return BackupImportResult{}, err
		}
		stageDir, err := os.MkdirTemp(parent, ".plugins-import-*")
		if err != nil {
			return BackupImportResult{}, fmt.Errorf("create plugins import temp dir: %w", err)
		}
		defer func() {
			// A failed rollback must not discard the last copy of the original.
			if !committedPlugins {
				_ = os.Remove(stagedPluginsPath)
				_ = os.Remove(stageDir)
				return
			}
			_ = os.RemoveAll(stageDir)
		}()
		stagedPluginsPath = filepath.Join(stageDir, "plugins.sqlite")
		input := base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(string(bundle.PluginsArchive64)))
		if err := backup.ReadPluginsArchive(ctx, input, stagedPluginsPath, backup.DefaultMaxPluginsArchiveBytes); err != nil {
			return BackupImportResult{}, fmt.Errorf("invalid plugins archive: %w", err)
		}
	}

	var paths []string
	if len(bundle.ChordArchives) > 0 {
		dir, err := os.MkdirTemp("", "pig-roam-backup-import-*")
		if err != nil {
			return BackupImportResult{}, err
		}
		defer os.RemoveAll(dir)
		seen := map[string]bool{}
		for i, item := range bundle.ChordArchives {
			if seen[item.Key] {
				return BackupImportResult{}, errors.New("invalid duplicate worker archive")
			}
			seen[item.Key] = true
			path := filepath.Join(dir, fmt.Sprintf("worker-%d.tar", i))
			if err := stageBackupWorker(ctx, item, bundle.InstanceName, r.name, path); err != nil {
				return BackupImportResult{}, fmt.Errorf("invalid chord archive %d: %w", i, err)
			}
			paths = append(paths, path)
		}
	}
	importedKeys := []string{}

	providersPath := ""
	var prevProviders []byte
	var hadPrevProviders bool
	providersModified := false
	committed := false
	if bundle.Providers != nil && strings.TrimSpace(dataDir) != "" {
		providersPath = filepath.Join(dataDir, providersConfigFileName)
		rawPrev, readErr := os.ReadFile(providersPath)
		if readErr == nil {
			prevProviders = rawPrev
			hadPrevProviders = true
		} else if !errors.Is(readErr, os.ErrNotExist) {
			return BackupImportResult{}, fmt.Errorf("snapshot providers config: %w", readErr)
		}
	}
	defer func() {
		if committed || !providersModified || providersPath == "" {
			return
		}
		if !hadPrevProviders {
			_ = os.Remove(providersPath)
			return
		}
		tmp, tmpErr := os.CreateTemp(filepath.Dir(providersPath), ".providers-restore-*.tmp")
		if tmpErr != nil {
			return
		}
		tmpPath := tmp.Name()
		if _, err := tmp.Write(prevProviders); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return
		}
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return
		}
		if err := os.Rename(tmpPath, providersPath); err != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if bundle.Providers != nil {
		if _, err := r.UpdateProvidersConfig(*bundle.Providers); err != nil {
			return BackupImportResult{}, fmt.Errorf("import providers config: %w", err)
		}
		providersModified = true
		importedKeys = append(importedKeys, "providers")
	}

	res := BackupImportResult{Missing: max(0, bundle.Durable.ConversationCount-len(bundle.Conversations))}
	if len(bundle.Conversations) > 0 {
		ids, kept, err := r.importConversations(ctx, bundle.Conversations, drafts)
		if err != nil {
			return BackupImportResult{}, err
		}
		res.Conversations, res.Kept = len(ids), kept
		for _, id := range ids {
			importedKeys = append(importedKeys, "conversation:"+id)
		}
	}

	for i, item := range bundle.ChordArchives {
		addr := contracts.Address{Kind: item.Kind, Key: item.Key}
		if err := chordApp.ImportData(paths[i], addr, ctx, chordapp.DataImportOptions{Existing: store.ExistingReplace}); err != nil {
			return BackupImportResult{}, fmt.Errorf("chord import %s/%s: %w", item.Kind, item.Key, err)
		}
		importedKeys = append(importedKeys, "chord:"+item.Kind+"/"+item.Key)
	}
	// Each worker import already has Chord's own rollback intent. Do not
	// replace unrelated plugin data if a worker cannot be imported.
	if stagedPluginsPath != "" {
		if err := r.replacePluginsStoreBeforeStart(ctx, chordDir, stagedPluginsPath); err != nil {
			return BackupImportResult{}, fmt.Errorf("restore plugins store: %w", err)
		}
		committedPlugins = true
		res.PluginsRestored = true
		importedKeys = append(importedKeys, "chord:server/plugins")
	} else {
		res.PluginsMissing = true
	}
	committed = true
	res.OK, res.ImportedKeys = true, importedKeys
	return res, nil
}

// replacePluginsStoreBeforeStart stops the running Chord/Node plugin host,
// swaps the validated plugins.sqlite into place, and restarts the plugin host
// so every plugin starts cleanly against the restored store.
func (r *Runtime) replacePluginsStoreBeforeStart(ctx context.Context, chordDir, stagedPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	app, start, closed := r.chordApp, r.startPlugins, r.closed
	if closed {
		r.mu.Unlock()
		return errors.New("runtime is closed")
	}
	endLife := r.cancelChord
	r.chordActive = false
	r.chordApp = nil
	r.chordNode = nil
	r.cancelChord = nil
	r.mu.Unlock()
	if app != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		if endLife != nil {
			endLife(context.Canceled)
		}
		err := endPlugins(closeCtx, app.Node, app)
		dropEndedNode(app)
		err = errors.Join(err, closePluginApp(closeCtx, app))
		cancel()
		if err != nil {
			return errors.Join(err, r.resumeAfterImport(ctx, start))
		}
	}
	dst := backup.PluginsStorePath(chordDir)
	// Preserve the previous standalone image until the restored host starts.
	rollback, err := backup.ReplacePluginsStore(ctx, stagedPath, dst)
	if err != nil {
		return errors.Join(err, r.resumeAfterImport(ctx, start))
	}
	if err := r.resumeAfterImport(ctx, start); err != nil {
		if undo := rollback(); undo != nil {
			return errors.Join(err, undo)
		}
		return errors.Join(err, r.resumeAfterImport(ctx, start))
	}
	return nil
}

func (r *Runtime) resumeAfterImport(ctx context.Context, start func(context.Context)) error {
	if start == nil {
		return nil
	}
	start(context.WithoutCancel(ctx))
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.chordActive {
		return fmt.Errorf("restart after plugin restore: %s", r.chordError)
	}
	return nil
}
