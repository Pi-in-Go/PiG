package ssh

import "context"

// MachineLifecycle hooks connect SSH host mutations to the environments keeper.
// Upstream: `machineGone`, `machineStatus`, `reconnectMachine` in apps/p4/plugins/ssh/ssh-host.ts.
type MachineLifecycle interface {
	MachineStatus(ctx context.Context, machine SSHHostID) (string, error)
	ReconnectMachine(ctx context.Context, machine SSHHostID) error
	MachineGone(ctx context.Context, machine SSHHostID) error
}

// HostState is the read-only view of an SSH host exposed to Edit holders (never secrets or tokens).
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:27-35.
type HostState struct {
	Status  string     `json:"status"`
	Address SSHAddress `json:"address"`
	SignIn  SignInView `json:"signIn"`
	HostKey []KeyFacts `json:"hostKey"`
	Problem *Problem   `json:"problem"`
}

// ViewOf converts a StoredSignIn into a SignInView safe to expose to Edit holders:
// never reveals a secret or a vault token.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:62-73 (`viewOf`).
func ViewOf(signIn StoredSignIn) SignInView {
	switch signIn.Kind {
	case SignInPassword:
		return SignInView{Kind: SignInPassword}
	case SignInManaged:
		fp := FingerprintOf(signIn.PublicKey)
		return SignInView{
			Kind:        SignInManaged,
			PublicKey:   signIn.PublicKey,
			Type:        fp.Type,
			Fingerprint: fp.Fingerprint,
		}
	case SignInPasted:
		fp := FingerprintOf(signIn.PublicKey)
		return SignInView{
			Kind:        SignInPasted,
			Type:        fp.Type,
			Fingerprint: fp.Fingerprint,
			Passphrase:  signIn.Passphrase != "",
		}
	case SignInSystem:
		return SignInView{
			Kind:         SignInSystem,
			IdentityFile: signIn.IdentityFile,
		}
	default:
		return SignInView{Kind: signIn.Kind}
	}
}

// HostService implements the `pi.ssh.host` thing methods and lifecycle hooks over Store & Access.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts (`serveSshHost`).
type HostService struct {
	Store     Store
	Access    *Access
	Lifecycle MachineLifecycle
}

// State returns the Edit-holder view of machine (address, sign-in view, host key fingerprints,
// last problem, and keeper status).
func (h *HostService) State(ctx context.Context, machine SSHHostID) (HostState, error) {
	stored, err := h.Store.At(ctx, machine)
	if err != nil {
		return HostState{}, err
	}
	hostKeyFacts := make([]KeyFacts, len(stored.HostKeys))
	for i, k := range stored.HostKeys {
		hostKeyFacts[i] = FingerprintOf(k)
	}
	status := "unavailable"
	if h.Lifecycle != nil {
		if st, err := h.Lifecycle.MachineStatus(ctx, machine); err == nil && st != "" {
			status = st
		}
	}
	return HostState{
		Status:  status,
		Address: stored.Address,
		SignIn:  ViewOf(stored.SignIn),
		HostKey: hostKeyFacts,
		Problem: h.Access.GetProblem(machine),
	}, nil
}

// Making runs the thing creation hook before commit.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:48-53 (`making`).
func (h *HostService) Making(ctx context.Context, machine SSHHostID, input SSHHostInput, by Caller) error {
	var person *PersonID
	if by.Kind == CallerPerson {
		p := by.Person
		person = &p
	}
	return h.Access.Create(ctx, machine, input.Address, input.HostKeys, input.SignIn, person)
}

// SetAddress changes machine's address/hostKeys (and optionally signIn) and triggers reconnect.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:34-40 (`setAddress`).
func (h *HostService) SetAddress(
	ctx context.Context,
	machine SSHHostID,
	address SSHAddress,
	hostKeys []string,
	signIn *SignInChoice,
	caller Caller,
) error {
	var person *PersonID
	if caller.Kind == CallerPerson {
		p := caller.Person
		person = &p
	}
	if err := h.Access.Change(ctx, machine, address, hostKeys, signIn, person); err != nil {
		return err
	}
	if h.Lifecycle != nil {
		return h.Lifecycle.ReconnectMachine(ctx, machine)
	}
	return nil
}

// SetSignIn changes machine's sign-in and triggers reconnect.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:41-45 (`setSignIn`).
func (h *HostService) SetSignIn(ctx context.Context, machine SSHHostID, signIn SignInChoice, caller Caller) error {
	var person *PersonID
	if caller.Kind == CallerPerson {
		p := caller.Person
		person = &p
	}
	if err := h.Access.ChangeSignIn(ctx, machine, signIn, person); err != nil {
		return err
	}
	if h.Lifecycle != nil {
		return h.Lifecycle.ReconnectMachine(ctx, machine)
	}
	return nil
}

// Deleted drops machine's keeper connection and forgets all server state for machine.
// Upstream: apps/p4/plugins/ssh/ssh-host.ts:54-57 (`deleted`).
func (h *HostService) Deleted(ctx context.Context, machine SSHHostID) error {
	if h.Lifecycle != nil {
		if err := h.Lifecycle.MachineGone(ctx, machine); err != nil {
			return err
		}
	}
	return h.Access.Forget(ctx, machine)
}
