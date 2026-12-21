package ssh

import (
	"fmt"
	"regexp"
	"strings"
)

// SSHHostID is the opaque identifier of an SSH host thing.
// Upstream: apps/p4/plugins/ssh/contract.ts (`SshHostId`).
type SSHHostID string

// PersonID identifies a human caller.
type PersonID string

// WorkspaceID identifies a workspace.
type WorkspaceID string

// SecretHandle is a one-time handle for a staged secret (never the secret itself).
// Upstream: apps/p4/plugins/ssh/contract.ts (`SecretHandle`).
type SecretHandle string

// SignInKind names how Pi signs in to an SSH host.
type SignInKind string

const (
	SignInPassword SignInKind = "password"
	SignInManaged  SignInKind = "managed"
	SignInPasted   SignInKind = "pasted"
	SignInSystem   SignInKind = "system"
)

// Validation limits and regexes matching upstream contract.ts plus strict argv/path safety.
const (
	MaxHostNameLen     = 255
	MaxUserLen         = 255
	MinPort            = 1
	MaxPort            = 65535
	MaxIdentityFileLen = 4096
	MaxHostKeyLen      = 16384
	MaxHostKeys        = 16
	MaxSecretHandleLen = 100
	MaxPasswordLen     = 1024
	MaxPastedKeyLen    = 32768
	MaxPassphraseLen   = 1024
)

var (
	// sshWordPattern matches a single word ssh accepts: no leading `-`, no whitespace or control characters.
	// Upstream: apps/p4/plugins/ssh/contract.ts:35 (`SSH_WORD`).
	sshWordPattern = regexp.MustCompile(`^[^\s\x00-\x1f\x7f-][^\s\x00-\x1f\x7f]*$`)

	// sshHostKeyPattern matches `<type> <base64>` as stored in known_hosts after the host alias.
	// Upstream: apps/p4/plugins/ssh/contract.ts:52 (`SshHostKey`).
	sshHostKeyPattern = regexp.MustCompile(`^(ssh-[a-z0-9-]+|ecdsa-sha2-[a-z0-9-]+|sk-[a-z0-9@.-]+) [A-Za-z0-9+/]+={0,2}$`)

	// sshHostIDPattern restricts machine IDs to safe single path components (no path traversal, no leading `-`).
	sshHostIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

	// dangerousOptionPattern catches SSH config/option injection keywords if smuggled into values.
	dangerousOptionPattern = regexp.MustCompile(`(?i)\b(proxycommand|localcommand|permitlocalcommand|knownhostscommand|remotecommand|match|include)\b`)
)

// SSHAddress is where an SSH host is: its host, optional port (22 when 0), optional user.
// Upstream: apps/p4/plugins/ssh/contract.ts (`SshAddress`).
type SSHAddress struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
	User string `json:"user,omitempty"`
}

// Equal reports whether two addresses are identical.
func (a SSHAddress) Equal(b SSHAddress) bool {
	return a.Host == b.Host && a.Port == b.Port && a.User == b.User
}

// SignInChoice chooses how a host is signed in to on create, setAddress, or setSignIn.
// Upstream: apps/p4/plugins/ssh/contract.ts (`SignInChoice`).
type SignInChoice struct {
	Kind         SignInKind   `json:"kind"`
	Handle       SecretHandle `json:"handle,omitempty"`
	IdentityFile string       `json:"identityFile,omitempty"`
}

// KeyFacts is a public key's type and SHA-256 fingerprint.
// Upstream: apps/p4/plugins/ssh/contract.ts (`KeyFacts`).
type KeyFacts struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// SignInView is how Edit holders see a host's sign-in: never a secret, never a token.
// Upstream: apps/p4/plugins/ssh/contract.ts (`SignInView`).
type SignInView struct {
	Kind         SignInKind `json:"kind"`
	PublicKey    string     `json:"publicKey,omitempty"`
	Type         string     `json:"type,omitempty"`
	Fingerprint  string     `json:"fingerprint,omitempty"`
	Passphrase   bool       `json:"passphrase,omitempty"`
	IdentityFile string     `json:"identityFile,omitempty"`
}

// SSHHostInput is what creating a new SSH host hands over.
// Upstream: apps/p4/plugins/ssh/contract.ts (`SshHostInput`).
type SSHHostInput struct {
	Address  SSHAddress   `json:"address"`
	HostKeys []string     `json:"hostKeys"`
	SignIn   SignInChoice `json:"signIn"`
}

// ValidateHostID validates an SSHHostID for safe use as a key and single filename component.
func ValidateHostID(id SSHHostID) error {
	s := string(id)
	if s == "" || !sshHostIDPattern.MatchString(s) || strings.Contains(s, "..") || strings.ContainsAny(s, `/\`) {
		return invalidErr(fmt.Sprintf("ssh: invalid host id %q", s), nil)
	}
	return nil
}

// ValidateHostName validates an SSH host name, IP address, or config alias.
// Rejects empty strings, leading `-`, whitespace, control chars, quotes, and option-injection patterns.
func ValidateHostName(host string) error {
	if len(host) < 1 || len(host) > MaxHostNameLen || !sshWordPattern.MatchString(host) {
		return invalidErr(fmt.Sprintf("ssh: invalid host %q", host), nil)
	}
	if strings.ContainsAny(host, `"'`+"`"+`;|&$<>()`) {
		return invalidErr(fmt.Sprintf("ssh: invalid host %q", host), nil)
	}
	if dangerousOptionPattern.MatchString(host) && strings.Contains(host, "=") {
		return invalidErr(fmt.Sprintf("ssh: invalid host %q", host), nil)
	}
	return nil
}

// ValidateUser validates an optional SSH user name (empty is allowed and means ssh's default).
func ValidateUser(user string) error {
	if user == "" {
		return nil
	}
	if len(user) > MaxUserLen || !sshWordPattern.MatchString(user) {
		return invalidErr(fmt.Sprintf("ssh: invalid user %q", user), nil)
	}
	if strings.ContainsAny(user, `"'`+"`"+`;|&$<>()=`) {
		return invalidErr(fmt.Sprintf("ssh: invalid user %q", user), nil)
	}
	return nil
}

// ValidatePort validates an optional SSH port (0 means ssh's default 22).
func ValidatePort(port int) error {
	if port == 0 {
		return nil
	}
	if port < MinPort || port > MaxPort {
		return invalidErr(fmt.Sprintf("ssh: invalid port %d", port), nil)
	}
	return nil
}

// ValidateIdentityFile validates an optional private key file path for system sign-in.
// Rejects leading `-`, quotes, control characters, NUL bytes, and dangerous option injection.
func ValidateIdentityFile(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > MaxIdentityFileLen {
		return invalidErr("ssh: identity file path too long", nil)
	}
	if strings.HasPrefix(path, "-") {
		return invalidErr(fmt.Sprintf("ssh: invalid identity file %q", path), nil)
	}
	for i := 0; i < len(path); i++ {
		b := path[i]
		if b == '"' || b < 0x20 || b == 0x7f {
			return invalidErr(fmt.Sprintf("ssh: invalid identity file %q", path), nil)
		}
	}
	if dangerousOptionPattern.MatchString(path) && strings.Contains(path, "=") {
		return invalidErr(fmt.Sprintf("ssh: invalid identity file %q", path), nil)
	}
	return nil
}

// ValidateHostKey validates a single `<type> <base64>` host key line.
func ValidateHostKey(key string) error {
	if len(key) == 0 || len(key) > MaxHostKeyLen || !sshHostKeyPattern.MatchString(key) {
		return invalidErr(fmt.Sprintf("ssh: invalid host key %q", key), nil)
	}
	return nil
}

// ValidateHostKeys validates a slice of trusted host keys and enforces at most one key per type.
func ValidateHostKeys(keys []string) error {
	if len(keys) > MaxHostKeys {
		return invalidErr(fmt.Sprintf("ssh: too many host keys (%d)", len(keys)), nil)
	}
	for _, k := range keys {
		if err := ValidateHostKey(k); err != nil {
			return err
		}
	}
	return OneKeyPerType(keys)
}

// OneKeyPerType refuses trusted keys with two keys of the same type.
// Upstream: apps/p4/plugins/ssh/access.ts:523 (`oneKeyPerType`).
func OneKeyPerType(hostKeys []string) error {
	types := make(map[string]struct{}, len(hostKeys))
	for _, key := range hostKeys {
		keyType, _, _ := strings.Cut(key, " ")
		if _, dup := types[keyType]; dup {
			msg := Message("duplicateKeyType")
			return invalidErr("ssh: two trusted host keys of one type", &msg)
		}
		types[keyType] = struct{}{}
	}
	return nil
}

// ValidateAddress validates all fields of an SSHAddress.
func ValidateAddress(addr SSHAddress) error {
	if err := ValidateHostName(addr.Host); err != nil {
		return err
	}
	if err := ValidatePort(addr.Port); err != nil {
		return err
	}
	return ValidateUser(addr.User)
}

// ValidateSecretHandle validates a SecretHandle.
func ValidateSecretHandle(handle SecretHandle) error {
	s := string(handle)
	if len(s) < 1 || len(s) > MaxSecretHandleLen {
		return invalidErr("ssh: invalid secret handle", nil)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return invalidErr("ssh: invalid secret handle", nil)
		}
	}
	return nil
}

// ValidateSignInChoice validates a SignInChoice.
func ValidateSignInChoice(choice SignInChoice) error {
	switch choice.Kind {
	case SignInPassword, SignInManaged, SignInPasted:
		return ValidateSecretHandle(choice.Handle)
	case SignInSystem:
		return ValidateIdentityFile(choice.IdentityFile)
	default:
		return invalidErr(fmt.Sprintf("ssh: unknown sign-in kind %q", choice.Kind), nil)
	}
}

// ValidateHostInput validates an SSHHostInput.
func ValidateHostInput(input SSHHostInput) error {
	if err := ValidateAddress(input.Address); err != nil {
		return err
	}
	if err := ValidateHostKeys(input.HostKeys); err != nil {
		return err
	}
	return ValidateSignInChoice(input.SignIn)
}

// ValidateSSHConfigValue checks that a value interpolated into a generated SSH config
// file contains no newlines, control characters, or dangerous directive injections.
func ValidateSSHConfigValue(name, value string) error {
	if value == "" {
		return invalidErr(fmt.Sprintf("ssh: empty %s", name), nil)
	}
	if strings.HasPrefix(value, "-") {
		return invalidErr(fmt.Sprintf("ssh: invalid %s %q", name, value), nil)
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b <= 0x20 || b == 0x7f || b == '"' || b == '\'' {
			return invalidErr(fmt.Sprintf("ssh: invalid %s %q", name, value), nil)
		}
	}
	return nil
}
