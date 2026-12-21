package ssh

import (
	"context"
	"sync"
)

// ThingAnswer is the authorization answer from the things layer for one thing in a workspace.
// Upstream: @earendil-works/p4/v1/server (`givesTo` / `Things.answerOf`).
type ThingAnswer struct {
	Kind  string
	Makes []string
	Ticks []string
}

// WorkspaceAnswers maps thing IDs (including the workspace ID itself) to their ThingAnswer.
type WorkspaceAnswers map[string]ThingAnswer

// ThingsAccess queries authorization answers from the things layer.
type ThingsAccess interface {
	GivesTo(ctx context.Context, workspace WorkspaceID, caller Caller) (WorkspaceAnswers, error)
	AnswerOf(ctx context.Context, workspace WorkspaceID, thing string, caller Caller) (ThingAnswer, bool, error)
}

// DraftService serves SshDraft { workspace }: staging secrets and running Test connection
// for human callers who may make SSH hosts in workspace or hold Edit on an SSH host there.
// Tests invoked on one draft start strictly in arrival order.
// Upstream: apps/p4/plugins/ssh/draft.ts (`serveDraft`, `admitDrafter`, `checkTest`).
type DraftService struct {
	Access *Access
	Things ThingsAccess

	mu     sync.Mutex
	queues map[draftKey]*sync.Mutex
}

type draftKey struct {
	workspace WorkspaceID
	person    PersonID
}

// NewDraftService creates a DraftService backed by access and things.
func NewDraftService(access *Access, things ThingsAccess) *DraftService {
	return &DraftService{
		Access: access,
		Things: things,
		queues: make(map[draftKey]*sync.Mutex),
	}
}

func (d *DraftService) draftLock(workspace WorkspaceID, person PersonID) func() {
	key := draftKey{workspace: workspace, person: person}
	d.mu.Lock()
	m, ok := d.queues[key]
	if !ok {
		m = &sync.Mutex{}
		d.queues[key] = m
	}
	d.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// AdmitDrafter checks whether caller is a person who may make SSH hosts in workspace or
// holds Edit on at least one SSH host there (never a guest or an agent).
// Upstream: apps/p4/plugins/ssh/draft.ts:89-107 (`admitDrafter`).
func (d *DraftService) AdmitDrafter(ctx context.Context, workspace WorkspaceID, caller Caller) error {
	if caller.Kind != CallerPerson {
		msg := Message("noMake")
		return forbiddenErr("ssh: may not draft SSH hosts here", &msg)
	}
	if d.Things == nil {
		msg := Message("noMake")
		return forbiddenErr("ssh: may not draft SSH hosts here", &msg)
	}
	answers, err := d.Things.GivesTo(ctx, workspace, caller)
	if err != nil {
		return err
	}
	if wsAns, ok := answers[string(workspace)]; ok && containsString(wsAns.Makes, HostKindName) {
		return nil
	}
	for _, ans := range answers {
		if ans.Kind == HostKindName && containsString(ans.Ticks, "edit") {
			return nil
		}
	}
	msg := Message("noMake")
	return forbiddenErr("ssh: may not draft SSH hosts here", &msg)
}

// CheckTest verifies that caller may run Test connection for args in workspace:
//   - when args.Machine == "" (creating a new host): caller must have Make for pi.ssh.host on workspace;
//   - when args.Machine != "" (editing an existing host): caller must hold Edit on args.Machine.
//
// Upstream: apps/p4/plugins/ssh/draft.ts:62-81 (`checkTest`).
func (d *DraftService) CheckTest(ctx context.Context, workspace WorkspaceID, args TestArgs, caller Caller) error {
	if caller.Kind != CallerPerson || d.Things == nil {
		msg := Message("noMake")
		return forbiddenErr("ssh: may not make SSH hosts here", &msg)
	}
	if args.Machine == "" {
		here, ok, err := d.Things.AnswerOf(ctx, workspace, string(workspace), caller)
		if err != nil {
			return err
		}
		if !ok || !containsString(here.Makes, HostKindName) {
			msg := Message("noMake")
			return forbiddenErr("ssh: may not make SSH hosts here", &msg)
		}
		return nil
	}
	ans, ok, err := d.Things.AnswerOf(ctx, workspace, string(args.Machine), caller)
	if err != nil {
		return err
	}
	if !ok || ans.Kind != HostKindName || !containsString(ans.Ticks, "edit") {
		msg := Message("noEdit")
		return forbiddenErr("ssh: may not change this SSH host", &msg)
	}
	return nil
}

// Run returns the caller's latest TestRun (admitted drafters only).
func (d *DraftService) Run(ctx context.Context, workspace WorkspaceID, caller Caller) (*TestRun, error) {
	if err := d.AdmitDrafter(ctx, workspace, caller); err != nil {
		return nil, err
	}
	return d.Access.GetRun(caller.Person), nil
}

// StagePassword stages a password for an admitted drafter.
func (d *DraftService) StagePassword(ctx context.Context, workspace WorkspaceID, caller Caller, password string) (SecretHandle, error) {
	if err := d.AdmitDrafter(ctx, workspace, caller); err != nil {
		return "", err
	}
	return d.Access.StagePassword(caller.Person, password)
}

// StageKey stages a pasted private key for an admitted drafter.
func (d *DraftService) StageKey(ctx context.Context, workspace WorkspaceID, caller Caller, pasted PastedKey) (StagedKey, error) {
	if err := d.AdmitDrafter(ctx, workspace, caller); err != nil {
		return StagedKey{}, err
	}
	return d.Access.StageKey(ctx, caller.Person, pasted)
}

// StageManagedKey generates and stages Pi's ed25519 key for an admitted drafter.
func (d *DraftService) StageManagedKey(ctx context.Context, workspace WorkspaceID, caller Caller) (StagedKey, error) {
	if err := d.AdmitDrafter(ctx, workspace, caller); err != nil {
		return StagedKey{}, err
	}
	return d.Access.StageManagedKey(caller.Person)
}

// Test starts Test connection for caller in workspace, serialized per (workspace, person)
// so concurrent test calls start strictly in arrival order.
// Upstream: apps/p4/plugins/ssh/draft.ts:47-54 (`test`).
func (d *DraftService) Test(ctx context.Context, workspace WorkspaceID, caller Caller, args TestArgs) (string, error) {
	if err := d.AdmitDrafter(ctx, workspace, caller); err != nil {
		return "", err
	}
	unlock := d.draftLock(workspace, caller.Person)
	defer unlock()

	if err := d.CheckTest(ctx, workspace, args, caller); err != nil {
		return "", err
	}
	return d.Access.Test(ctx, caller.Person, args)
}
