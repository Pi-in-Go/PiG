package ssh

// TestStepName names one step of Test connection.
// Upstream: apps/p4/plugins/ssh/own.ts (`TestStepName`).
type TestStepName string

const (
	StepReach   TestStepName = "reach"
	StepHostKey TestStepName = "hostKey"
	StepSignIn  TestStepName = "signIn"
	StepPi      TestStepName = "pi"
)

// TestStepStatus is the state of a single Test connection step.
type TestStepStatus string

const (
	StepWaiting   TestStepStatus = "waiting"
	StepRunning   TestStepStatus = "running"
	StepPassed    TestStepStatus = "passed"
	StepFailed    TestStepStatus = "failed"
	StepAttention TestStepStatus = "attention"
	StepSkipped   TestStepStatus = "skipped"
)

// TestRunStatus is the overall state of a Test connection run.
type TestRunStatus string

const (
	RunRunning   TestRunStatus = "running"
	RunPassed    TestRunStatus = "passed"
	RunFailed    TestRunStatus = "failed"
	RunAttention TestRunStatus = "attention"
)

// TestFact is a labeled value reported by a Test connection step.
type TestFact struct {
	Label MessageData `json:"label"`
	Value string      `json:"value"`
}

// TestStep is one step of Test connection.
// Upstream: apps/p4/plugins/ssh/own.ts (`TestStep`).
type TestStep struct {
	Step    TestStepName   `json:"step"`
	Status  TestStepStatus `json:"status"`
	Message *MessageData   `json:"message"`
	Details string         `json:"details"`
	Facts   []TestFact     `json:"facts"`
}

// PresentedKey is a host key presented by the remote server with its type and fingerprint.
// Upstream: apps/p4/plugins/ssh/own.ts (`PresentedKey`).
type PresentedKey struct {
	Key         string `json:"key"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// HostKeyMatch classifies how presented host keys compare to trusted and known keys.
type HostKeyMatch string

const (
	HostKeyTrusted HostKeyMatch = "trusted"
	HostKeyKnown   HostKeyMatch = "known"
	HostKeyNew     HostKeyMatch = "new"
	HostKeyChanged HostKeyMatch = "changed"
)

// HostKeyFinding is what the host-key step found.
// Upstream: apps/p4/plugins/ssh/own.ts (`HostKeyFinding`).
type HostKeyFinding struct {
	Match     HostKeyMatch   `json:"match"`
	Presented []PresentedKey `json:"presented"`
	Trusted   []KeyFacts     `json:"trusted"`
}

// TestRun is the state of one Test connection run.
// Upstream: apps/p4/plugins/ssh/own.ts (`TestRun`).
type TestRun struct {
	Run     string          `json:"run"`
	Status  TestRunStatus   `json:"status"`
	Steps   []TestStep      `json:"steps"`
	HostKey *HostKeyFinding `json:"hostKey"`
}

// Clone returns a deep copy of TestRun safe to share across goroutines.
func (r TestRun) Clone() TestRun {
	out := TestRun{
		Run:    r.Run,
		Status: r.Status,
		Steps:  make([]TestStep, len(r.Steps)),
	}
	for i, s := range r.Steps {
		sc := TestStep{
			Step:    s.Step,
			Status:  s.Status,
			Details: s.Details,
			Facts:   append([]TestFact(nil), s.Facts...),
		}
		if s.Message != nil {
			mc := *s.Message
			if len(s.Message.Args) > 0 {
				mc.Args = append([]string(nil), s.Message.Args...)
			}
			sc.Message = &mc
		}
		out.Steps[i] = sc
	}
	if r.HostKey != nil {
		hk := &HostKeyFinding{
			Match:     r.HostKey.Match,
			Presented: append([]PresentedKey(nil), r.HostKey.Presented...),
			Trusted:   append([]KeyFacts(nil), r.HostKey.Trusted...),
		}
		out.HostKey = hk
	}
	return out
}

// TestSignInChoice selects how TestArgs signs in: either a SignInChoice or "saved".
type TestSignInChoice struct {
	Kind         string       `json:"kind"` // "password" | "managed" | "pasted" | "system" | "saved"
	Handle       SecretHandle `json:"handle,omitempty"`
	IdentityFile string       `json:"identityFile,omitempty"`
}

// InstallKeyRequest requests installing Pi's staged public key using a staged password.
type InstallKeyRequest struct {
	Key      SecretHandle `json:"key"`
	Password SecretHandle `json:"password"`
}

// TestArgs describes what Test connection checks.
// Upstream: apps/p4/plugins/ssh/own.ts (`TestArgs`).
type TestArgs struct {
	Machine  SSHHostID          `json:"machine,omitempty"`
	Address  SSHAddress         `json:"address"`
	HostKeys []string           `json:"hostKeys"`
	SignIn   *TestSignInChoice  `json:"signIn,omitempty"`
	Install  *InstallKeyRequest `json:"install,omitempty"`
}

// PastedKey is a pasted private key (OpenSSH or PEM) and optional passphrase.
// Upstream: apps/p4/plugins/ssh/own.ts (`PastedKey`).
type PastedKey struct {
	Key        string `json:"key"`
	Passphrase string `json:"passphrase,omitempty"`
}

// StagedKey is the public metadata returned after staging a key.
// Upstream: apps/p4/plugins/ssh/own.ts (`StagedKey`).
type StagedKey struct {
	Handle      SecretHandle `json:"handle"`
	PublicKey   string       `json:"publicKey"`
	Type        string       `json:"type"`
	Fingerprint string       `json:"fingerprint"`
}

// ConfigHost is a literal Host alias from ~/.ssh/config with resolved port and user.
// Upstream: apps/p4/plugins/ssh/own.ts (`ConfigHost`).
type ConfigHost struct {
	Alias string `json:"alias"`
	Port  int    `json:"port,omitempty"`
	User  string `json:"user,omitempty"`
}

// SSHTarget is what a connection to an SSH host needs on the server's machine.
// Upstream: apps/p4/plugins/ssh/own.ts (`SshTarget`).
type SSHTarget struct {
	Host           string `json:"host"`
	User           string `json:"user,omitempty"`
	Port           int    `json:"port,omitempty"`
	IdentityFile   string `json:"identityFile,omitempty"`
	IdentityAgent  string `json:"identityAgent,omitempty"`
	ConfigFile     string `json:"configFile,omitempty"`
	ControlPath    string `json:"controlPath,omitempty"`
	KnownHostsFile string `json:"knownHostsFile"`
	HostKeyAlias   string `json:"hostKeyAlias"`
	Revision       int    `json:"revision"`
}

// PiEnvTarget strips Revision to yield the underlying pi-env target.
func (t SSHTarget) PiEnvTarget() PiEnvTarget {
	return PiEnvTarget{
		Host:           t.Host,
		User:           t.User,
		Port:           t.Port,
		IdentityFile:   t.IdentityFile,
		IdentityAgent:  t.IdentityAgent,
		ConfigFile:     t.ConfigFile,
		ControlPath:    t.ControlPath,
		KnownHostsFile: t.KnownHostsFile,
		HostKeyAlias:   t.HostKeyAlias,
	}
}
