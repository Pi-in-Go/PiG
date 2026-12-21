package environments

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// KeepTerminalConfig configures keeping a terminal in a daemon's holder under scope and tag.
// Upstream: @earendil-works/p4/v1/server (`TerminalOptions.keep`).
type KeepTerminalConfig struct {
	Scope string
	Tag   any
}

// TerminalOptions configures opening a new terminal on a machine over its pi-env connection.
// Upstream: @earendil-works/p4/v1/server (`TerminalOptions`).
type TerminalOptions struct {
	Cwd    string
	Argv   []string
	Env    map[string]string
	Cols   int
	Rows   int
	Keep   *KeepTerminalConfig
	OnData func(bytes []byte, offset int)
}

// AttachTerminalOptions configures attaching to a kept terminal on a machine.
// Upstream: @earendil-works/p4/v1/server (`AttachTerminalOptions`).
type AttachTerminalOptions struct {
	Scope  string
	ID     string
	From   int
	OnData func(bytes []byte, offset int)
}

// KeptTerminal describes a kept terminal listed by a machine's pi-env daemon.
// Upstream: @earendil-works/p4/v1/server (`KeptTerminal`).
type KeptTerminal struct {
	ID        string
	Tag       any
	StartedAt base.EpochMs
	ExitCode  *int
}

// RemoteTerminal is a live terminal session attached to a machine's pi-env connection.
// Upstream: @earendil-works/p4/v1/server (`RemoteTerminal`).
type RemoteTerminal interface {
	Kept() string
	Write(data []byte) error
	Resize(cols, rows int) error
	Close() error
}

// KeptTerminals binds pi-env's kept terminal operations (`open`, `attach`, `list`, `close`)
// to one machine connection. A kept terminal's program outlives the connection that started it,
// and a later connection lists it and attaches to it.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`KeptTerminals`).
type KeptTerminals interface {
	Open(ctx context.Context, options TerminalOptions) (RemoteTerminal, error)
	Attach(ctx context.Context, options AttachTerminalOptions) (RemoteTerminal, error)
	List(ctx context.Context, scope string) ([]KeptTerminal, error)
	Close(ctx context.Context, scope, id string) error
}

// TerminalConnection abstracts the kept-terminal calls on a pi-env connection.
// Upstream: @earendil-works/p4/v1/server (`openTerminal`, `attachTerminal`, `listTerminals`, `closeTerminal`).
type TerminalConnection interface {
	OpenTerminal(ctx context.Context, options TerminalOptions) (RemoteTerminal, error)
	AttachTerminal(ctx context.Context, options AttachTerminalOptions) (RemoteTerminal, error)
	ListTerminals(ctx context.Context, scope string) ([]KeptTerminal, error)
	CloseTerminal(ctx context.Context, scope, id string) error
}

type boundKeptTerminals struct {
	connection TerminalConnection
}

// NewKeptTerminals returns the KeptTerminals of the machine behind connection.
// Upstream: apps/p4/plugins/environments/kept-terminals.ts (`keptTerminals`).
func NewKeptTerminals(connection TerminalConnection) KeptTerminals {
	if connection == nil {
		return nil
	}
	return &boundKeptTerminals{connection: connection}
}

func (k *boundKeptTerminals) Open(ctx context.Context, options TerminalOptions) (RemoteTerminal, error) {
	return k.connection.OpenTerminal(ctx, options)
}

func (k *boundKeptTerminals) Attach(ctx context.Context, options AttachTerminalOptions) (RemoteTerminal, error) {
	return k.connection.AttachTerminal(ctx, options)
}

func (k *boundKeptTerminals) List(ctx context.Context, scope string) ([]KeptTerminal, error) {
	return k.connection.ListTerminals(ctx, scope)
}

func (k *boundKeptTerminals) Close(ctx context.Context, scope, id string) error {
	return k.connection.CloseTerminal(ctx, scope, id)
}
