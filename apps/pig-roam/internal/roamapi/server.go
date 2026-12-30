package roamapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

// Server API v1 contracts, registries, and token helpers
// (apps/p4/src/api/v1/server.ts).

// MachineInfo identifies the OS user and hostname the server runs on.
type MachineInfo = base.MachineInfo

// WorkerLaunchConfig describes how a session's worker process starts.
type WorkerLaunchConfig = base.WorkerLaunchConfig

// DiscoveryRows is the last discovery snapshot as ControlPlugins shows it.
type DiscoveryRows struct {
	Plugins  []PluginRow  `json:"plugins"`
	Problems []ProblemRow `json:"problems"`
}

// WorkerIncarnation is the server's monotonic number when a worker starts.
type WorkerIncarnation = int64

// WorkerPluginsReport is what a runner reports of one session's worker.
type WorkerPluginsReport struct {
	Kind        string               `json:"kind"` // "ready" | "reloaded" | "runs" | "exited"
	Incarnation WorkerIncarnation    `json:"incarnation"`
	Failed      []host.PluginFailure `json:"failed,omitempty"`
}

// PluginsView is the base's live view of plugins on ServerRuntime.
type PluginsView struct {
	Marks       *base.FollowedValue[PluginMarks]
	Discovery   *base.FollowedValue[DiscoveryRows]
	Failures    *base.FollowedValue[[]HostFailures]
	LastApply   *base.FollowedValue[*ApplyRecord]
	RecordBases func()
}

// ApplyResult is the result of ServerRuntime.Apply.
type ApplyResult struct {
	Hosts         []AppliedHost  `json:"hosts"`
	RestartNeeded []string       `json:"restartNeeded"`
	Comparison    BaseComparison `json:"comparison"`
	Record        ApplyRecord    `json:"record"`
}

// ApplyAnswer is the control plugin's answer to the "apply" server command.
type ApplyAnswer struct {
	ApplyRecord
	Lines []string `json:"lines"`
}

// StartedWorker is returned by WorkerRunner.Start.
type StartedWorker struct {
	Link    link.Link
	Refused func()
}

// WorkerState describes a session worker as its runner sees it.
type WorkerState struct {
	Status  string `json:"status"` // "starting" | "running" | "stopping" | "failed"
	PID     int    `json:"pid,omitempty"`
	Waiting string `json:"waiting,omitempty"` // "lock"
	Reason  string `json:"reason,omitempty"`
}

// WorkerReloadResult is returned by WorkerRunner.Reload.
type WorkerReloadResult struct {
	Hosts []AppliedHost `json:"hosts"`
}

// WorkerRunner manages session worker processes.
type WorkerRunner interface {
	Start(address contracts.Address, ctx context.Context) (StartedWorker, error)
	Stop(session SessionID) error
	Retry(session SessionID)
	Remove(session SessionID, ctx context.Context) error
	Stored(ctx context.Context) ([]SessionID, error)
	State() map[SessionID]WorkerState
	PIDs() []int
	Reload(ctx context.Context) (WorkerReloadResult, error)
}

// WorkerRunnerWrap wraps a WorkerRunner.
type WorkerRunnerWrap func(inner WorkerRunner) WorkerRunner

// LinkOpenedHook runs when a /chord link or plugin socket is accepted.
type LinkOpenedHook func(request chordhttp.HttpRequest, closeLink func()) (dispose func())

// SignedOutPageScript is an inline script run when the page holds no sign-in.
type SignedOutPageScript struct {
	Source string
}

// ServerCommand is a plugin command dispatched over server.sock.
type ServerCommand struct {
	Name string
	Run  func(ctx context.Context, args delta.JsonValue) (delta.JsonValue, error)
}

// ServerRuntime holds the server's process values served via pi.server-runtime v3.
type ServerRuntime struct {
	DataDir        string
	StateDir       string
	CacheDir       string
	Home           FolderPath
	Machine        MachineInfo
	Host           host.Host
	Store          store.Store
	Sessions       host.RouteHandle
	Worker         WorkerLaunchConfig
	WorkerIdleMs   int64
	WorkerScripts  func(ctx context.Context) ([]plugins.PluginScript, error)
	Listening      func() *chordhttp.ListenAddress
	Apply          func(ctx context.Context) (ApplyResult, error)
	Plugins        PluginsView
	WorkerReported func(session SessionID, report WorkerPluginsReport)
	CurrentWorker  func(session SessionID) (string, bool)
	FollowWorker   func(session SessionID) host.FollowAttach[bool]
	Runner         func(ctx context.Context) (WorkerRunner, error)
	Supervised     bool
	Stop           func()
	Restart        func()
	CloseLinks     func(signIn SignInID)
}

// Server registries declared by upstream apps/p4/src/api/v1/server.ts.
var (
	ServerRuntimeRegistry        = mustRegistry[never, *ServerRuntime]("pi.server-runtime", 3)
	WorkerRunnersRegistry        = mustRegistry[WorkerRunner, WorkerRunner]("pi.worker-runners", 1)
	WorkerRunnerWrapsRegistry    = mustRegistry[WorkerRunnerWrap, []WorkerRunnerWrap]("pi.worker-runner-wraps", 1)
	LinkOpenedRegistry           = mustRegistry[LinkOpenedHook, LinkOpenedHook]("pi.link-opened", 1)
	SignedOutPageScriptsRegistry = mustRegistry[SignedOutPageScript, string]("pi.signed-out-page-scripts", 1)
	ServerCommandsRegistry       = mustRegistry[ServerCommand, map[string]ServerCommand]("pi.server-commands", 1)
)

type never struct{}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roamapi: define registry %q: %v", name, err))
	}
	return r
}

// NewToken generates a fresh random base64url token of n bytes (default 32 when n <= 0).
func NewToken(n ...int) (string, error) {
	size := 32
	if len(n) > 0 && n[0] > 0 {
		size = n[0]
	}
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashToken returns the lowercase SHA-256 hex digest of token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// MatchesHash reports whether token hashes to hash using constant-time comparison.
func MatchesHash(token, hash string) bool {
	given, err1 := hex.DecodeString(HashToken(token))
	kept, err2 := hex.DecodeString(strings.TrimSpace(hash))
	if err1 != nil || err2 != nil || len(given) != len(kept) {
		return false
	}
	return subtle.ConstantTimeCompare(given, kept) == 1
}
