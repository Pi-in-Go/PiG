package terminals

// MachineTerminals { workspace, machine } on the server: this Pi's kept
// terminals on one machine, for its Settings. Admitted by the machine rule for
// a person (Use there, live). Ports apps/p4/plugins/terminals/machine-terminals.ts.

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

const machineRefreshMs = 5000

// AdmitMachineUser checks that principal is a person whom the machine rule lets use machine in workspace.
func AdmitMachineUser(world *things.World, workspace base.WorkspaceId, machine harness.MachineId, principal data.Principal) error {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok || parsed.Kind != "person" {
		return data.Forbidden("terminals: a machine's terminals are for people")
	}
	caller := things.PersonCaller(string(parsed.Person))
	ans := environments.MachineAnswerOf(world, workspace, machine, caller)
	return environments.CheckMachine(machine, caller, ans)
}

// MachineListing watches and controls a machine's kept terminals for Settings.
type MachineListing struct {
	mu        sync.Mutex
	workspace base.WorkspaceId
	machine   harness.MachineId
	principal data.Principal
	caller    things.Caller
	world     *things.World
	reach     MachineReach
	running   *base.FollowedValue[RunningTerminals]
	rows      *base.FollowedValue[[]MachineTerminalRow]
	refreshMs int
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewMachineListing creates a MachineListing after verifying AdmitMachineUser.
func NewMachineListing(
	workspace base.WorkspaceId,
	machine harness.MachineId,
	principal data.Principal,
	world *things.World,
	reach MachineReach,
	running *base.FollowedValue[RunningTerminals],
) (*MachineListing, error) {
	if err := AdmitMachineUser(world, workspace, machine, principal); err != nil {
		return nil, err
	}
	parsed, _ := base.ParsePrincipal(principal)
	return &MachineListing{
		workspace: workspace,
		machine:   machine,
		principal: principal,
		caller:    things.PersonCaller(string(parsed.Person)),
		world:     world,
		reach:     reach,
		running:   running,
		rows:      base.NewFollowedValue([]MachineTerminalRow{}),
		refreshMs: machineRefreshMs,
	}, nil
}

// Rows returns the observable MachineTerminalRow list.
func (l *MachineListing) Rows() *base.FollowedValue[[]MachineTerminalRow] {
	return l.rows
}

// Start performs the initial refresh and begins periodic refreshes under ctx.
func (l *MachineListing) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	l.mu.Lock()
	l.cancel = cancel
	refreshDur := time.Duration(l.refreshMs) * time.Millisecond
	l.mu.Unlock()

	l.Refresh(runCtx)

	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		ticker := time.NewTicker(refreshDur)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				l.Refresh(runCtx)
			}
		}
	}()
	return nil
}

// Stop halts periodic refreshes and waits for the background loop to exit.
func (l *MachineListing) Stop() {
	l.mu.Lock()
	cancel := l.cancel
	l.cancel = nil
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	l.wg.Wait()
}

// Kill kills kept terminal kept: a held one via TerminalHost.Close, else on the machine alone, then refreshes.
func (l *MachineListing) Kill(ctx context.Context, kept string) error {
	h := l.liveHost()
	terminals, err := l.keptTerminals(ctx)
	if h == nil || err != nil || terminals == nil {
		return nil
	}
	list, err := terminals.List(ctx, h.Scope())
	if err != nil {
		return err
	}
	var entry *KeptTerminalInfo
	for i := range list {
		if list[i].ID == kept {
			entry = &list[i]
			break
		}
	}
	var tag *KeptTag
	if entry != nil {
		tag = TagOf(entry.Tag)
	}
	var held *RunningTerminal
	if tag != nil {
		held = h.Held(tag.Terminal)
	}
	if held != nil && held.Row().Kept == kept {
		if err := h.Close(held); err != nil {
			return err
		}
	} else {
		if err := terminals.Close(ctx, h.Scope(), kept); err != nil && CodeOf(err) != "ENOENT" {
			return err
		}
	}
	l.Refresh(ctx)
	return nil
}

// Refresh reads the machine's kept terminal list and updates Rows.
func (l *MachineListing) Refresh(ctx context.Context) {
	h := l.liveHost()
	if h == nil {
		return
	}
	terminals, err := l.keptTerminals(ctx)
	if err != nil || terminals == nil {
		return
	}
	listed, err := terminals.List(ctx, h.Scope())
	if err != nil {
		return
	}
	owners := make(map[base.SessionId]KeptOwnerRow)
	rows := make([]MachineTerminalRow, 0, len(listed))
	for _, entry := range listed {
		tag := TagOf(entry.Tag)
		if tag == nil {
			continue
		}
		rows = append(rows, l.buildRow(h, entry, *tag, owners))
	}
	if ctx.Err() == nil {
		l.rows.Set(rows)
	}
}

func (l *MachineListing) buildRow(
	h *TerminalHost,
	entry KeptTerminalInfo,
	tag KeptTag,
	owners map[base.SessionId]KeptOwnerRow,
) MachineTerminalRow {
	held := h.Held(tag.Terminal)
	var row *StoredTerminal
	if held != nil {
		r := held.Row()
		if r.Kept == entry.ID {
			row = &r
		}
	}
	owner := KeptOwnerRow{Kind: "lost"}
	if row != nil {
		if known, ok := owners[row.Session]; ok {
			owner = known
		} else {
			owner = l.sessionOwner(row.Session)
			owners[row.Session] = owner
		}
	}
	folder := tag.Folder
	num := tag.Number
	name := tag.Name
	if row != nil {
		f := row.Location.Folder
		folder = &f
		num = row.Number
		name = row.Name
	}
	started := entry.StartedAt
	if started < 0 {
		started = 0
	}
	started = base.EpochMs(math.Floor(float64(started)))
	return MachineTerminalRow{
		Kept:      entry.ID,
		Owner:     owner,
		Number:    &num,
		Name:      name,
		Folder:    folder,
		StartedAt: started,
		ExitCode:  entry.ExitCode,
	}
}

func (l *MachineListing) sessionOwner(session base.SessionId) KeptOwnerRow {
	name := ""
	live := false
	if l.world != nil {
		if seen := l.world.Answers(string(session), l.caller)[string(session)]; seen != nil {
			name = seen.Name
		}
		if srv := l.world.Answers(string(session), things.ServerCaller())[string(session)]; srv != nil {
			live = true
		}
	}
	return KeptOwnerRow{
		Kind:    "session",
		Session: session,
		Name:    name,
		Live:    live,
	}
}

func (l *MachineListing) keptTerminals(ctx context.Context) (KeptTerminals, error) {
	if l.reach == nil {
		return nil, nil
	}
	ep, err := l.reach.Reach(ctx, base.SessionId(l.workspace), l.machine)
	if err != nil || ep == nil {
		return nil, err
	}
	return ep.Terminals, nil
}

func (l *MachineListing) liveHost() *TerminalHost {
	if l.running == nil {
		return nil
	}
	val := l.running.Value()
	if val.Kind != "live" {
		return nil
	}
	return val.Host
}
