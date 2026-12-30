package files

import (
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// HeldFiles is a reader's view of one machine. Only a live hold exposes Files.
type HeldFiles struct {
	Kind  string // loading, refused, ready
	Error error
	Files *host.Reference
}

// MachineFilesHold owns one reader's lease, not the shared reference itself.
type MachineFilesHold struct {
	taken    roamapi.Taken
	released atomic.Bool
}

// HoldMachineFiles takes Files through the page's held store, with Use judged
// in session. An empty machine means no choice yet and takes no lease.
func HoldMachineFiles(store *roamapi.HeldStore, session base.SessionId, machine base.ThingId) *MachineFilesHold {
	if machine == "" {
		return &MachineFilesHold{}
	}
	if session == "" || !isValidMachineSegment(string(machine)) {
		return &MachineFilesHold{taken: roamapi.Taken{Kind: roamapi.HeldOutcomeRefused, Error: data.Invalid(data.ReasonArgs, "files: invalid workspace or machine")}}
	}
	key, err := roamapi.ParamsKey(map[string]any{"workspace": string(session), "machine": string(machine)})
	if err != nil {
		return &MachineFilesHold{taken: roamapi.Taken{Kind: roamapi.HeldOutcomeRefused, Error: err}}
	}
	params := delta.JsonObjectOf("workspace", string(session), "machine", string(machine))
	return &MachineFilesHold{taken: store.Take(FilesContract, params, key, nil)}
}

// State can be watched to refresh Snapshot. There is nothing to watch before
// a machine is chosen, after a hold refusal, or after Release.
func (h *MachineFilesHold) State() chord.NativeWatchable[*host.RefState] {
	if h.released.Load() || h.taken.Kind != roamapi.HeldOutcomeHeld {
		return nil
	}
	return h.taken.Ref.State()
}

// Snapshot checks the current admission, including withdrawal after first use.
func (h *MachineFilesHold) Snapshot() HeldFiles {
	if h.taken.Kind == roamapi.HeldOutcomeRefused && !h.released.Load() {
		return HeldFiles{Kind: "refused", Error: h.taken.Error}
	}
	if source := h.State(); source != nil {
		return filesAtState(h.taken.Ref, source.Value())
	}
	return HeldFiles{Kind: "loading"}
}

func filesAtState(ref *host.Reference, state *host.RefState) HeldFiles {
	switch state.Kind {
	case host.RefStateLive:
		return HeldFiles{Kind: "ready", Files: ref}
	case host.RefStateEnded:
		return HeldFiles{Kind: "refused", Error: state.Error}
	case host.RefStateFailed:
		if state.Cause.Kind == data.FailureDenied || state.Cause.Kind == data.FailureBroken {
			return HeldFiles{Kind: "refused", Error: state.Cause.Error}
		}
	}
	return HeldFiles{Kind: "loading"}
}

// Release gives back both successful and refused leases when the part leaves.
func (h *MachineFilesHold) Release() {
	if !h.released.Swap(true) && h.taken.Give != nil {
		h.taken.Give()
	}
}
