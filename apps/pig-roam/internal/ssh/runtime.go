package ssh

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type keptMaster struct {
	master   *Master
	revision int
}

type refusedSignIn struct {
	revision int
	words    string
}

// HostRuntime manages the server's live SSH helpers: a private temporary directory,
// the AskpassBroker inside it, and one foreground ControlMaster per password host.
// Upstream: apps/p4/plugins/ssh/runtime.ts (`HostRuntime`).
type HostRuntime struct {
	Dir    string
	Broker *AskpassBroker

	pidsDir string

	mu      sync.Mutex
	masters map[SSHHostID]*keptMaster
	refused map[SSHHostID]refusedSignIn
}

// StartHostRuntime cleans up stale masters from `<dataDir>/ssh/masters`, creates a fresh
// private runtime folder derived from dataDir, and starts the AskpassBroker in it.
// Upstream: apps/p4/plugins/ssh/runtime.ts:43-52 (`HostRuntime.start`).
func StartHostRuntime(dataDir string, opts ...AskpassOptions) (*HostRuntime, error) {
	pidsDir := filepath.Join(dataDir, "ssh", "masters")
	if err := os.MkdirAll(pidsDir, 0o700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(pidsDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := StopStale(filepath.Join(pidsDir, entry.Name()), "ssh"); err != nil {
			return nil, err
		}
	}

	sum := sha256.Sum256([]byte(dataDir))
	dir := filepath.Join(os.TempDir(), "p4-sshr-"+hex.EncodeToString(sum[:])[:8])
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	// Single Mkdir (not MkdirAll): newly created private dir owned by this process.
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	broker, err := StartAskpassBroker(dir, opts...)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &HostRuntime{
		Dir:     dir,
		Broker:  broker,
		pidsDir: pidsDir,
		masters: make(map[SSHHostID]*keptMaster),
		refused: make(map[SSHHostID]refusedSignIn),
	}, nil
}

// Master returns the live ControlMaster for machine at revision, starting one if none runs.
// A sign-in refused by the host (`Permission denied`) is not retried at the same revision.
// Upstream: apps/p4/plugins/ssh/runtime.ts:60-104 (`master`).
func (r *HostRuntime) Master(
	ctx context.Context,
	machine SSHHostID,
	revision int,
	target PiEnvTarget,
	password func() ([]byte, error),
) (*Master, error) {
	if err := ValidateHostID(machine); err != nil {
		return nil, err
	}

	r.mu.Lock()
	if kept, ok := r.masters[machine]; ok && kept.revision == revision && kept.master.Alive() {
		r.mu.Unlock()
		return kept.master, nil
	}
	if ref, ok := r.refused[machine]; ok && ref.revision == revision {
		r.mu.Unlock()
		msg := Message("refusedBefore")
		return nil, invalidErr(fmt.Sprintf("ssh: %s's sign-in was refused before: %s", machine, ref.words), &msg)
	}
	r.mu.Unlock()

	if err := r.Drop(machine); err != nil {
		return nil, err
	}

	secret, err := password()
	if err != nil {
		return nil, err
	}
	grant := r.Broker.Grant(secret, PasswordAsks)
	zeroBytes(secret)
	defer grant.Revoke()

	pidFile := filepath.Join(r.pidsDir, string(machine))
	var randBuf [8]byte
	_, _ = rand.Read(randBuf[:])
	socket := filepath.Join(r.Dir, "m-"+hex.EncodeToString(randBuf[:]))

	master, err := StartMaster(ctx, target, socket, grant.Env, func(pid int) error {
		return os.WriteFile(pidFile, []byte(strconv.Itoa(pid)+"\n"), 0o600)
	})
	if err != nil {
		_ = os.Remove(pidFile)
		var me *MasterError
		if errors.As(err, &me) && strings.Contains(me.Error(), "Permission denied") {
			r.mu.Lock()
			r.refused[machine] = refusedSignIn{revision: revision, words: me.Error()}
			r.mu.Unlock()
		}
		return nil, err
	}

	entry := &keptMaster{master: master, revision: revision}
	r.mu.Lock()
	delete(r.refused, machine)
	r.masters[machine] = entry
	r.mu.Unlock()

	go func() {
		<-master.Exited()
		r.mu.Lock()
		if r.masters[machine] == entry {
			delete(r.masters, machine)
		}
		r.mu.Unlock()
		if storedPID, ok := ReadPID(pidFile); ok && storedPID == master.PID {
			_ = os.Remove(pidFile)
		}
	}()

	return master, nil
}

// Drop terminates machine's master connection if one is running.
// Upstream: apps/p4/plugins/ssh/runtime.ts:107-112 (`drop`).
func (r *HostRuntime) Drop(machine SSHHostID) error {
	r.mu.Lock()
	kept, ok := r.masters[machine]
	if ok {
		delete(r.masters, machine)
	}
	r.mu.Unlock()
	if !ok {
		return nil
	}
	return kept.master.Close()
}

// Close ends every master connection, closes the askpass broker, and removes the runtime folder.
// Upstream: apps/p4/plugins/ssh/runtime.ts:115-119 (`close`).
func (r *HostRuntime) Close() error {
	r.mu.Lock()
	machines := make([]SSHHostID, 0, len(r.masters))
	for m := range r.masters {
		machines = append(machines, m)
	}
	r.mu.Unlock()

	for _, m := range machines {
		_ = r.Drop(m)
	}
	err := r.Broker.Close()
	_ = os.RemoveAll(r.Dir)
	return err
}
