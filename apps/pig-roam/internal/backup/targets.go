package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// OpenTarget is an opened backup target: Chord's SessionSyncStore remote,
// this Pi's DeviceID, and session-folder deletion (preserving conflicted copies).
// Upstream: apps/p4/plugins/backup/targets.ts:27-37.
type OpenTarget struct {
	Remote        chordsync.SessionSyncStore
	Device        DeviceID
	DeleteSession func(ctx context.Context, session string) error
	Close         func(ctx context.Context) error
}

// Opened is the outcome of opening a BackupTargetType with settings.
// Upstream: apps/p4/plugins/backup/targets.ts:44-47.
type Opened struct {
	Kind    string                 // "open", "unreachable", "invalid"
	Target  *OpenTarget            // set when Kind == "open"
	Message *contracts.MessageData // set when Kind != "open"
}

// BackupTargetType is a pluggable backup destination type contributed to BackupTargetsRegistry.
// Upstream: apps/p4/plugins/backup/targets.ts:56-63.
type BackupTargetType struct {
	Type      string
	Label     contracts.MessageData
	Validate  func(settings any) error
	Open      func(ctx context.Context, settings any) (Opened, error)
	SamePlace func(a, b any) bool
}

// TargetRegistry holds registered BackupTargetTypes with first-by-plugin-name wins.
// Upstream: apps/p4/plugins/backup/targets.ts:66-97.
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

// Register adds t contributed by pluginName; first-by-plugin-name wins on duplicate type name.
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

// OpenChoice validates choice against the registered target type and opens it.
// Upstream: apps/p4/plugins/backup/targets.ts:87-97.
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

// MachineHost abstracts a machine's filesystem and hidden folders (such as Pi's own dataDir)
// for the folder backup target type.
type MachineHost struct {
	FS            chordsync.SyncFileSystem
	Hidden        []string
	CanonicalPath func(ctx context.Context, path string) (string, error)
	StatKind      func(ctx context.Context, path string) (chordsync.SyncFileKind, error)
}

// LocalMachineHost returns a MachineHost backed by the local OS filesystem,
// rejecting paths inside any of hiddenDirs (e.g. Pi's dataDir).
func LocalMachineHost(hiddenDirs ...string) *MachineHost {
	resolvedHidden := make([]string, 0, len(hiddenDirs))
	for _, h := range hiddenDirs {
		if h == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(h); err == nil {
			resolvedHidden = append(resolvedHidden, real)
		} else {
			resolvedHidden = append(resolvedHidden, filepath.Clean(h))
		}
	}
	return &MachineHost{
		FS:     LocalSyncFS{},
		Hidden: resolvedHidden,
		CanonicalPath: func(_ context.Context, path string) (string, error) {
			return filepath.EvalSymlinks(path)
		},
		StatKind: func(_ context.Context, path string) (chordsync.SyncFileKind, error) {
			info, err := os.Stat(path)
			if err != nil {
				return "", err
			}
			if info.IsDir() {
				return chordsync.SyncDirectory, nil
			}
			return chordsync.SyncFile, nil
		},
	}
}

// MachineReach locates a MachineHost by machine ID; returns nil when unreachable.
type MachineReach func(ctx context.Context, machine string) (*MachineHost, error)

// FolderSettings is the settings schema for the "folder" backup target type.
// Upstream: apps/p4/plugins/backup/folder.ts:63.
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

func placeOfPath(p string) string {
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		return p[:len(p)-1]
	}
	return p
}

// NewFolderTargetType constructs the built-in "folder" BackupTargetType.
// Upstream: apps/p4/plugins/backup/folder.ts:66-153.
func NewFolderTargetType(reach MachineReach, deviceFn func(ctx context.Context) (DeviceID, error)) BackupTargetType {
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
			return fa.Machine == fb.Machine && placeOfPath(fa.Path) == placeOfPath(fb.Path)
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
				return classifyFolderError(ctx, err, settings.Path)
			}
			for _, hidden := range mh.Hidden {
				if isSubPath(realPath, hidden) {
					msg := Message(MsgInsidePiData)
					return Opened{Kind: "invalid", Message: &msg}, nil
				}
			}
			kind, err := mh.StatKind(ctx, realPath)
			if err != nil {
				return classifyFolderError(ctx, err, settings.Path)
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

func classifyFolderError(ctx context.Context, err error, path string) (Opened, error) {
	if ctx.Err() != nil {
		return Opened{}, ctx.Err()
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		msg := Message(MsgFolderMissing, path)
		return Opened{Kind: "unreachable", Message: &msg}, nil
	}
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, os.ErrPermission) {
		msg := Message(MsgNoAccess, path)
		return Opened{Kind: "invalid", Message: &msg}, nil
	}
	msg := Message(MsgMachineUnavailable)
	return Opened{Kind: "unreachable", Message: &msg}, nil
}

// OpenOwnersTarget opens choice via reg or returns a PluginError with code
// ErrNoTarget, ErrUnreachable, or ErrInvalidTarget.
// Upstream: apps/p4/plugins/backup/uploads.ts:233-248.
func OpenOwnersTarget(ctx context.Context, choice *ChosenTarget, reg *TargetRegistry) (*OpenTarget, error) {
	if choice == nil {
		return nil, data.NewPluginError(ErrNoTarget, "backup: no target chosen", messageToJSON(Message(MsgNoTarget)))
	}
	opened, err := reg.OpenChoice(ctx, TargetChoice{Type: choice.Type, Settings: choice.Settings})
	if err != nil {
		return nil, err
	}
	switch opened.Kind {
	case "open":
		return opened.Target, nil
	case "unreachable":
		return nil, data.NewPluginError(ErrUnreachable, "backup: target unreachable", messageToJSON(*opened.Message))
	default:
		return nil, data.NewPluginError(ErrInvalidTarget, fmt.Sprintf("backup: target invalid (%s)", choice.Type), messageToJSON(*opened.Message))
	}
}
