// Package base ports upstream apps/p4/src/ (non-web): principals, branded IDs,
// the 11 base Chord registries, SessionAccess, route admission, data directory
// privacy & config, atomic local sockets, supervisor daemon, apply records,
// plugin failure tracking, sign-in link tracking, and current worker fencing.
package base

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// API descriptor constants (apps/p4/src/app.ts:24).
const (
	APIName    = "@earendil-works/p4"
	APIVersion = "v1"
)

// Sign-in wire and storage constants (apps/p4/src/app.ts:92-129).
const (
	SignInStorage     = "p4.sign-in"
	HeadSignedOut     = "data-p4-signed-out"
	PageSignInStorage = "p4.page-sign-in"
	LinkProtocol      = "p4"
	TokenProtocol     = "p4.token."
	SignedInPath      = "/_p4/signed-in"
	SignOutPath       = "/_p4/sign-out"
)

// Branded ID types (apps/p4/src/api/v1/ids.ts:10-134).
type (
	WorkspaceId        string
	SessionId          string
	ThingId            string
	ThingOrWorkspaceId string
	PersonId           string
	GroupId            string
	PartyKey           string
	CallerKey          string
	SourceKey          string
	ItemKey            string
	ManagedByKey       string
	LinkKey            string
	SelectionRowKey    string
	KindName           string
	PluginName         string
	PluginPath         string
	EpochMs            int64
	FolderPath         string
	SignInId           string
	WorkspacePath      string
	ViewId             string
)

// ID constants (apps/p4/src/api/v1/ids.ts:107,127,134).
const (
	NoTime        EpochMs     = 0
	PiWorkspace   WorkspaceId = ""
	ViewIDPattern             = `^[a-z0-9]+(-[a-z0-9]+)*(\.[a-z0-9]+(-[a-z0-9]+)*)*$`
)

// The target machine may use a different OS from the host. Accept POSIX
// roots and Windows drive roots, but not UNC, device or drive-relative paths.
const machinePathPattern = `^(/([^/\\\x00][^\x00]*)?|[A-Za-z]:[\\/][^\x00]*)$`

var (
	viewIDRegex     = regexp.MustCompile(ViewIDPattern)
	folderPathRegex = regexp.MustCompile(machinePathPattern)

	// MachinePathSchema validates an absolute file or folder path on the wire.
	MachinePathSchema = contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(machinePathPattern))
)

// IsValidViewID reports whether s matches VIEW_ID_PATTERN and is 1..256 chars.
func IsValidViewID(s string) bool {
	return len(s) >= 1 && len(s) <= 256 && viewIDRegex.MatchString(s)
}

// IsValidFolderPath reports whether s is an absolute machine path of 1..4096 bytes.
func IsValidFolderPath(s string) bool {
	return len(s) >= 1 && len(s) <= 4096 && folderPathRegex.MatchString(s)
}

// EpochNow returns current time in milliseconds since the Unix epoch.
func EpochNow() EpochMs {
	return EpochMs(time.Now().UnixMilli())
}

// EpochOf converts a millisecond timestamp to EpochMs.
func EpochOf(ms int64) EpochMs {
	return EpochMs(ms)
}

// EpochPlus returns at + ms.
func EpochPlus(at EpochMs, ms int64) EpochMs {
	return EpochMs(int64(at) + ms)
}

// Base host kinds (apps/p4/src/api/v1/index.ts:649-652).
var (
	ServerHostKind  = mustHostKind("server")
	SessionHostKind = mustHostKind("session", contracts.Prop("session", contracts.Str()))
)

func mustHostKind(name string, props ...contracts.Property) *contracts.HostKind {
	k, err := contracts.NewHostKind(name, props...)
	if err != nil {
		panic(fmt.Sprintf("pig-roam base: define host kind %q: %v", name, err))
	}
	return k
}

// ServerAddress returns the singleton server host address.
func ServerAddress() contracts.Address {
	return ServerHostKind.Address(nil)
}

// SessionAddress returns the host address for a session worker.
func SessionAddress(session SessionId) contracts.Address {
	return SessionHostKind.Address(delta.JsonObjectOf("session", string(session)))
}

// P4Principal represents who a caller is in p4 (apps/p4/src/app.ts:14).
// Identity-only: person (with optional signIn), worker (for a session), or server.
type P4Principal struct {
	Kind    string    `json:"kind"`
	Person  PersonId  `json:"person,omitempty"`
	Name    string    `json:"name,omitempty"`
	SignIn  SignInId  `json:"signIn,omitempty"`
	Session SessionId `json:"session,omitempty"`
}

// ServerPrincipalValue is the server's Chord data.Principal ({kind:"server"}).
var ServerPrincipalValue data.Principal = delta.JsonObjectOf("kind", "server")

// ServerPrincipal returns the server's P4Principal.
func ServerPrincipal() P4Principal {
	return P4Principal{Kind: "server"}
}

// WorkerPrincipal constructs a session worker's Chord data.Principal ({kind:"worker", session}).
// Matches apps/p4/src/app.ts:66.
func WorkerPrincipal(session SessionId) data.Principal {
	return delta.JsonObjectOf("kind", "worker", "session", string(session))
}

// PersonPrincipal constructs a person's Chord data.Principal ({kind:"person", person, name[, signIn]}).
func PersonPrincipal(person PersonId, name string, signIn SignInId) data.Principal {
	if signIn != "" {
		return delta.JsonObjectOf("kind", "person", "person", string(person), "name", name, "signIn", string(signIn))
	}
	return delta.JsonObjectOf("kind", "person", "person", string(person), "name", name)
}

// ParsePrincipal decodes a Chord data.Principal into a P4Principal.
func ParsePrincipal(p data.Principal) (P4Principal, bool) {
	if p == nil {
		return P4Principal{}, false
	}
	kind, _ := p.Value("kind").(string)
	switch kind {
	case "server":
		return P4Principal{Kind: "server"}, true
	case "worker":
		sess, ok := p.Value("session").(string)
		if !ok {
			return P4Principal{}, false
		}
		return P4Principal{Kind: "worker", Session: SessionId(sess)}, true
	case "person":
		person, ok := p.Value("person").(string)
		if !ok {
			return P4Principal{}, false
		}
		name, _ := p.Value("name").(string)
		signIn, _ := p.Value("signIn").(string)
		return P4Principal{
			Kind:   "person",
			Person: PersonId(person),
			Name:   name,
			SignIn: SignInId(signIn),
		}, true
	default:
		return P4Principal{}, false
	}
}

// CallerKeyOf returns the canonical CallerKey for a principal:
// "server", "person:<id>", or "worker:<session>" (apps/p4/src/app.ts:76).
// Unifies a person across sign-ins.
func CallerKeyOf(p data.Principal) CallerKey {
	parsed, ok := ParsePrincipal(p)
	if !ok {
		return ""
	}
	switch parsed.Kind {
	case "server":
		return "server"
	case "person":
		return CallerKey("person:" + string(parsed.Person))
	case "worker":
		return CallerKey("worker:" + string(parsed.Session))
	default:
		return ""
	}
}

// PrincipalKeyFunc is the Chord HostOptions.PrincipalKey function for p4 hosts
// (apps/p4/src/server.ts:199).
var PrincipalKeyFunc = data.NewPrincipalKeyFunction(func(p data.Principal) string {
	if k := CallerKeyOf(p); k != "" {
		return string(k)
	}
	return ""
})

// NewToken generates a fresh random base64url token of n bytes (default 32 when n <= 0).
// Matches apps/p4/src/api/v1/server.ts:428.
func NewToken(n int) (string, error) {
	if n <= 0 {
		n = 32
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the SHA-256 hex digest of token (apps/p4/src/api/v1/server.ts:433).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// MatchesHash compares token against a SHA-256 hex hash in constant time
// (apps/p4/src/api/v1/server.ts:438).
func MatchesHash(token, hash string) bool {
	given, err1 := hex.DecodeString(HashToken(token))
	kept, err2 := hex.DecodeString(strings.TrimSpace(hash))
	if err1 != nil || err2 != nil || len(given) != len(kept) {
		return false
	}
	return subtle.ConstantTimeCompare(given, kept) == 1
}

// PluginNamespace validates a plugin namespace name (kebab-case dot-separated,
// refuses bare "p4") and produces "<plugin>.<short>" IDs (apps/p4/src/api/v1/plugin.ts:168).
type PluginNamespace struct {
	Name PluginName
}

var (
	pluginNameRegex = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*(\.[a-z0-9]+(-[a-z0-9]+)*)*$`)
	shortNameRegex  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// NewPluginNamespace creates a validated PluginNamespace, refusing "p4" and invalid names.
func NewPluginNamespace(name string) (PluginNamespace, error) {
	if name == "p4" {
		return PluginNamespace{}, fmt.Errorf("plugin name %q is reserved for the pig-roam base", name)
	}
	if !pluginNameRegex.MatchString(name) {
		return PluginNamespace{}, fmt.Errorf("invalid plugin name %q: expected dot-separated kebab-case", name)
	}
	return PluginNamespace{Name: PluginName(name)}, nil
}

// ID returns "<plugin>.<short>" after validating short has no dots.
func (p PluginNamespace) ID(short string) (string, error) {
	if !shortNameRegex.MatchString(short) {
		return "", fmt.Errorf("invalid short name %q for plugin %q", short, p.Name)
	}
	return string(p.Name) + "." + short, nil
}
