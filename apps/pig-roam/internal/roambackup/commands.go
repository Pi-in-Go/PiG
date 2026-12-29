package roambackup

import (
	"context"
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Server command names contributed by the backup plugin over the server socket.
// Upstream: apps/p4/plugins/backup/commands.ts.
const (
	CommandBackupMachines = "backup-machines"
	CommandBackupList     = "backup-list"
	CommandBackupRestore  = "backup-restore"
)

// CommandFrom describes where backups live as named on the command line (`radius` or `folder`).
// Upstream: apps/p4/plugins/backup/commands.ts (`From`).
type CommandFrom struct {
	Kind    string `json:"kind"` // "radius" | "folder"
	Path    string `json:"path,omitempty"`
	Machine string `json:"machine,omitempty"`
}

// ListCommandArgs are the validated arguments to `backup-list`.
// Upstream: apps/p4/plugins/backup/commands.ts (`ListArgs`).
type ListCommandArgs struct {
	From CommandFrom `json:"from"`
}

// RestoreCommandArgs are the validated arguments to `backup-restore`.
// Upstream: apps/p4/plugins/backup/commands.ts (`RestoreArgs`).
type RestoreCommandArgs struct {
	From   CommandFrom `json:"from"`
	Device string      `json:"device"`
}

// MachineEntry describes one machine visible to the owner in Pi's machine picker.
// Upstream: apps/p4/plugins/backup/commands.ts (`backup-machines`).
type MachineEntry struct {
	Machine string `json:"machine"`
	Name    string `json:"name"`
	Usable  bool   `json:"usable"`
}

// ServerCommandSpec describes one server command contributed by the backup plugin.
type ServerCommandSpec struct {
	Name string
	Run  func(ctx context.Context, args delta.JsonValue) delta.JsonValue
}

// CommandsOptions configures NewCommands.
type CommandsOptions struct {
	ListMachines func(ctx context.Context) ([]MachineEntry, error)
	ThisDevice   func() string
	Onboarding   *OnboardingService
}

// Commands implements `backup-machines`, `backup-list`, and `backup-restore` server commands.
// Upstream: apps/p4/plugins/backup/commands.ts (`serveCommands`).
type Commands struct {
	opts CommandsOptions
}

// NewCommands constructs a Commands handler.
func NewCommands(opts CommandsOptions) *Commands {
	return &Commands{opts: opts}
}

// Specs returns the three ServerCommandSpec descriptors (`backup-machines`, `backup-list`, `backup-restore`).
func (c *Commands) Specs() []ServerCommandSpec {
	return []ServerCommandSpec{
		{Name: CommandBackupMachines, Run: func(ctx context.Context, _ delta.JsonValue) delta.JsonValue { return c.RunMachines(ctx) }},
		{Name: CommandBackupList, Run: func(ctx context.Context, args delta.JsonValue) delta.JsonValue { return c.RunList(ctx, args) }},
		{Name: CommandBackupRestore, Run: func(ctx context.Context, args delta.JsonValue) delta.JsonValue { return c.RunRestore(ctx, args) }},
	}
}

// Run dispatches a named backup command, returning a refused answer if the command name is unknown.
func (c *Commands) Run(ctx context.Context, name string, args delta.JsonValue) delta.JsonValue {
	switch name {
	case CommandBackupMachines:
		return c.RunMachines(ctx)
	case CommandBackupList:
		return c.RunList(ctx, args)
	case CommandBackupRestore:
		return c.RunRestore(ctx, args)
	default:
		return delta.JsonObjectOf("kind", "refused", "text", fmt.Sprintf("backup: unknown command %q", name))
	}
}

// RunMachines executes `backup-machines`, returning usable machines (`{kind: "machines", machines: [{machine, name}]}`).
func (c *Commands) RunMachines(ctx context.Context) delta.JsonValue {
	return Answered(func() (delta.JsonValue, error) {
		if c.opts.ListMachines == nil {
			return delta.JsonObjectOf("kind", "machines", "machines", []any{}), nil
		}
		all, err := c.opts.ListMachines(ctx)
		if err != nil {
			return nil, err
		}
		usable := make([]any, 0, len(all))
		for _, m := range all {
			if !m.Usable {
				continue
			}
			usable = append(usable, delta.JsonObjectOf("machine", m.Machine, "name", m.Name))
		}
		return delta.JsonObjectOf("kind", "machines", "machines", usable), nil
	})
}

// RunList executes `backup-list`, validating args and listing backups via Onboarding.BackupsIn.
func (c *Commands) RunList(ctx context.Context, args delta.JsonValue) delta.JsonValue {
	return Answered(func() (delta.JsonValue, error) {
		parsed, err := CheckListArgs(args)
		if err != nil {
			return nil, err
		}
		if c.opts.Onboarding == nil {
			return nil, data.Invalid("args", "backup: onboarding unavailable")
		}
		thisDevice := ""
		if c.opts.ThisDevice != nil {
			thisDevice = c.opts.ThisDevice()
		}
		target := TargetOf(parsed.From, thisDevice)
		backups, err := c.opts.Onboarding.BackupsIn(ctx, target)
		if err != nil {
			return nil, err
		}
		return delta.JsonObjectOf("kind", "backups", "backups", piBackupsToJSON(backups)), nil
	})
}

// RunRestore executes `backup-restore`, validating args and staging restore via Onboarding.Restore.
func (c *Commands) RunRestore(ctx context.Context, args delta.JsonValue) delta.JsonValue {
	return Answered(func() (delta.JsonValue, error) {
		parsed, err := CheckRestoreArgs(args)
		if err != nil {
			return nil, err
		}
		if c.opts.Onboarding == nil {
			return nil, data.Invalid("args", "backup: onboarding unavailable")
		}
		thisDevice := ""
		if c.opts.ThisDevice != nil {
			thisDevice = c.opts.ThisDevice()
		}
		target := TargetOf(parsed.From, thisDevice)
		if err := c.opts.Onboarding.Restore(ctx, target, parsed.Device); err != nil {
			return nil, err
		}
		return delta.JsonObjectOf("kind", "restoring"), nil
	})
}

// TargetOf builds the TargetChoice for a command-line `from` specification, defaulting a folder's
// machine to thisDevice when omitted.
// Upstream: apps/p4/plugins/backup/commands.ts (`targetOf`).
func TargetOf(from CommandFrom, thisDevice string) TargetChoice {
	if from.Kind == "radius" {
		return TargetChoice{Type: "radius", Settings: map[string]any{}}
	}
	machine := from.Machine
	if machine == "" {
		machine = thisDevice
	}
	return TargetChoice{
		Type:     "folder",
		Settings: map[string]any{"machine": machine, "path": from.Path},
	}
}

// CheckListArgs validates `backup-list`'s trust-boundary arguments against ListArgs.
// Upstream: apps/p4/plugins/backup/commands.ts (`checked(ListArgs, args)`).
func CheckListArgs(args delta.JsonValue) (ListCommandArgs, error) {
	m, err := asObjectMap(args)
	if err != nil {
		return ListCommandArgs{}, data.Invalid("args", "backup: "+err.Error())
	}
	from, err := checkFrom(m["from"])
	if err != nil {
		return ListCommandArgs{}, data.Invalid("args", "backup: "+err.Error())
	}
	return ListCommandArgs{From: from}, nil
}

// CheckRestoreArgs validates `backup-restore`'s trust-boundary arguments against RestoreArgs.
// Upstream: apps/p4/plugins/backup/commands.ts (`checked(RestoreArgs, args)`).
func CheckRestoreArgs(args delta.JsonValue) (RestoreCommandArgs, error) {
	m, err := asObjectMap(args)
	if err != nil {
		return RestoreCommandArgs{}, data.Invalid("args", "backup: "+err.Error())
	}
	from, err := checkFrom(m["from"])
	if err != nil {
		return RestoreCommandArgs{}, data.Invalid("args", "backup: "+err.Error())
	}
	dev, ok := m["device"].(string)
	if !ok || len(dev) < 1 || len(dev) > 200 {
		return RestoreCommandArgs{}, data.Invalid("args", "backup: device must be a string of 1..200 chars")
	}
	return RestoreCommandArgs{From: from, Device: dev}, nil
}

func checkFrom(raw any) (CommandFrom, error) {
	m, err := asObjectMap(raw)
	if err != nil {
		return CommandFrom{}, fmt.Errorf("from: %w", err)
	}
	kind, ok := m["kind"].(string)
	if !ok {
		return CommandFrom{}, errors.New("from.kind must be a string")
	}
	switch kind {
	case "radius":
		return CommandFrom{Kind: "radius"}, nil
	case "folder":
		p, ok := m["path"].(string)
		if !ok || len(p) < 1 || len(p) > 4096 {
			return CommandFrom{}, errors.New("from.path must be a string of 1..4096 chars")
		}
		var machine string
		if rawMachine, exists := m["machine"]; exists && rawMachine != nil {
			ms, ok := rawMachine.(string)
			if !ok || len(ms) < 1 || len(ms) > 200 {
				return CommandFrom{}, errors.New("from.machine must be a string of 1..200 chars")
			}
			machine = ms
		}
		return CommandFrom{Kind: "folder", Path: p, Machine: machine}, nil
	default:
		return CommandFrom{}, fmt.Errorf("from.kind must be \"radius\" or \"folder\", got %q", kind)
	}
}

func asObjectMap(raw any) (map[string]any, error) {
	switch v := raw.(type) {
	case *delta.JsonObject:
		if v == nil {
			return nil, errors.New("expected an object, got null")
		}
		out := make(map[string]any)
		for _, k := range v.Keys() {
			out[k] = v.Value(k)
		}
		return out, nil
	case map[string]any:
		if v == nil {
			return nil, errors.New("expected an object, got null")
		}
		return v, nil
	default:
		return nil, errors.New("expected an object")
	}
}

// Answered runs fn and converts any error into `{ kind: "refused", text }`, rendering the backup plugin's
// own MessageData in English when present, or falling back to err.Error().
// Upstream: apps/p4/plugins/backup/commands.ts (`answered`).
func Answered(run func() (delta.JsonValue, error)) delta.JsonValue {
	res, err := run()
	if err == nil {
		return res
	}
	if msg := OwnMessage(err); msg != nil {
		return delta.JsonObjectOf("kind", "refused", "text", Messages.Render(*msg))
	}
	return delta.JsonObjectOf("kind", "refused", "text", err.Error())
}

// OwnMessage extracts the backup plugin's own MessageData (`namespace == "pi.backup"`) from a ChordError
// or PluginError's details, or returns nil if absent or from another namespace.
// Upstream: apps/p4/plugins/backup/commands.ts (`ownMessage`).
func OwnMessage(err error) *contracts.MessageData {
	if err == nil {
		return nil
	}
	var details delta.JsonValue
	var ce *data.ChordError
	var pe *data.PluginError
	switch {
	case errors.As(err, &ce) && ce.HasDetails:
		details = ce.Details
	case errors.As(err, &pe) && pe.HasDetails:
		details = pe.Details
	default:
		return nil
	}
	root, err := asObjectMap(details)
	if err != nil {
		return nil
	}
	msgMap, err := asObjectMap(root["message"])
	if err != nil {
		return nil
	}
	ns, _ := msgMap["namespace"].(string)
	key, _ := msgMap["key"].(string)
	if ns != Messages.Namespace || key == "" {
		return nil
	}
	var params []any
	switch p := msgMap["params"].(type) {
	case []any:
		params = p
	default:
		params = []any{}
	}
	return &contracts.MessageData{Namespace: ns, Key: key, Params: params}
}
