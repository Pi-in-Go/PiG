// Package admission implements the pure, finite-domain request admission and
// loopback-privilege decision kernel used by all live HTTP handlers in PiG Roam.
//
// It binds the RemoteLoopbackPrivilege TLA+ specification directly to
// production request handling with zero I/O, zero ambient state, and zero
// net/http dependencies.
package admission

// Origin classifies the peer origin of an HTTP request.
// Untrusted forwarded headers (X-Forwarded-*, Forwarded) never affect Origin.
type Origin string

const (
	// OriginInProcess is a direct in-process call (empty RemoteAddr).
	OriginInProcess Origin = "IN_PROCESS"
	// OriginLoopback is a local TCP peer on 127.0.0.1 or ::1.
	OriginLoopback Origin = "LOOPBACK"
	// OriginRemote is a non-loopback network peer.
	OriginRemote Origin = "REMOTE"
)

// AllOrigins enumerates the complete finite Origin domain.
var AllOrigins = []Origin{
	OriginInProcess,
	OriginLoopback,
	OriginRemote,
}

// ClassifyOrigin derives Origin solely from socket peer metadata (never from
// HTTP forwarded headers).
func ClassifyOrigin(remoteAddrEmpty, isLoopbackAddr bool) Origin {
	if remoteAddrEmpty {
		return OriginInProcess
	}
	if isLoopbackAddr {
		return OriginLoopback
	}
	return OriginRemote
}

// IsLocalOrigin reports whether o originates from this machine (in-process or
// loopback TCP).
func IsLocalOrigin(o Origin) bool {
	return o == OriginInProcess || o == OriginLoopback
}

// Action identifies which live admission boundary is being evaluated.
type Action string

const (
	// ActionHostGuard checks DNS-rebinding Host header admission (shell_api.go).
	ActionHostGuard Action = "HOST_GUARD"
	// ActionRoutePublic checks a public route (GET/HEAD or public auth POST).
	ActionRoutePublic Action = "ROUTE_PUBLIC"
	// ActionRouteSignedIn checks a route requiring any signed-in principal.
	ActionRouteSignedIn Action = "ROUTE_SIGNED_IN"
	// ActionRouteOwner checks a route requiring an owner principal.
	ActionRouteOwner Action = "ROUTE_OWNER"
	// ActionTerminal checks PTY terminal access (terminal.go).
	ActionTerminal Action = "TERMINAL"
	// ActionRemotePrivilege checks remote shell / file-mutation opt-in (skin_extras.go).
	ActionRemotePrivilege Action = "REMOTE_PRIVILEGE"
	// ActionWorkspaceFolder checks workspace folder selection/browsing (server.go, workspace_folders.go).
	ActionWorkspaceFolder Action = "WORKSPACE_FOLDER"
	// ActionRevealOwnerLink checks whether the one-time owner sign-in link may be exposed (server.go).
	ActionRevealOwnerLink Action = "REVEAL_OWNER_LINK"
)

// AllActions enumerates the complete finite Action domain.
var AllActions = []Action{
	ActionHostGuard,
	ActionRoutePublic,
	ActionRouteSignedIn,
	ActionRouteOwner,
	ActionTerminal,
	ActionRemotePrivilege,
	ActionWorkspaceFolder,
	ActionRevealOwnerLink,
}

// AuthLevel classifies the authenticated principal on a request.
type AuthLevel string

const (
	AuthNone     AuthLevel = "NONE"
	AuthSignedIn AuthLevel = "SIGNED_IN"
	AuthOwner    AuthLevel = "OWNER"
)

// AllAuthLevels enumerates the complete finite AuthLevel domain.
var AllAuthLevels = []AuthLevel{
	AuthNone,
	AuthSignedIn,
	AuthOwner,
}

// Reason explains a Decide outcome.
type Reason string

const (
	ReasonAllowed               Reason = "ALLOWED"
	ReasonHostRebindDenied      Reason = "HOST_REBIND_DENIED"
	ReasonAuthRequired          Reason = "AUTH_REQUIRED"
	ReasonOwnerRequired         Reason = "OWNER_REQUIRED"
	ReasonRemoteTerminalDenied  Reason = "REMOTE_TERMINAL_DENIED"
	ReasonOwnerLinkRemoteDenied Reason = "OWNER_LINK_REMOTE_DENIED"
)

// Input is the complete finite input tuple to Decide.
type Input struct {
	Origin                    Origin
	Action                    Action
	AllowRemote               bool
	AllowRemoteTerminal       bool
	Auth                      AuthLevel
	TrustedCaller             bool
	HostMatchesLoopbackOrBind bool
	FolderWithinOpened        bool
}

// Decision is the deterministic output of Decide.
type Decision struct {
	Allowed bool
	Reason  Reason
}

// Decide evaluates the unified request-admission rule matching
// proof/tla/RemoteLoopbackPrivilege.tla.
func Decide(in Input) Decision {
	local := IsLocalOrigin(in.Origin)
	// TrustedCaller is only honored for local origins; remote callers can never
	// bypass authentication even if a caller passes TrustedCaller=true.
	effectiveTrusted := in.TrustedCaller && local

	switch in.Action {
	case ActionHostGuard:
		if !local && in.AllowRemote {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		if in.HostMatchesLoopbackOrBind {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		return Decision{Allowed: false, Reason: ReasonHostRebindDenied}

	case ActionRoutePublic:
		return Decision{Allowed: true, Reason: ReasonAllowed}

	case ActionRouteSignedIn:
		if in.Auth == AuthSignedIn || in.Auth == AuthOwner || effectiveTrusted {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		return Decision{Allowed: false, Reason: ReasonAuthRequired}

	case ActionRouteOwner:
		if in.Auth == AuthOwner || effectiveTrusted {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		if in.Auth == AuthSignedIn {
			return Decision{Allowed: false, Reason: ReasonOwnerRequired}
		}
		return Decision{Allowed: false, Reason: ReasonAuthRequired}

	case ActionTerminal:
		if in.Auth == AuthSignedIn {
			return Decision{Allowed: false, Reason: ReasonOwnerRequired}
		}
		if !local && !in.AllowRemoteTerminal {
			return Decision{Allowed: false, Reason: ReasonRemoteTerminalDenied}
		}
		return Decision{Allowed: true, Reason: ReasonAllowed}

	case ActionRemotePrivilege:
		if !local && !in.AllowRemoteTerminal {
			return Decision{Allowed: false, Reason: ReasonRemoteTerminalDenied}
		}
		return Decision{Allowed: true, Reason: ReasonAllowed}

	case ActionWorkspaceFolder:
		if local || in.AllowRemoteTerminal || in.FolderWithinOpened {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		return Decision{Allowed: false, Reason: ReasonRemoteTerminalDenied}

	case ActionRevealOwnerLink:
		if local && (in.Auth == AuthOwner || effectiveTrusted) {
			return Decision{Allowed: true, Reason: ReasonAllowed}
		}
		return Decision{Allowed: false, Reason: ReasonOwnerLinkRemoteDenied}

	default:
		return Decision{Allowed: false, Reason: ReasonAuthRequired}
	}
}
