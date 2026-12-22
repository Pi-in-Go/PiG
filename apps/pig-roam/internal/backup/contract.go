// Package backup ports upstream apps/p4/plugins/backup (server and worker sides):
// BackupKind, BackupsList, SessionBackup, BackupStore, BackupDevice, Uploads,
// StreamedUpload, CatchUp, Deletions, ServerBackup, BackupTargets registry,
// folder target type, PausedOutbox 30-day cap, BackupUploader + StoreUploads +
// ChunkedRemote worker continuous uploads, and whole-Pi restorePi/backupsAt.
package backup

import (
	"fmt"
	"regexp"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// PluginName is the backup plugin's name prefix ("p4.backup").
// Upstream: apps/p4/plugins/backup/plugin.ts:7.
const PluginName = "p4.backup"

// PluginID builds a "p4.backup.<short>" identifier.
func PluginID(short string) string {
	return PluginName + "." + short
}

// Error codes returned as PluginError when an upload cannot begin.
// Upstream: apps/p4/plugins/backup/contract.ts:233-237.
const (
	ErrNoTarget      = PluginName + ".no-target"
	ErrSessionGone   = PluginName + ".session-gone"
	ErrUnreachable   = PluginName + ".unreachable"
	ErrInvalidTarget = PluginName + ".invalid-target"
)

// ChunkBytes is the maximum payload size per SessionBackup.append call (1 MiB).
// Upstream: apps/p4/plugins/backup/contract.ts:189.
const ChunkBytes = 1024 * 1024

// TickManage is the sole people-only tick on BackupKind.
const TickManage = "manage"

// Branded ID types for backup.
type (
	BackupTargetID string
	DeviceID       string
	UploadID       string
	CopyID         string
)

var copyIDRe = regexp.MustCompile(`^[0-9a-f]{8}$`)

// Valid reports whether c matches ^[0-9a-f]{8}$.
func (c CopyID) Valid() bool {
	return copyIDRe.MatchString(string(c))
}

// CopyName returns name or "<name>.<copy>" when copy is non-empty.
// Upstream: apps/p4/plugins/backup/contract.ts:225-227.
func CopyName(name string, copyID CopyID) string {
	if copyID == "" {
		return name
	}
	return name + "." + string(copyID)
}

// StateKind is one of the 4 stored session backup state kinds.
type StateKind string

const (
	StateSynced   StateKind = "synced"
	StateRetrying StateKind = "retrying"
	StatePaused   StateKind = "paused"
	StateStopped  StateKind = "stopped"
)

// Valid reports whether k is a valid stored StateKind.
func (k StateKind) Valid() bool {
	return k == StateSynced || k == StateRetrying || k == StatePaused || k == StateStopped
}

// BackupState is a store's stored backup state.
// Upstream: apps/p4/plugins/backup/contract.ts:66-78.
type BackupState struct {
	Kind   StateKind `json:"kind"`
	Reason string    `json:"reason,omitempty"` // paused: "off"|"no_target"; stopped: "diverged"|"behind"|"refused"|"invalid_target"|"catch_up_failed"
	Error  string    `json:"error,omitempty"`  // retrying or stopped
}

// BackupStatusState is BackupState or "uploading" (never persisted to SQLite).
type BackupStatusState struct {
	Kind   string `json:"kind"` // "synced"|"retrying"|"paused"|"stopped"|"uploading"
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BackupStatus is what an uploader reports (kept in memory for uploading/syncedHead).
// Upstream: apps/p4/plugins/backup/contract.ts:86-93.
type BackupStatus struct {
	State      BackupStatusState `json:"state"`
	SyncedHead *int64            `json:"syncedHead,omitempty"`
	ReportedAt int64             `json:"reportedAt"`
}

// Counts tracks how many sessions are in each stored StateKind.
// Upstream: apps/p4/plugins/backup/contract.ts:102-105.
type Counts struct {
	Synced   int `json:"synced"`
	Retrying int `json:"retrying"`
	Paused   int `json:"paused"`
	Stopped  int `json:"stopped"`
}

// SessionBackupRow is one row of BackupsList.list.
// Upstream: apps/p4/plugins/backup/contract.ts:108-111.
type SessionBackupRow struct {
	Session   string      `json:"session"`
	State     BackupState `json:"state"`
	ChangedAt int64       `json:"changedAt"`
}

// TargetChoice is the owner's chosen backup target type and opaque settings.
// Upstream: apps/p4/plugins/backup/contract.ts:117-120.
type TargetChoice struct {
	Type     string `json:"type"`
	Settings any    `json:"settings"`
}

// ChosenTarget is the persisted target choice with its generated BackupTargetID.
// Upstream: apps/p4/plugins/backup/contract.ts:127-130.
type ChosenTarget struct {
	Target   BackupTargetID `json:"target"`
	Type     string         `json:"type"`
	Settings any            `json:"settings"`
}

// CopyMeta is metadata written for a conflicted copy at the target.
// Upstream: apps/p4/plugins/backup/contract.ts:219-222.
type CopyMeta struct {
	CopyOf string `json:"copyOf"`
	Reason string `json:"reason"` // "diverged"
	From   string `json:"from"`
	At     string `json:"at"`
}

// PutResult is the wire representation of Chord's sync.PutBatchResult.
type PutResult struct {
	Type   string   `json:"type"` // "created"|"exists"|"not_head"|"refused"
	To     int64    `json:"to,omitempty"`
	Device DeviceID `json:"device,omitempty"`
	Head   int64    `json:"head,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// Begun is the answer to SessionBackup.begin.
type Begun struct {
	Kind   string     `json:"kind"` // "upload"|"result"
	Upload UploadID   `json:"upload,omitempty"`
	Result *PutResult `json:"result,omitempty"`
}

// Message keys from apps/p4/plugins/backup/messages.ts.
const (
	MsgPlugin             = "plugin"
	MsgKindTitle          = "kindTitle"
	MsgTickManage         = "tickManage"
	MsgNoTarget           = "noTarget"
	MsgNoSession          = "noSession"
	MsgFolder             = "folder"
	MsgNoTargetType       = "noTargetType"
	MsgBadTargetSettings  = "badTargetSettings"
	MsgMachineUnavailable = "machineUnavailable"
	MsgFolderMissing      = "folderMissing"
	MsgNotAFolder         = "notAFolder"
	MsgNoAccess           = "noAccess"
	MsgNotAbsolute        = "notAbsolute"
	MsgInsidePiData       = "insidePiData"
)

// Message builds a contracts.MessageData in the p4.backup namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// Shared Chord schemas for backup contracts.
var (
	StateKindSchema = contracts.OneOf("synced", "retrying", "paused", "stopped")

	BackupStateSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("synced"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("retrying")), contracts.Prop("error", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("paused")), contracts.Prop("reason", contracts.OneOf("off", "no_target"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("stopped")),
			contracts.Prop("reason", contracts.OneOf("diverged", "behind", "refused", "invalid_target", "catch_up_failed")),
			contracts.Prop("error", contracts.Str()),
		),
	})

	BackupStatusSchema = contracts.Obj(
		contracts.Prop("state", contracts.Union([]contracts.Schema{
			BackupStateSchema,
			contracts.Obj(contracts.Prop("kind", contracts.Lit("uploading"))),
		})),
		contracts.Prop("syncedHead", contracts.Opt(contracts.Num())),
		contracts.Prop("reportedAt", contracts.Num()),
	)

	CountsSchema = contracts.Obj(
		contracts.Prop("synced", contracts.Num()),
		contracts.Prop("retrying", contracts.Num()),
		contracts.Prop("paused", contracts.Num()),
		contracts.Prop("stopped", contracts.Num()),
	)

	SessionBackupRowSchema = contracts.Obj(
		contracts.Prop("session", contracts.Str()),
		contracts.Prop("state", BackupStateSchema),
		contracts.Prop("changedAt", contracts.Num()),
	)

	TargetChoiceSchema = contracts.Obj(
		contracts.Prop("type", contracts.Str(contracts.Min(1), contracts.Max(100))),
		contracts.Prop("settings", contracts.Unknown()),
	)

	ChosenTargetSchema = contracts.Obj(
		contracts.Prop("target", contracts.Str()),
		contracts.Prop("type", contracts.Str()),
		contracts.Prop("settings", contracts.Unknown()),
	)

	PutResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("type", contracts.Lit("created"))),
		contracts.Obj(contracts.Prop("type", contracts.Lit("exists")), contracts.Prop("to", contracts.Int()), contracts.Prop("device", contracts.Str())),
		contracts.Obj(contracts.Prop("type", contracts.Lit("not_head")), contracts.Prop("head", contracts.Int())),
		contracts.Obj(contracts.Prop("type", contracts.Lit("refused")), contracts.Prop("reason", contracts.OneOf("content_mismatch", "next_id_regression", "protocol_too_old"))),
	})

	BegunSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("upload")), contracts.Prop("upload", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("result")), contracts.Prop("result", PutResultSchema)),
	})

	CopyIDSchema = contracts.Str(contracts.Pattern(`^[0-9a-f]{8}$`))
)

// BackupKind is the singleton `p4.backup.backup` ThingKind in Pi.
// Upstream: apps/p4/plugins/backup/contract.ts:140-167.
var BackupKind = mustDefineBackupKind()

func mustDefineBackupKind() *things.ThingKind {
	inputSchema := contracts.Obj()
	k, err := things.DefineThing(PluginID("backup"), things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersPlugin,
		One:     &things.OneThingDeclaration{Name: "Backup", Input: map[string]any{}},
		Input:   &inputSchema,
		State: map[string]contracts.Schema{
			"enabled": contracts.Bool(),
			"target":  contracts.Union([]contracts.Schema{ChosenTargetSchema, contracts.Nul()}),
			"server":  contracts.Union([]contracts.Schema{BackupStatusSchema, contracts.Nul()}),
			"counts":  CountsSchema,
		},
		Methods: map[string]*contracts.Method{
			"setEnabled": contracts.NewMethod(contracts.Bool()),
			"setTarget":  contracts.NewMethod(contracts.Union([]contracts.Schema{TargetChoiceSchema, contracts.Nul()})),
		},
		Ticks: map[string]things.TickDeclaration{
			TickManage: {
				Label: ptrMsg(Message(MsgTickManage)),
				For:   things.TickForPeople,
				Gives: []string{"enabled", "target", "server", "counts", "setEnabled", "setTarget"},
			},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("backup: define BackupKind: %v", err))
	}
	return k
}

// BackupsList is the remote contract `p4.backup.list` v1.
// Upstream: apps/p4/plugins/backup/contract.ts:178-186.
var BackupsList = mustRemoteContract(PluginID("list"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("backup", contracts.Str()),
		contracts.Prop("screen", contracts.Str()),
		contracts.Prop("state", StateKindSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return base.ServerAddress(), nil },
	Admission:   ptrSchema(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("list", contracts.Obj(
			contracts.Prop("rows", contracts.Arr(SessionBackupRowSchema)),
			contracts.Prop("moreAfter", contracts.Bool()),
		)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("more", contracts.NewMethod()),
	},
})

// SessionBackup is the worker-only remote contract `p4.backup.session` v1.
// Upstream: apps/p4/plugins/backup/contract.ts:256-271.
var SessionBackup = mustRemoteContract(PluginID("session"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return base.ServerAddress(), nil },
	Admission:   ptrSchema(contracts.Obj(contracts.Prop("session", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("enabled", contracts.Bool()),
		contracts.StateEntry("device", contracts.Str()),
		contracts.StateEntry("target", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("report", contracts.NewMethod(contracts.Obj(
			contracts.Prop("status", BackupStatusSchema),
			contracts.Prop("target", contracts.Opt(contracts.Str())),
		))),
		contracts.Meth("begin", contracts.NewMethod(contracts.Obj(
			contracts.Prop("after", contracts.Int()),
			contracts.Prop("to", contracts.Int()),
			contracts.Prop("archive", contracts.Opt(contracts.Bool())),
			contracts.Prop("copy", contracts.Opt(CopyIDSchema)),
		), BegunSchema)),
		contracts.Meth("describe", contracts.NewMethod(contracts.Obj(
			contracts.Prop("copy", CopyIDSchema),
			contracts.Prop("at", contracts.Str()),
		))),
		contracts.Meth("append", contracts.NewMethod(contracts.Obj(
			contracts.Prop("upload", contracts.Str()),
			contracts.Prop("bytes", contracts.Bytes(contracts.Max(ChunkBytes))),
		))),
		contracts.Meth("finish", contracts.NewMethod(contracts.Obj(
			contracts.Prop("upload", contracts.Str()),
		), PutResultSchema)),
		contracts.Meth("abort", contracts.NewMethod(contracts.Obj(
			contracts.Prop("upload", contracts.Str()),
		))),
	},
})

// LiveSessionsSelection is the `p4.backup.live-sessions` SelectionSpec.
// Upstream: apps/p4/plugins/backup/catch-up.ts:72-76.
var LiveSessionsSelection = &things.SelectionSpec{
	Name:       PluginID("live-sessions"),
	ThingKinds: []string{"p4.sessions.session"},
	Depth:      "everything",
}

// BackupTargetsRegistry is the registry `p4.backup.targets` v1.
// Upstream: apps/p4/plugins/backup/targets.ts:66-69.
var BackupTargetsRegistry = mustRegistry[BackupTargetType, map[string]BackupTargetType](PluginID("targets"), 1)

var (
	BackupDevice = mustLocalContract(PluginID("device"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("device", contracts.Str()),
		},
	})

	BackupStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("enabled", contracts.Bool()),
			contracts.Mem("setEnabled", contracts.NewMethod(contracts.Bool())),
			contracts.Mem("target", contracts.Union([]contracts.Schema{ChosenTargetSchema, contracts.Nul()})),
			contracts.Mem("setTarget", contracts.NewMethod(contracts.Union([]contracts.Schema{TargetChoiceSchema, contracts.Nul()}))),
			contracts.Mem("states", contracts.Queries(SessionBackupRowSchema, []contracts.Property{
				contracts.Prop("one", contracts.Obj(contracts.Prop("session", contracts.Str()))),
				contracts.Prop("inState", contracts.Obj(contracts.Prop("state", StateKindSchema))),
			})),
			contracts.Mem("counts", CountsSchema),
			contracts.Mem("report", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("status", BackupStatusSchema),
			))),
			contracts.Mem("has", contracts.NewMethod(contracts.Obj(contracts.Prop("session", contracts.Str())), contracts.Bool())),
			contracts.Mem("track", contracts.NewMethod(contracts.Obj(contracts.Prop("session", contracts.Str())))),
			contracts.Mem("forget", contracts.NewMethod(contracts.Obj(contracts.Prop("session", contracts.Str())))),
		},
	})

	UploadsContract = mustLocalContract(PluginID("uploads"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("begin", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("after", contracts.Int()),
				contracts.Prop("to", contracts.Int()),
				contracts.Prop("archive", contracts.Opt(contracts.Bool())),
				contracts.Prop("copy", contracts.Opt(CopyIDSchema)),
			), BegunSchema)),
			contracts.Mem("describe", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("copy", CopyIDSchema),
				contracts.Prop("at", contracts.Str()),
			))),
			contracts.Mem("append", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("upload", contracts.Str()),
				contracts.Prop("bytes", contracts.Bytes(contracts.Max(ChunkBytes))),
			))),
			contracts.Mem("finish", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("upload", contracts.Str()),
			), PutResultSchema)),
			contracts.Mem("abort", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("upload", contracts.Str()),
			))),
			contracts.Mem("drain", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
			))),
		},
	})

	CatchUpContract = mustLocalContract(PluginID("catch-up"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("reported", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("kind", StateKindSchema),
				contracts.Prop("target", contracts.Opt(contracts.Str())),
			))),
			contracts.Mem("pending", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("sessions", contracts.Arr(contracts.Str())),
					contracts.Prop("target", contracts.Str()),
				),
				contracts.Arr(contracts.Str()),
			)),
			contracts.Mem("failed", contracts.NewMethod(contracts.Obj(
				contracts.Prop("session", contracts.Str()),
				contracts.Prop("target", contracts.Str()),
				contracts.Prop("error", contracts.Str()),
			))),
			contracts.Mem("settle", contracts.NewMethod(
				contracts.Obj(contracts.Prop("session", contracts.Str())),
				StateKindSchema,
			)),
			contracts.Mem("forget", contracts.NewMethod(contracts.Obj(contracts.Prop("session", contracts.Str())))),
		},
	})

	DeletionsContract = mustLocalContract(PluginID("deletions"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("deleted", contracts.NewMethod(contracts.Obj(contracts.Prop("workspace", contracts.Str())))),
		},
	})

	ServerBackupContract = mustLocalContract(PluginID("server"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("status", contracts.Union([]contracts.Schema{BackupStatusSchema, contracts.Nul()})),
			contracts.Mem("upload", contracts.NewMethod()),
		},
	})
)

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("backup: define local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("backup: define remote contract %s: %v", name, err))
	}
	return c
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("backup: define registry %s: %v", name, err))
	}
	return r
}

func ptrMsg(m contracts.MessageData) *contracts.MessageData { return &m }
func ptrSchema(s contracts.Schema) *contracts.Schema        { return &s }
