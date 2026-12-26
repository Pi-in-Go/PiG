// Package auth implements the AST-pure deterministic kernel enforcing
// RemoteLoopbackPrivilege and MultiLaneCredentialIsolation invariants.
//
// All transitions have the signature Step(state, input, env) -> (next, effects, err)
// with zero I/O, zero ambient clock, and zero ambient randomness.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/reach"
)

// LaneID identifies one of the 4 isolated PiG Roam lanes.
type LaneID string

const (
	LanePersonal    LaneID = "personal"
	LaneMainstAI    LaneID = "mainstai"
	LaneGameADE     LaneID = "game-ade"
	LaneSecureMicro LaneID = "secure-micro"
)

// Origin identifies the transport-verified origin of an incoming request.
// Forwarded HTTP headers never change a non-loopback Origin into OriginLoopback.
type Origin string

const (
	OriginLoopback Origin = "LOOPBACK"
	OriginRemote   Origin = "REMOTE"
	OriginRelay    Origin = "RELAY"
)

// RouteClass classifies the privilege boundary of an HTTP/RPC route.
type RouteClass string

const (
	RoutePublic        RouteClass = "PUBLIC"
	RouteAPIRead       RouteClass = "API_READ"
	RouteAPIMutation   RouteClass = "API_MUTATION"
	RoutePTYTerminal   RouteClass = "PTY_TERMINAL"
	RouteSessionAccess RouteClass = "SESSION_ACCESS"
)

// PrincipalKind identifies the caller role for MayAsk checks.
type PrincipalKind string

const (
	PrincipalAnon   PrincipalKind = "ANON"
	PrincipalServer PrincipalKind = "SERVER"
	PrincipalPerson PrincipalKind = "PERSON"
	PrincipalWorker PrincipalKind = "WORKER"
)

// MigrationStage represents the vault custody migration state machine.
type MigrationStage string

const (
	StageNone      MigrationStage = "NONE"
	StagePreparing MigrationStage = "PREPARING"
	StageVerified  MigrationStage = "VERIFIED"
	StageSwitched  MigrationStage = "SWITCHED"
)

// OAuthMethod identifies how an OAuth flow delivers its callback.
type OAuthMethod string

const (
	OAuthHTTPS    OAuthMethod = "HTTPS"
	OAuthLoopback OAuthMethod = "LOOPBACK"
	OAuthPaste    OAuthMethod = "PASTE"
)

// KernelError is a deterministic, structured kernel refusal.
type KernelError struct {
	Code   string
	Detail string
}

func (e *KernelError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Detail)
}

func kernelErr(code, detail string) *KernelError {
	return &KernelError{Code: code, Detail: detail}
}

// Env provides deterministic clock and ID generation injected by the shell.
type Env struct {
	NowMs  int64
	NextID func() string
}

// SignInRecord represents a persisted bearer sign-in bound to a single lane.
type SignInRecord struct {
	SignInID  string
	PersonID  string
	Lane      LaneID
	TokenHash string // 64-hex SHA-256 of bearer token
	Revoked   bool
}

// CredentialRecord represents an encrypted credential scoped to a single lane and vault.
type CredentialRecord struct {
	CredID     string
	Lane       LaneID
	VaultID    string
	Scope      string
	Ciphertext string
}

// OAuthFlow tracks an in-flight, principal-bound, single-use OAuth flow.
type OAuthFlow struct {
	FlowID      string
	Principal   string
	Lane        LaneID
	Method      OAuthMethod
	Nonce       string
	Consumed    bool
	ExpiresAtMs int64
}

// State is the immutable-by-convention state snapshot for the auth kernel.
type State struct {
	Lane                LaneID
	AllowRemote         bool
	AllowRemoteTerminal bool
	Owners              map[string]bool
	SignIns             map[string]SignInRecord
	RevokedSignIns      map[string]bool

	ActiveVault    string
	MigrationStage MigrationStage
	TargetVault    string
	ReadableVaults map[string]string // vaultID -> 64-hex SHA-256 fingerprint
	Credentials    map[string]CredentialRecord
	OAuthFlows     map[string]OAuthFlow
}

// CloneState returns a deep copy of State so Step never mutates its input.
func CloneState(s State) State {
	out := s
	if s.Owners != nil {
		out.Owners = maps.Clone(s.Owners)
	} else {
		out.Owners = make(map[string]bool)
	}
	if s.SignIns != nil {
		out.SignIns = maps.Clone(s.SignIns)
	} else {
		out.SignIns = make(map[string]SignInRecord)
	}
	if s.RevokedSignIns != nil {
		out.RevokedSignIns = maps.Clone(s.RevokedSignIns)
	} else {
		out.RevokedSignIns = make(map[string]bool)
	}
	if s.ReadableVaults != nil {
		out.ReadableVaults = maps.Clone(s.ReadableVaults)
	} else {
		out.ReadableVaults = make(map[string]string)
	}
	if s.Credentials != nil {
		out.Credentials = maps.Clone(s.Credentials)
	} else {
		out.Credentials = make(map[string]CredentialRecord)
	}
	if s.OAuthFlows != nil {
		out.OAuthFlows = maps.Clone(s.OAuthFlows)
	} else {
		out.OAuthFlows = make(map[string]OAuthFlow)
	}
	return out
}

// InputKind discriminates tagged kernel inputs.
type InputKind string

const (
	InputAdmitRequest          InputKind = "admit_request"
	InputMayAsk                InputKind = "may_ask"
	InputValidateInviteURL     InputKind = "validate_invite_url"
	InputRevokeSignIn          InputKind = "revoke_sign_in"
	InputKeyFor                InputKind = "key_for"
	InputAdvanceVaultMigration InputKind = "advance_vault_migration"
	InputReadCredential        InputKind = "read_credential"
	InputCompleteOAuthFlow     InputKind = "complete_oauth_flow"
)

// Input is the tagged union of commands accepted by Step.
type Input struct {
	Kind InputKind

	// AdmitRequest fields
	Origin           Origin
	RouteClass       RouteClass
	BearerToken      string
	ForwardedHeaders map[string]string // Untrusted client headers (X-Forwarded-*, Forwarded); never trusted

	// MayAsk fields
	CallerKind    PrincipalKind
	CallerID      string
	WorkerSession string
	TargetCaller  string
	TargetSession string

	// ValidateInviteURL fields
	InviteURL    string
	InviteSecret string

	// RevokeSignIn fields
	SignInID string

	// KeyFor / AdvanceVaultMigration fields
	VaultID             string
	ExpectedFingerprint string
	NextStage           MigrationStage

	// ReadCredential fields
	RequestLane LaneID
	CredID      string

	// CompleteOAuthFlow fields
	FlowID    string
	Principal string
	Nonce     string
}

// EffectKind discriminates pure intent records emitted by Step.
type EffectKind string

const (
	EffectRequestAdmitted    EffectKind = "request_admitted"
	EffectMayAskAllowed      EffectKind = "may_ask_allowed"
	EffectInviteURLValid     EffectKind = "invite_url_valid"
	EffectRevokeSignIn       EffectKind = "revoke_sign_in"
	EffectVaultKeyResolved   EffectKind = "vault_key_resolved"
	EffectVaultStageAdvanced EffectKind = "vault_stage_advanced"
	EffectCredentialRead     EffectKind = "credential_read"
	EffectOAuthCompleted     EffectKind = "oauth_completed"
)

// Effect is a pure intent record returned to the imperative shell.
type Effect struct {
	Kind       EffectKind
	Subject    string
	VaultID    string
	CredID     string
	Ciphertext string
	Stage      MigrationStage
}

// HashToken computes the 64-character lowercase hex SHA-256 digest of a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IsValidSHA256Hex reports whether s is a valid 64-hex-character SHA-256 digest.
func IsValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Step executes one deterministic auth/credential transition.
func Step(state State, input Input, env Env) (State, []Effect, *KernelError) {
	next := CloneState(state)

	switch input.Kind {
	case InputAdmitRequest:
		return stepAdmitRequest(next, input)
	case InputMayAsk:
		return stepMayAsk(next, input)
	case InputValidateInviteURL:
		return stepValidateInviteURL(next, input)
	case InputRevokeSignIn:
		return stepRevokeSignIn(next, input)
	case InputKeyFor:
		return stepKeyFor(next, input)
	case InputAdvanceVaultMigration:
		return stepAdvanceVaultMigration(next, input)
	case InputReadCredential:
		return stepReadCredential(next, input)
	case InputCompleteOAuthFlow:
		return stepCompleteOAuthFlow(next, input, env)
	default:
		reach.Sometimes("auth.step.unknown_input")
		return state, nil, kernelErr("ERR_UNKNOWN_INPUT", string(input.Kind))
	}
}

func stepAdmitRequest(state State, input Input) (State, []Effect, *KernelError) {
	// SpoofedForwardedHeadersIgnored: Forwarded / X-Forwarded-* headers are
	// explicitly ignored when determining origin privilege.
	if len(input.ForwardedHeaders) > 0 && input.Origin != OriginLoopback {
		reach.Sometimes("auth.admit.spoofed_forwarded_ignored")
	}

	if input.Origin == OriginLoopback {
		reach.Hit("auth.admit.loopback_allow")
		return state, []Effect{{Kind: EffectRequestAdmitted, Subject: "loopback"}}, nil
	}

	if !state.AllowRemote {
		reach.Sometimes("auth.admit.remote_disabled_deny")
		return state, nil, kernelErr("ERR_REMOTE_DISABLED", "non-loopback request refused while remote access is disabled")
	}

	if input.RouteClass == RoutePublic {
		reach.Hit("auth.admit.remote_public_allow")
		return state, []Effect{{Kind: EffectRequestAdmitted, Subject: "public"}}, nil
	}

	// NoUnauthenticatedRemoteAccess: non-loopback non-public routes require a
	// valid, non-revoked bearer sign-in belonging to this lane.
	if input.BearerToken == "" {
		reach.Sometimes("auth.admit.remote_unauthenticated_deny")
		return state, nil, kernelErr("ERR_UNAUTHENTICATED_REMOTE", "bearer token required for non-loopback request")
	}

	tokenHash := HashToken(input.BearerToken)
	var matched *SignInRecord
	for _, rec := range state.SignIns {
		if subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(tokenHash)) == 1 {
			r := rec
			matched = &r
			break
		}
	}
	if matched == nil {
		reach.Sometimes("auth.admit.remote_unknown_bearer_deny")
		return state, nil, kernelErr("ERR_UNAUTHENTICATED_REMOTE", "unknown bearer token")
	}
	if matched.Revoked || state.RevokedSignIns[matched.SignInID] {
		reach.Sometimes("auth.admit.remote_revoked_signin_deny")
		return state, nil, kernelErr("ERR_SIGNIN_REVOKED", matched.SignInID)
	}
	if matched.Lane != state.Lane {
		reach.Sometimes("auth.admit.cross_lane_signin_deny")
		return state, nil, kernelErr("ERR_CROSS_LANE_SIGNIN", fmt.Sprintf("token lane %q != host lane %q", matched.Lane, state.Lane))
	}

	// NoRemoteTerminalWithoutOptIn: remote PTY terminal requires explicit opt-in AND Owner role.
	if input.RouteClass == RoutePTYTerminal {
		if !state.AllowRemoteTerminal || !state.Owners[matched.PersonID] {
			reach.Sometimes("auth.admit.remote_terminal_deny")
			return state, nil, kernelErr("ERR_REMOTE_TERMINAL_DENIED", "remote terminal requires AllowRemoteTerminal and owner principal")
		}
		reach.Hit("auth.admit.remote_terminal_allow")
	} else {
		reach.Hit("auth.admit.remote_bearer_allow")
	}

	return state, []Effect{{Kind: EffectRequestAdmitted, Subject: matched.PersonID}}, nil
}

func stepMayAsk(state State, input Input) (State, []Effect, *KernelError) {
	switch input.CallerKind {
	case PrincipalServer:
		reach.Hit("auth.may_ask.server_allow")
		return state, []Effect{{Kind: EffectMayAskAllowed, Subject: "server"}}, nil
	case PrincipalPerson:
		if input.CallerID != "" && input.CallerID == input.TargetCaller {
			reach.Hit("auth.may_ask.person_self_allow")
			return state, []Effect{{Kind: EffectMayAskAllowed, Subject: input.CallerID}}, nil
		}
		reach.Sometimes("auth.may_ask.person_cross_deny")
		return state, nil, kernelErr("ERR_MAY_ASK_DENIED", "person principal cannot query another caller")
	case PrincipalWorker:
		if input.WorkerSession != "" && input.WorkerSession == input.TargetSession {
			reach.Hit("auth.may_ask.worker_same_session_allow")
			return state, []Effect{{Kind: EffectMayAskAllowed, Subject: input.WorkerSession}}, nil
		}
		reach.Sometimes("auth.may_ask.worker_cross_session_deny")
		return state, nil, kernelErr("ERR_MAY_ASK_DENIED", "worker principal cannot query another session")
	default:
		reach.Sometimes("auth.may_ask.unknown_principal_deny")
		return state, nil, kernelErr("ERR_MAY_ASK_DENIED", "unrecognized principal kind")
	}
}

func stepValidateInviteURL(state State, input Input) (State, []Effect, *KernelError) {
	u, err := url.Parse(input.InviteURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		reach.Sometimes("auth.invite_url.invalid_syntax_deny")
		return state, nil, kernelErr("ERR_INVITE_URL_INVALID", "invite URL must be a valid http(s) URL")
	}
	if u.User != nil {
		reach.Sometimes("auth.invite_url.userinfo_deny")
		return state, nil, kernelErr("ERR_INVITE_SECRET_EXPOSED", "userinfo is forbidden in invite URLs")
	}
	if input.InviteSecret == "" {
		reach.Sometimes("auth.invite_url.empty_secret_deny")
		return state, nil, kernelErr("ERR_INVITE_SECRET_EMPTY", "invite secret must be non-empty")
	}
	if strings.Contains(u.Path, input.InviteSecret) || strings.Contains(u.RawQuery, input.InviteSecret) {
		reach.Sometimes("auth.invite_url.secret_in_path_or_query_deny")
		return state, nil, kernelErr("ERR_INVITE_SECRET_EXPOSED", "invite secret must appear only in URL fragment")
	}
	if u.Fragment == "" || !strings.Contains(u.Fragment, input.InviteSecret) {
		reach.Sometimes("auth.invite_url.missing_fragment_secret_deny")
		return state, nil, kernelErr("ERR_INVITE_SECRET_MISSING", "invite secret must be present in URL fragment")
	}
	reach.Hit("auth.invite_url.valid")
	return state, []Effect{{Kind: EffectInviteURLValid, Subject: u.Host}}, nil
}

func stepRevokeSignIn(state State, input Input) (State, []Effect, *KernelError) {
	if input.SignInID == "" {
		reach.Sometimes("auth.revoke_signin.empty_id_deny")
		return state, nil, kernelErr("ERR_INVALID_SIGNIN_ID", "sign-in ID must be non-empty")
	}
	state.RevokedSignIns[input.SignInID] = true
	if rec, ok := state.SignIns[input.SignInID]; ok {
		rec.Revoked = true
		state.SignIns[input.SignInID] = rec
	}
	reach.Hit("auth.revoke_signin.ok")
	return state, []Effect{{Kind: EffectRevokeSignIn, Subject: input.SignInID}}, nil
}

func stepKeyFor(state State, input Input) (State, []Effect, *KernelError) {
	fp, ok := state.ReadableVaults[input.VaultID]
	if !ok {
		reach.Sometimes("auth.key_for.unreadable_vault_deny")
		return state, nil, kernelErr("ERR_VAULT_UNREADABLE", input.VaultID)
	}
	if !IsValidSHA256Hex(fp) {
		reach.Sometimes("auth.key_for.invalid_fingerprint_deny")
		return state, nil, kernelErr("ERR_VAULT_FINGERPRINT_INVALID", input.VaultID)
	}
	if input.ExpectedFingerprint != "" && subtle.ConstantTimeCompare([]byte(fp), []byte(input.ExpectedFingerprint)) != 1 {
		reach.Sometimes("auth.key_for.fingerprint_mismatch_deny")
		return state, nil, kernelErr("ERR_VAULT_FINGERPRINT_MISMATCH", input.VaultID)
	}
	reach.Hit("auth.key_for.ok")
	return state, []Effect{{Kind: EffectVaultKeyResolved, VaultID: input.VaultID}}, nil
}

func stepAdvanceVaultMigration(state State, input Input) (State, []Effect, *KernelError) {
	cur := state.MigrationStage
	if cur == "" {
		cur = StageNone
	}
	dst := input.NextStage

	valid := false
	switch {
	case dst == StageNone:
		// Abort or finalize from any stage back to NONE.
		valid = true
	case cur == StageNone && dst == StagePreparing:
		valid = input.VaultID != ""
	case cur == StagePreparing && dst == StageVerified:
		valid = true
	case cur == StageVerified && dst == StageSwitched:
		valid = state.TargetVault != "" || input.VaultID != ""
	}

	if !valid {
		reach.Sometimes("auth.vault_migration.invalid_order_deny")
		return state, nil, kernelErr("ERR_VAULT_MIGRATION_ORDER", fmt.Sprintf("invalid transition %s -> %s", cur, dst))
	}

	if dst == StagePreparing {
		state.TargetVault = input.VaultID
	}
	if dst == StageSwitched {
		target := state.TargetVault
		if target == "" {
			target = input.VaultID
		}
		if _, ok := state.ReadableVaults[target]; !ok {
			if !IsValidSHA256Hex(input.ExpectedFingerprint) {
				reach.Sometimes("auth.vault_migration.missing_target_fp_deny")
				return state, nil, kernelErr("ERR_VAULT_FINGERPRINT_INVALID", target)
			}
			state.ReadableVaults[target] = input.ExpectedFingerprint
		}
		state.ActiveVault = target
	}
	if dst == StageNone {
		state.TargetVault = ""
	}
	state.MigrationStage = dst
	reach.Hit("auth.vault_migration.ok")
	return state, []Effect{{Kind: EffectVaultStageAdvanced, VaultID: state.ActiveVault, Stage: dst}}, nil
}

func stepReadCredential(state State, input Input) (State, []Effect, *KernelError) {
	if input.RequestLane != state.Lane {
		reach.Sometimes("auth.read_credential.request_lane_mismatch_deny")
		return state, nil, kernelErr("ERR_CROSS_LANE_CREDENTIAL", fmt.Sprintf("request lane %q != host lane %q", input.RequestLane, state.Lane))
	}
	cred, ok := state.Credentials[input.CredID]
	if !ok {
		reach.Sometimes("auth.read_credential.not_found_deny")
		return state, nil, kernelErr("ERR_CREDENTIAL_NOT_FOUND", input.CredID)
	}
	if cred.Lane != state.Lane {
		reach.Sometimes("auth.read_credential.cred_lane_mismatch_deny")
		return state, nil, kernelErr("ERR_CROSS_LANE_CREDENTIAL", fmt.Sprintf("credential lane %q != host lane %q", cred.Lane, state.Lane))
	}
	if fp, readable := state.ReadableVaults[cred.VaultID]; !readable || !IsValidSHA256Hex(fp) {
		reach.Sometimes("auth.read_credential.vault_unreadable_deny")
		return state, nil, kernelErr("ERR_VAULT_UNREADABLE", cred.VaultID)
	}
	reach.Hit("auth.read_credential.ok")
	return state, []Effect{{
		Kind:       EffectCredentialRead,
		VaultID:    cred.VaultID,
		CredID:     cred.CredID,
		Ciphertext: cred.Ciphertext,
	}}, nil
}

func stepCompleteOAuthFlow(state State, input Input, env Env) (State, []Effect, *KernelError) {
	flow, ok := state.OAuthFlows[input.FlowID]
	if !ok {
		reach.Sometimes("auth.oauth.unknown_flow_deny")
		return state, nil, kernelErr("ERR_OAUTH_FLOW_NOT_FOUND", input.FlowID)
	}
	if flow.Consumed {
		reach.Sometimes("auth.oauth.replay_deny")
		return state, nil, kernelErr("ERR_OAUTH_REPLAY", input.FlowID)
	}
	if env.NowMs > flow.ExpiresAtMs {
		reach.Sometimes("auth.oauth.expired_deny")
		return state, nil, kernelErr("ERR_OAUTH_EXPIRED", input.FlowID)
	}
	if flow.Lane != state.Lane {
		reach.Sometimes("auth.oauth.cross_lane_deny")
		return state, nil, kernelErr("ERR_CROSS_LANE_OAUTH", string(flow.Lane))
	}
	if flow.Principal != input.Principal {
		reach.Sometimes("auth.oauth.cross_principal_deny")
		return state, nil, kernelErr("ERR_OAUTH_PRINCIPAL_MISMATCH", input.Principal)
	}
	if subtle.ConstantTimeCompare([]byte(flow.Nonce), []byte(input.Nonce)) != 1 {
		reach.Sometimes("auth.oauth.nonce_mismatch_deny")
		return state, nil, kernelErr("ERR_OAUTH_NONCE_MISMATCH", input.FlowID)
	}

	flow.Consumed = true
	state.OAuthFlows[input.FlowID] = flow
	reach.Hit("auth.oauth.complete_ok")
	return state, []Effect{{Kind: EffectOAuthCompleted, Subject: flow.Principal}}, nil
}
