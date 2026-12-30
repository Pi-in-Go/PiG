package roambackup

import (
	"fmt"
	"regexp"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// TickManage is the sole people-only tick on BackupKind.
// Upstream: apps/p4/plugins/backup/contract.ts.
const TickManage = "manage"

// ChunkBytes is the maximum payload size per SessionBackup.append call (1 MiB).
// Upstream: apps/p4/plugins/backup/own.ts (`CHUNK_BYTES`).
const ChunkBytes = 1024 * 1024

// PluginError codes returned when an upload cannot begin (their details hold `{ message }`).
// Upstream: apps/p4/plugins/backup/own.ts (`NO_TARGET`, `SESSION_GONE`, `UNREACHABLE`, `INVALID_TARGET`).
var (
	ErrNoTarget      = PluginID("no-target")
	ErrSessionGone   = PluginID("session-gone")
	ErrUnreachable   = PluginID("unreachable")
	ErrInvalidTarget = PluginID("invalid-target")
)

// Branded ID types for the backup plugin.
// Upstream: apps/p4/plugins/backup/contract.ts and apps/p4/plugins/backup/own.ts.
type (
	BackupTargetID string
	BackupID       string
	DeviceID       string
	UploadID       string
	CopyID         string
)

var copyIDRe = regexp.MustCompile(`^[0-9a-f]{8}$`)

// Valid reports whether c matches `^[0-9a-f]{8}$` (upstream `CopyId` schema).
func (c CopyID) Valid() bool {
	return copyIDRe.MatchString(string(c))
}

// CopyName returns the name at the target of the store named `name` (a session's id, or the server's),
// or `<name>.<copy>` when copy is non-empty.
// Upstream: apps/p4/plugins/backup/own.ts (`copyName`).
func CopyName(name string, copyID CopyID) string {
	if copyID == "" {
		return name
	}
	return name + "." + string(copyID)
}

// StateKind is the kind of a state a session's row stores: every BackupState kind.
// Upstream: apps/p4/plugins/backup/own.ts (`StateKind`).
type StateKind string

const (
	StateSynced   StateKind = "synced"
	StateRetrying StateKind = "retrying"
	StatePaused   StateKind = "paused"
	StateStopped  StateKind = "stopped"
)

// Valid reports whether k is one of the 4 stored state kinds.
func (k StateKind) Valid() bool {
	return k == StateSynced || k == StateRetrying || k == StatePaused || k == StateStopped
}

// BackupState is a store's stored backup state.
// Upstream: apps/p4/plugins/backup/contract.ts (`BackupState`).
type BackupState struct {
	Kind   StateKind `json:"kind"`
	Reason string    `json:"reason,omitempty"`
	Error  string    `json:"error,omitempty"`
}

// BackupStatusState is BackupState or `uploading` (kept in memory, never stored).
// Upstream: apps/p4/plugins/backup/contract.ts (`BackupStatus["state"]`).
type BackupStatusState struct {
	Kind   string `json:"kind"` // "synced" | "retrying" | "paused" | "stopped" | "uploading"
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// BackupStatus is what an uploader reports: state (or uploading), optional syncedHead, and reportedAt epoch ms.
// Upstream: apps/p4/plugins/backup/contract.ts (`BackupStatus`).
type BackupStatus struct {
	State      BackupStatusState `json:"state"`
	SyncedHead *int64            `json:"syncedHead,omitempty"`
	ReportedAt int64             `json:"reportedAt"`
}

// Counts tracks how many sessions are in each stored state.
// Upstream: apps/p4/plugins/backup/contract.ts (`Counts`).
type Counts struct {
	Synced   int `json:"synced"`
	Retrying int `json:"retrying"`
	Paused   int `json:"paused"`
	Stopped  int `json:"stopped"`
}

// TargetChoice is where backups go, as the owner chose it.
// Upstream: apps/p4/plugins/backup/contract.ts (`TargetChoice`).
type TargetChoice struct {
	Type     string `json:"type"`
	Settings any    `json:"settings"`
}

// PiBackup is a Pi's backup at a target: its device id and machine name (nil when none was recorded).
// Upstream: apps/p4/plugins/backup/contract.ts (`PiBackup`).
type PiBackup struct {
	Device string  `json:"device"`
	Name   *string `json:"name"`
}

// ChosenTarget is the persisted target choice with its generated BackupTargetID.
// Upstream: apps/p4/plugins/backup/contract.ts (`ChosenTarget`).
type ChosenTarget struct {
	Target   BackupTargetID `json:"target"`
	Type     string         `json:"type"`
	Settings any            `json:"settings"`
}

// SessionBackupRow is one row of BackupsList: the session, its state, and since when.
// Upstream: apps/p4/plugins/backup/own.ts (`SessionBackupRow`).
type SessionBackupRow struct {
	Session   string      `json:"session"`
	State     BackupState `json:"state"`
	ChangedAt int64       `json:"changedAt"`
}

// CopyMeta is metadata written for a conflicted copy at the target.
// Upstream: apps/p4/plugins/backup/own.ts (`CopyMeta`).
type CopyMeta struct {
	CopyOf string `json:"copyOf"`
	Reason string `json:"reason"` // "diverged"
	From   string `json:"from"`
	At     string `json:"at"`
}

// PutResult is the wire representation of Chord's PutBatchResult.
// Upstream: apps/p4/plugins/backup/own.ts (`PutResult`).
type PutResult struct {
	Type   string   `json:"type"` // "created" | "exists" | "not_head" | "refused"
	To     int64    `json:"to,omitempty"`
	Device DeviceID `json:"device,omitempty"`
	Head   int64    `json:"head,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// Begun is SessionBackup.begin's answer: an upload handle or an immediate PutResult.
// Upstream: apps/p4/plugins/backup/own.ts (`Begun`).
type Begun struct {
	Kind   string     `json:"kind"` // "upload" | "result"
	Upload UploadID   `json:"upload,omitempty"`
	Result *PutResult `json:"result,omitempty"`
}

// Shared Chord schemas for `pi.backup` contracts.
// Upstream: apps/p4/plugins/backup/contract.ts and apps/p4/plugins/backup/own.ts.
var (
	DeviceIDSchema       = contracts.Str()
	UploadIDSchema       = contracts.Str()
	BackupTargetIDSchema = contracts.Str()
	BackupIDSchema       = contracts.Str()
	CopyIDSchema         = contracts.Str(contracts.Pattern(`^[0-9a-f]{8}$`))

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

	TargetChoiceSchema = contracts.Obj(
		contracts.Prop("type", contracts.Str(contracts.Min(1), contracts.Max(100))),
		contracts.Prop("settings", contracts.Unknown()),
	)

	PiBackupSchema = contracts.Obj(
		contracts.Prop("device", contracts.Str()),
		contracts.Prop("name", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
	)

	ChosenTargetSchema = contracts.Obj(
		contracts.Prop("target", BackupTargetIDSchema),
		contracts.Prop("type", contracts.Str()),
		contracts.Prop("settings", contracts.Unknown()),
	)

	SessionBackupRowSchema = contracts.Obj(
		contracts.Prop("session", contracts.Str()),
		contracts.Prop("state", BackupStateSchema),
		contracts.Prop("changedAt", contracts.Num()),
	)

	CopyMetaSchema = contracts.Obj(
		contracts.Prop("copyOf", contracts.Str()),
		contracts.Prop("reason", contracts.OneOf("diverged")),
		contracts.Prop("from", contracts.Str()),
		contracts.Prop("at", contracts.Str()),
	)

	PutResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("type", contracts.Lit("created"))),
		contracts.Obj(contracts.Prop("type", contracts.Lit("exists")), contracts.Prop("to", contracts.Int()), contracts.Prop("device", DeviceIDSchema)),
		contracts.Obj(contracts.Prop("type", contracts.Lit("not_head")), contracts.Prop("head", contracts.Int())),
		contracts.Obj(contracts.Prop("type", contracts.Lit("refused")), contracts.Prop("reason", contracts.OneOf("content_mismatch", "next_id_regression", "protocol_too_old"))),
	})

	BegunSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("upload")), contracts.Prop("upload", UploadIDSchema)),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("result")), contracts.Prop("result", PutResultSchema)),
	})
)

// BackupKind is the singleton `pi.backup.backup` ThingKind in Pi, fixed in Pi and owned by Manage.
// Upstream: apps/p4/plugins/backup/contract.ts (`BackupKind`).
var BackupKind = mustDefineBackupKind()

func mustDefineBackupKind() *things.ThingKind {
	inputSchema := contracts.Obj()
	k, err := things.DefineThing(PluginID("backup"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersPlugin,
		Workspaces: things.WorkspacesOne,
		One:        &things.OneThingDeclaration{Name: "Backup", Input: map[string]any{}},
		Input:      &inputSchema,
		State: map[string]contracts.Schema{
			"enabled": contracts.Bool(),
			"target":  contracts.Union([]contracts.Schema{ChosenTargetSchema, contracts.Nul()}),
			"server":  contracts.Union([]contracts.Schema{BackupStatusSchema, contracts.Nul()}),
			"counts":  CountsSchema,
		},
		Methods: map[string]*contracts.Method{
			"setEnabled": contracts.NewMethod(contracts.Bool()),
			"setTarget":  contracts.NewMethod(contracts.Union([]contracts.Schema{TargetChoiceSchema, contracts.Nul()})),
			"isNew":      contracts.NewMethod(contracts.Obj(), contracts.Bool()),
			"backupsIn":  contracts.NewMethod(TargetChoiceSchema, contracts.Arr(PiBackupSchema)),
			"restore": contracts.NewMethod(contracts.Obj(
				contracts.Prop("target", TargetChoiceSchema),
				contracts.Prop("device", contracts.Str()),
			)),
		},
		Ticks: map[string]things.TickDeclaration{
			TickManage: {
				Label: ptrMsg(Message(MsgTickManage)),
				For:   things.TickForPeople,
				Gives: []string{"enabled", "target", "server", "counts", "setEnabled", "setTarget", "isNew", "backupsIn", "restore"},
			},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roambackup: define BackupKind: %v", err))
	}
	return k
}

// BackupsList is the remote contract `pi.backup.list` v1.
// Upstream: apps/p4/plugins/backup/own.ts (`BackupsList`).
var BackupsList = mustRemoteContract(PluginID("list"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("backup", BackupIDSchema),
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

// SessionBackup is the worker-only remote contract `pi.backup.session` v1.
// Upstream: apps/p4/plugins/backup/own.ts (`SessionBackup`).
var SessionBackup = mustRemoteContract(PluginID("session"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return base.ServerAddress(), nil },
	Admission:   ptrSchema(contracts.Obj(contracts.Prop("session", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("enabled", contracts.Bool()),
		contracts.StateEntry("device", DeviceIDSchema),
		contracts.StateEntry("target", contracts.Union([]contracts.Schema{BackupTargetIDSchema, contracts.Nul()})),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("report", contracts.NewMethod(contracts.Obj(
			contracts.Prop("status", BackupStatusSchema),
			contracts.Prop("target", contracts.Opt(BackupTargetIDSchema)),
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
			contracts.Prop("upload", UploadIDSchema),
			contracts.Prop("bytes", contracts.Bytes(contracts.Max(ChunkBytes))),
		))),
		contracts.Meth("finish", contracts.NewMethod(contracts.Obj(
			contracts.Prop("upload", UploadIDSchema),
		), PutResultSchema)),
		contracts.Meth("abort", contracts.NewMethod(contracts.Obj(
			contracts.Prop("upload", UploadIDSchema),
		))),
	},
})

// OnboardingContract is the local contract `pi.backup.onboarding` v1.
// Upstream: apps/p4/plugins/backup/onboarding.ts (`Onboarding`).
var OnboardingContract = mustLocalContract(PluginID("onboarding"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("isNew", contracts.NewMethod(contracts.Obj(), contracts.Bool())),
		contracts.Mem("backupsIn", contracts.NewMethod(TargetChoiceSchema, contracts.Arr(PiBackupSchema))),
		contracts.Mem("restore", contracts.NewMethod(contracts.Obj(
			contracts.Prop("target", TargetChoiceSchema),
			contracts.Prop("device", contracts.Str()),
		))),
	},
})

// BackupTargetsRegistry is the registry `pi.backup.targets` v1.
// Upstream: apps/p4/plugins/backup/targets.ts (`BackupTargets`).
var BackupTargetsRegistry = mustRegistry[BackupTargetType, map[string]registries.RegistryEntry[BackupTargetType]](PluginID("targets"), 1)

// LiveSessionsSelection is the `pi.backup.live-sessions` SelectionSpec.
// Upstream: apps/p4/plugins/backup/catch-up.ts.
var LiveSessionsSelection = &things.SelectionSpec{
	Name:       PluginID("live-sessions"),
	ThingKinds: []string{"pi.sessions.session"},
	Depth:      "everything",
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roambackup: define local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roambackup: define remote contract %s: %v", name, err))
	}
	return c
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roambackup: define registry %s: %v", name, err))
	}
	return r
}

func ptrMsg(m contracts.MessageData) *contracts.MessageData { return &m }
func ptrSchema(s contracts.Schema) *contracts.Schema        { return &s }
