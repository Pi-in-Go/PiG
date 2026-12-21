package ssh

import "context"

// TargetsService serves SshTargets { workspace, machine }: admits ONLY a session's agent
// holding Work on machine in workspace and returns the prepared SSHTarget (never keys).
// Upstream: apps/p4/plugins/ssh/targets.ts (`serveTargets`, `admitWorking`).
type TargetsService struct {
	Access *Access
	Things ThingsAccess
}

// AdmitWorking verifies caller is an agent whose answer on machine in workspace is a
// `pi.ssh.host` with the `work` tick granted.
// Upstream: apps/p4/plugins/ssh/targets.ts:47-59 (`admitWorking`).
func (t *TargetsService) AdmitWorking(ctx context.Context, workspace WorkspaceID, machine SSHHostID, caller Caller) error {
	if caller.Kind != CallerAgent {
		msg := Message("notAgent")
		return forbiddenErr("ssh: not an agent working on this SSH host here", &msg)
	}
	if t.Things == nil {
		msg := Message("notAgent")
		return forbiddenErr("ssh: not an agent working on this SSH host here", &msg)
	}
	answers, err := t.Things.GivesTo(ctx, workspace, caller)
	if err != nil {
		return err
	}
	ans, ok := answers[string(machine)]
	if !ok || ans.Kind != HostKindName || !machineAvailableForAgent(ans) {
		msg := Message("notAgent")
		return forbiddenErr("ssh: not an agent working on this SSH host here", &msg)
	}
	return nil
}

// Target prepares machine via Access and returns its SSHTarget if caller is admitted.
// Upstream: apps/p4/plugins/ssh/targets.ts:26-34 (`serveTargets`).
func (t *TargetsService) Target(ctx context.Context, workspace WorkspaceID, machine SSHHostID, caller Caller) (SSHTarget, error) {
	if err := t.AdmitWorking(ctx, workspace, machine, caller); err != nil {
		return SSHTarget{}, err
	}
	return t.Access.Prepare(ctx, machine)
}

func machineAvailableForAgent(ans ThingAnswer) bool {
	return containsString(ans.Ticks, "work")
}
