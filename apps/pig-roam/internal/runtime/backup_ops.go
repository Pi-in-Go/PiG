package runtime

import (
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

// BackupBundle is the JSON payload exported by GET /api/backup/export and imported by POST /api/backup/import.
// It never includes raw plaintext secrets.
type BackupBundle struct {
	Format        string               `json:"format"`
	ExportedAt    time.Time            `json:"exportedAt"`
	InstanceName  string               `json:"instanceName"`
	ChordActive   bool                 `json:"chordActive"`
	Durable       BackupDurableMeta    `json:"durable"`
	Providers     *ProvidersConfig     `json:"providers,omitempty"`
	Conversations []BackupConversation `json:"conversations"`
	ChordArchives []BackupChordArchive `json:"chordArchives,omitempty"`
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
}

func (r *Runtime) discoverChordSessionAddresses(chordApp *chordapp.App) []contracts.Address {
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
		if entries, err := os.ReadDir(workerKindDir); err == nil {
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
	return out
}

// ExportBackup exports Chord worker data (via chordApp.ExportData when Chord is active),
// PiG Roam instance metadata, Durable conversation count, and provider config as clean JSON bytes.
// Plaintext secrets are never included.
func (r *Runtime) ExportBackup(ctx context.Context) ([]byte, error) {
	if r == nil {
		return nil, errors.New("runtime is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	name := r.name
	chordApp := r.chordApp
	chordActive := r.chordActive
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
	}

	if chordActive && chordApp != nil && len(chordApp.Workers) > 0 {
		tmpDir, err := os.MkdirTemp("", "pig-roam-backup-export-*")
		if err != nil {
			return nil, fmt.Errorf("create export temp dir: %w", err)
		}
		defer os.RemoveAll(tmpDir)
		addresses := r.discoverChordSessionAddresses(chordApp)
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

	encoded, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode backup bundle: %w", err)
	}
	encoded = append(encoded, '\n')
	return encoded, nil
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

	archives := make([][]byte, len(bundle.ChordArchives))
	for i, item := range bundle.ChordArchives {
		if strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Key) == "" {
			return BackupImportResult{}, fmt.Errorf("invalid chord archive %d: missing kind or key", i)
		}
		if archives[i], err = base64.StdEncoding.DecodeString(item.Archive64); err != nil {
			return BackupImportResult{}, fmt.Errorf("invalid chord archive %s/%s: %w", item.Kind, item.Key, err)
		}
	}

	r.mu.Lock()
	chordApp := r.chordApp
	chordActive := r.chordActive
	dataDir := r.dataDir
	r.mu.Unlock()

	if len(bundle.ChordArchives) > 0 && (!chordActive || chordApp == nil) {
		return BackupImportResult{}, errors.New("chord plugin runtime is not active: cannot import chord archives")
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

	if len(bundle.ChordArchives) > 0 {
		tmpDir, err := os.MkdirTemp("", "pig-roam-backup-import-*")
		if err != nil {
			return BackupImportResult{}, fmt.Errorf("create import temp dir: %w", err)
		}
		defer os.RemoveAll(tmpDir)

		for i, item := range bundle.ChordArchives {
			kind := strings.TrimSpace(item.Kind)
			key := strings.TrimSpace(item.Key)
			archivePath := filepath.Join(tmpDir, fmt.Sprintf("import-%d.tar", i))
			if err := os.WriteFile(archivePath, archives[i], 0o600); err != nil {
				return BackupImportResult{}, fmt.Errorf("stage chord archive %s/%s: %w", kind, key, err)
			}
			addr := contracts.Address{Kind: kind, Key: key}
			if err := chordApp.ImportData(archivePath, addr, ctx, chordapp.DataImportOptions{Existing: store.ExistingReplace}); err != nil {
				return BackupImportResult{}, fmt.Errorf("chord import %s/%s: %w", kind, key, err)
			}
			importedKeys = append(importedKeys, "chord:"+kind+"/"+key)
		}
	}

	committed = true
	res.OK, res.ImportedKeys = true, importedKeys
	return res, nil
}
