package roamthings

import (
	"context"
	"sync"
)

// Web contract tokens, prop contracts, ActionRunner (`useAction`), and MakeIn (`useMakeIn`).
// Upstream: apps/p4/src/things/contract.web.ts.

// Page component tokens registered under `pi.things.<name>`.
var (
	HostedViewToken     = PluginID("hosted-view")
	PageViewToken       = PluginID("page-view")
	SheetFrameToken     = PluginID("sheet-frame")
	RowSheetToken       = PluginID("row-sheet")
	ConfirmSheetToken   = PluginID("confirm-sheet")
	SettingsToken       = PluginID("settings")
	AppCannotShowToken  = PluginID("app-cannot-show")
	HereRowsToken       = PluginID("here-rows")
	AddThingToken       = PluginID("add-thing")
	PrivateChoiceToken  = PluginID("private-choice")
	MoveDialogToken     = PluginID("move-dialog")
	MovedNoticeToken    = PluginID("moved-notice")
	InviteToken         = PluginID("invite")
	ShareToken          = PluginID("share")
	ManageDialogToken   = PluginID("manage-dialog")
	FromLabelToken      = PluginID("from-label")
	PersonDetailsToken  = PluginID("person-details")
	PersonNameToken     = PluginID("person-name")
	ErrorLineToken      = PluginID("error-line")
	NotAvailableToken   = PluginID("not-available")
	PickerShellToken    = PluginID("picker-shell")
	ThingTitleToken     = PluginID("thing-title")
	WorkspaceTitleToken = PluginID("workspace-title")
	TitleRowToken       = PluginID("title-row")
)

// SettingsTarget identifies a workspace or a thing as seen from a workspace for Settings.
type SettingsTarget struct {
	Kind      string // "workspace" | "thing"
	Workspace string
	Thing     string
}

// Added describes what an add sheet created (either a thing or a child workspace).
type Added struct {
	Kind      string // "thing" | "workspace"
	Thing     string
	Workspace string
}

// Moving describes what MoveDialog moves (a workspace below parent, or a thing living in from).
type Moving struct {
	Moving    string // "workspace" | "thing"
	Parent    string
	Workspace string
	Kind      string
	From      string
	Thing     string
	Name      string
}

// TitleGear describes TitleRow's Settings gear button state.
type TitleGear struct {
	Label    string
	Shown    bool
	Only     bool
	OnToggle func()
	Data     RowData
}

// ActionSnapshot is the observable state of ActionRunner (overlapping call tracking + last error text).
type ActionSnapshot struct {
	Pending bool
	Error   string
}

// ActionRunner implements the state machine of `useAction`: tracks concurrent in-flight calls
// so Pending stays true until the last overlapping call finishes, clears Error on start, and
// captures formatted error text on failure.
type ActionRunner struct {
	mu        sync.Mutex
	running   int
	lastError string
	errorText func(err error) string
}

// NewActionRunner creates an ActionRunner using errorText to format errors (defaults to err.Error()).
func NewActionRunner(errorText func(err error) string) *ActionRunner {
	if errorText == nil {
		errorText = func(err error) string {
			if err == nil {
				return ""
			}
			return err.Error()
		}
	}
	return &ActionRunner{errorText: errorText}
}

// Snapshot returns the current Pending and Error state.
func (a *ActionRunner) Snapshot() ActionSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return ActionSnapshot{Pending: a.running > 0, Error: a.lastError}
}

// Run executes call synchronously while updating concurrent running count and capturing any error.
func (a *ActionRunner) Run(ctx context.Context, call func(ctx context.Context) error) {
	a.mu.Lock()
	a.running++
	a.lastError = ""
	a.mu.Unlock()

	err := call(ctx)

	a.mu.Lock()
	if err != nil {
		a.lastError = a.errorText(err)
	}
	a.running--
	a.mu.Unlock()
}

// MakeIn holds workspace via open, invokes MakeThrough for kindName, and releases the hold.
func MakeIn[I any](
	ctx context.Context,
	open func(ctx context.Context, workspace string) (WorkspaceMakeHandle, func(), error),
	workspace, kindName string,
	fields MakeFields[I],
) (string, error) {
	handle, release, err := open(ctx, workspace)
	if err != nil {
		return "", err
	}
	if release != nil {
		defer release()
	}
	return MakeThrough(ctx, handle, kindName, fields)
}
