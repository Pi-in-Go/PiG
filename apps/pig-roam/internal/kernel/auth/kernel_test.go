// Package auth_test verifies auth, credential isolation, vault migration, and
// OAuth contracts against live production replacements and deterministic
// reference-model transitions.
package auth_test

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/admission"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/reach"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamsecrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
)

type laneID string

const (
	lanePersonal   laneID = "personal"
	laneEnterprise laneID = "enterprise"
	laneSandbox    laneID = "sandbox"
	laneSovereign  laneID = "sovereign"
)

type refOrigin string

const (
	originLoopback refOrigin = "LOOPBACK"
	originRemote   refOrigin = "REMOTE"
)

type routeClass string

const (
	routePublic      routeClass = "PUBLIC"
	routeAPIRead     routeClass = "API_READ"
	routeAPIMutation routeClass = "API_MUTATION"
	routePTYTerminal routeClass = "PTY_TERMINAL"
)

type principalKind string

const (
	principalServer principalKind = "SERVER"
	principalPerson principalKind = "PERSON"
	principalWorker principalKind = "WORKER"
)

type migrationStage string

const (
	stageNone      migrationStage = "NONE"
	stagePreparing migrationStage = "PREPARING"
	stageVerified  migrationStage = "VERIFIED"
	stageSwitched  migrationStage = "SWITCHED"
)

type refError struct {
	Code   string
	Detail string
}

func (e *refError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Detail)
}

func newRefErr(code, detail string) *refError {
	return &refError{Code: code, Detail: detail}
}

type refEnv struct {
	NowMs int64
}

type signInRecord struct {
	SignInID  string
	PersonID  string
	Lane      laneID
	TokenHash string
	Revoked   bool
}

type credentialRecord struct {
	CredID     string
	Lane       laneID
	VaultID    string
	Ciphertext string
}

type oauthFlow struct {
	Principal   string
	Lane        laneID
	Nonce       string
	Consumed    bool
	ExpiresAtMs int64
}

type refState struct {
	Lane                laneID
	AllowRemote         bool
	AllowRemoteTerminal bool
	Owners              map[string]bool
	SignIns             map[string]signInRecord
	RevokedSignIns      map[string]bool

	ActiveVault    string
	MigrationStage migrationStage
	TargetVault    string
	ReadableVaults map[string]string
	Credentials    map[string]credentialRecord
	OAuthFlows     map[string]oauthFlow
}

func cloneState(s refState) refState {
	out := s
	if s.Owners != nil {
		out.Owners = maps.Clone(s.Owners)
	} else {
		out.Owners = make(map[string]bool)
	}
	if s.SignIns != nil {
		out.SignIns = maps.Clone(s.SignIns)
	} else {
		out.SignIns = make(map[string]signInRecord)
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
		out.Credentials = make(map[string]credentialRecord)
	}
	if s.OAuthFlows != nil {
		out.OAuthFlows = maps.Clone(s.OAuthFlows)
	} else {
		out.OAuthFlows = make(map[string]oauthFlow)
	}
	return out
}

type inputKind string

const (
	inputAdmitRequest          inputKind = "admit_request"
	inputMayAsk                inputKind = "may_ask"
	inputValidateInviteURL     inputKind = "validate_invite_url"
	inputRevokeSignIn          inputKind = "revoke_sign_in"
	inputKeyFor                inputKind = "key_for"
	inputAdvanceVaultMigration inputKind = "advance_vault_migration"
	inputReadCredential        inputKind = "read_credential"
	inputCompleteOAuthFlow     inputKind = "complete_oauth_flow"
)

type refInput struct {
	Kind inputKind

	Origin           refOrigin
	RouteClass       routeClass
	BearerToken      string
	ForwardedHeaders map[string]string

	CallerKind    principalKind
	CallerID      string
	WorkerSession string
	TargetCaller  string
	TargetSession string

	InviteURL    string
	InviteSecret string

	SignInID string

	VaultID             string
	ExpectedFingerprint string
	NextStage           migrationStage

	RequestLane laneID
	CredID      string

	FlowID    string
	Principal string
	Nonce     string
}

type effectKind string

const (
	effectRequestAdmitted    effectKind = "request_admitted"
	effectMayAskAllowed      effectKind = "may_ask_allowed"
	effectInviteURLValid     effectKind = "invite_url_valid"
	effectRevokeSignIn       effectKind = "revoke_sign_in"
	effectVaultKeyResolved   effectKind = "vault_key_resolved"
	effectVaultStageAdvanced effectKind = "vault_stage_advanced"
	effectCredentialRead     effectKind = "credential_read"
	effectOAuthCompleted     effectKind = "oauth_completed"
)

type refEffect struct {
	Kind       effectKind
	Subject    string
	VaultID    string
	CredID     string
	Ciphertext string
	Stage      migrationStage
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func step(state refState, input refInput, env refEnv) (refState, []refEffect, *refError) {
	next := cloneState(state)

	switch input.Kind {
	case inputAdmitRequest:
		return stepAdmitRequest(next, input)
	case inputMayAsk:
		return stepMayAsk(next, input)
	case inputValidateInviteURL:
		return stepValidateInviteURL(next, input)
	case inputRevokeSignIn:
		return stepRevokeSignIn(next, input)
	case inputKeyFor:
		return stepKeyFor(next, input)
	case inputAdvanceVaultMigration:
		return stepAdvanceVaultMigration(next, input)
	case inputReadCredential:
		return stepReadCredential(next, input)
	case inputCompleteOAuthFlow:
		return stepCompleteOAuthFlow(next, input, env)
	default:
		reach.Sometimes("auth.step.unknown_input")
		return state, nil, newRefErr("ERR_UNKNOWN_INPUT", string(input.Kind))
	}
}

func stepAdmitRequest(state refState, input refInput) (refState, []refEffect, *refError) {
	if len(input.ForwardedHeaders) > 0 && input.Origin != originLoopback {
		reach.Sometimes("auth.admit.spoofed_forwarded_ignored")
	}

	if input.Origin == originLoopback {
		reach.Hit("auth.admit.loopback_allow")
		return state, []refEffect{{Kind: effectRequestAdmitted, Subject: "loopback"}}, nil
	}

	if !state.AllowRemote {
		reach.Sometimes("auth.admit.remote_disabled_deny")
		return state, nil, newRefErr("ERR_REMOTE_DISABLED", "non-loopback request refused while remote access is disabled")
	}

	if input.RouteClass == routePublic {
		reach.Hit("auth.admit.remote_public_allow")
		return state, []refEffect{{Kind: effectRequestAdmitted, Subject: "public"}}, nil
	}

	if input.BearerToken == "" {
		reach.Sometimes("auth.admit.remote_unauthenticated_deny")
		return state, nil, newRefErr("ERR_UNAUTHENTICATED_REMOTE", "bearer token required for non-loopback request")
	}

	tokenHash := hashToken(input.BearerToken)
	var matched *signInRecord
	for _, rec := range state.SignIns {
		if subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(tokenHash)) == 1 {
			r := rec
			matched = &r
			break
		}
	}
	if matched == nil {
		reach.Sometimes("auth.admit.remote_unknown_bearer_deny")
		return state, nil, newRefErr("ERR_UNAUTHENTICATED_REMOTE", "unknown bearer token")
	}
	if matched.Revoked || state.RevokedSignIns[matched.SignInID] {
		reach.Sometimes("auth.admit.remote_revoked_signin_deny")
		return state, nil, newRefErr("ERR_SIGNIN_REVOKED", matched.SignInID)
	}
	if matched.Lane != state.Lane {
		reach.Sometimes("auth.admit.cross_lane_signin_deny")
		return state, nil, newRefErr("ERR_CROSS_LANE_SIGNIN", fmt.Sprintf("token lane %q != host lane %q", matched.Lane, state.Lane))
	}

	if input.RouteClass == routePTYTerminal {
		if !state.AllowRemoteTerminal || !state.Owners[matched.PersonID] {
			reach.Sometimes("auth.admit.remote_terminal_deny")
			return state, nil, newRefErr("ERR_REMOTE_TERMINAL_DENIED", "remote terminal requires AllowRemoteTerminal and owner principal")
		}
		reach.Hit("auth.admit.remote_terminal_allow")
	} else {
		reach.Hit("auth.admit.remote_bearer_allow")
	}

	return state, []refEffect{{Kind: effectRequestAdmitted, Subject: matched.PersonID}}, nil
}

func stepMayAsk(state refState, input refInput) (refState, []refEffect, *refError) {
	switch input.CallerKind {
	case principalServer:
		reach.Hit("auth.may_ask.server_allow")
		return state, []refEffect{{Kind: effectMayAskAllowed, Subject: "server"}}, nil
	case principalPerson:
		if input.CallerID != "" && input.CallerID == input.TargetCaller {
			reach.Hit("auth.may_ask.person_self_allow")
			return state, []refEffect{{Kind: effectMayAskAllowed, Subject: input.CallerID}}, nil
		}
		reach.Sometimes("auth.may_ask.person_cross_deny")
		return state, nil, newRefErr("ERR_MAY_ASK_DENIED", "person principal cannot query another caller")
	case principalWorker:
		if input.WorkerSession != "" && input.WorkerSession == input.TargetSession {
			reach.Hit("auth.may_ask.worker_same_session_allow")
			return state, []refEffect{{Kind: effectMayAskAllowed, Subject: input.WorkerSession}}, nil
		}
		reach.Sometimes("auth.may_ask.worker_cross_session_deny")
		return state, nil, newRefErr("ERR_MAY_ASK_DENIED", "worker principal cannot query another session")
	default:
		reach.Sometimes("auth.may_ask.unknown_principal_deny")
		return state, nil, newRefErr("ERR_MAY_ASK_DENIED", "unrecognized principal kind")
	}
}

func stepValidateInviteURL(state refState, input refInput) (refState, []refEffect, *refError) {
	u, err := url.Parse(input.InviteURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		reach.Sometimes("auth.invite_url.invalid_syntax_deny")
		return state, nil, newRefErr("ERR_INVITE_URL_INVALID", "invite URL must be a valid http(s) URL")
	}
	if u.User != nil {
		reach.Sometimes("auth.invite_url.userinfo_deny")
		return state, nil, newRefErr("ERR_INVITE_SECRET_EXPOSED", "userinfo is forbidden in invite URLs")
	}
	if input.InviteSecret == "" {
		reach.Sometimes("auth.invite_url.empty_secret_deny")
		return state, nil, newRefErr("ERR_INVITE_SECRET_EMPTY", "invite secret must be non-empty")
	}
	if strings.Contains(u.Path, input.InviteSecret) || strings.Contains(u.RawQuery, input.InviteSecret) {
		reach.Sometimes("auth.invite_url.secret_in_path_or_query_deny")
		return state, nil, newRefErr("ERR_INVITE_SECRET_EXPOSED", "invite secret must appear only in URL fragment")
	}
	if u.Fragment == "" || !strings.Contains(u.Fragment, input.InviteSecret) {
		reach.Sometimes("auth.invite_url.missing_fragment_secret_deny")
		return state, nil, newRefErr("ERR_INVITE_SECRET_MISSING", "invite secret must be present in URL fragment")
	}
	reach.Hit("auth.invite_url.valid")
	return state, []refEffect{{Kind: effectInviteURLValid, Subject: u.Host}}, nil
}

func stepRevokeSignIn(state refState, input refInput) (refState, []refEffect, *refError) {
	if input.SignInID == "" {
		reach.Sometimes("auth.revoke_signin.empty_id_deny")
		return state, nil, newRefErr("ERR_INVALID_SIGNIN_ID", "sign-in ID must be non-empty")
	}
	state.RevokedSignIns[input.SignInID] = true
	if rec, ok := state.SignIns[input.SignInID]; ok {
		rec.Revoked = true
		state.SignIns[input.SignInID] = rec
	}
	reach.Hit("auth.revoke_signin.ok")
	return state, []refEffect{{Kind: effectRevokeSignIn, Subject: input.SignInID}}, nil
}

func stepKeyFor(state refState, input refInput) (refState, []refEffect, *refError) {
	fp, ok := state.ReadableVaults[input.VaultID]
	if !ok {
		reach.Sometimes("auth.key_for.unreadable_vault_deny")
		return state, nil, newRefErr("ERR_VAULT_UNREADABLE", input.VaultID)
	}
	if !isValidSHA256Hex(fp) {
		reach.Sometimes("auth.key_for.invalid_fingerprint_deny")
		return state, nil, newRefErr("ERR_VAULT_FINGERPRINT_INVALID", input.VaultID)
	}
	if input.ExpectedFingerprint != "" && subtle.ConstantTimeCompare([]byte(fp), []byte(input.ExpectedFingerprint)) != 1 {
		reach.Sometimes("auth.key_for.fingerprint_mismatch_deny")
		return state, nil, newRefErr("ERR_VAULT_FINGERPRINT_MISMATCH", input.VaultID)
	}
	reach.Hit("auth.key_for.ok")
	return state, []refEffect{{Kind: effectVaultKeyResolved, VaultID: input.VaultID}}, nil
}

func stepAdvanceVaultMigration(state refState, input refInput) (refState, []refEffect, *refError) {
	cur := state.MigrationStage
	if cur == "" {
		cur = stageNone
	}
	dst := input.NextStage

	valid := false
	switch {
	case dst == stageNone:
		// Abort or finalize from any stage back to NONE.
		valid = true
	case cur == stageNone && dst == stagePreparing:
		valid = input.VaultID != ""
	case cur == stagePreparing && dst == stageVerified:
		valid = true
	case cur == stageVerified && dst == stageSwitched:
		valid = state.TargetVault != "" || input.VaultID != ""
	}

	if !valid {
		reach.Sometimes("auth.vault_migration.invalid_order_deny")
		return state, nil, newRefErr("ERR_VAULT_MIGRATION_ORDER", fmt.Sprintf("invalid transition %s -> %s", cur, dst))
	}

	if dst == stagePreparing {
		state.TargetVault = input.VaultID
	}
	if dst == stageSwitched {
		target := state.TargetVault
		if target == "" {
			target = input.VaultID
		}
		if _, ok := state.ReadableVaults[target]; !ok {
			if !isValidSHA256Hex(input.ExpectedFingerprint) {
				reach.Sometimes("auth.vault_migration.missing_target_fp_deny")
				return state, nil, newRefErr("ERR_VAULT_FINGERPRINT_INVALID", target)
			}
			state.ReadableVaults[target] = input.ExpectedFingerprint
		}
		state.ActiveVault = target
	}
	if dst == stageNone {
		state.TargetVault = ""
	}
	state.MigrationStage = dst
	reach.Hit("auth.vault_migration.ok")
	return state, []refEffect{{Kind: effectVaultStageAdvanced, VaultID: state.ActiveVault, Stage: dst}}, nil
}

func stepReadCredential(state refState, input refInput) (refState, []refEffect, *refError) {
	if input.RequestLane != state.Lane {
		reach.Sometimes("auth.read_credential.request_lane_mismatch_deny")
		return state, nil, newRefErr("ERR_CROSS_LANE_CREDENTIAL", fmt.Sprintf("request lane %q != host lane %q", input.RequestLane, state.Lane))
	}
	cred, ok := state.Credentials[input.CredID]
	if !ok {
		reach.Sometimes("auth.read_credential.not_found_deny")
		return state, nil, newRefErr("ERR_CREDENTIAL_NOT_FOUND", input.CredID)
	}
	if cred.Lane != state.Lane {
		reach.Sometimes("auth.read_credential.cred_lane_mismatch_deny")
		return state, nil, newRefErr("ERR_CROSS_LANE_CREDENTIAL", fmt.Sprintf("credential lane %q != host lane %q", cred.Lane, state.Lane))
	}
	if fp, readable := state.ReadableVaults[cred.VaultID]; !readable || !isValidSHA256Hex(fp) {
		reach.Sometimes("auth.read_credential.vault_unreadable_deny")
		return state, nil, newRefErr("ERR_VAULT_UNREADABLE", cred.VaultID)
	}
	reach.Hit("auth.read_credential.ok")
	return state, []refEffect{{
		Kind:       effectCredentialRead,
		VaultID:    cred.VaultID,
		CredID:     cred.CredID,
		Ciphertext: cred.Ciphertext,
	}}, nil
}

func stepCompleteOAuthFlow(state refState, input refInput, env refEnv) (refState, []refEffect, *refError) {
	flow, ok := state.OAuthFlows[input.FlowID]
	if !ok {
		reach.Sometimes("auth.oauth.unknown_flow_deny")
		return state, nil, newRefErr("ERR_OAUTH_FLOW_NOT_FOUND", input.FlowID)
	}
	if flow.Consumed {
		reach.Sometimes("auth.oauth.replay_deny")
		return state, nil, newRefErr("ERR_OAUTH_REPLAY", input.FlowID)
	}
	if env.NowMs > flow.ExpiresAtMs {
		reach.Sometimes("auth.oauth.expired_deny")
		return state, nil, newRefErr("ERR_OAUTH_EXPIRED", input.FlowID)
	}
	if flow.Lane != state.Lane {
		reach.Sometimes("auth.oauth.cross_lane_deny")
		return state, nil, newRefErr("ERR_CROSS_LANE_OAUTH", string(flow.Lane))
	}
	if flow.Principal != input.Principal {
		reach.Sometimes("auth.oauth.cross_principal_deny")
		return state, nil, newRefErr("ERR_OAUTH_PRINCIPAL_MISMATCH", input.Principal)
	}
	if subtle.ConstantTimeCompare([]byte(flow.Nonce), []byte(input.Nonce)) != 1 {
		reach.Sometimes("auth.oauth.nonce_mismatch_deny")
		return state, nil, newRefErr("ERR_OAUTH_NONCE_MISMATCH", input.FlowID)
	}

	flow.Consumed = true
	state.OAuthFlows[input.FlowID] = flow
	reach.Hit("auth.oauth.complete_ok")
	return state, []refEffect{{Kind: effectOAuthCompleted, Subject: flow.Principal}}, nil
}

func baseAuthState() refState {
	token := "owner-secret-token"
	v1FP := hashToken("vault-v1-key")
	return refState{
		Lane:                lanePersonal,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
		Owners:              map[string]bool{"owner-1": true},
		SignIns: map[string]signInRecord{
			"si-owner": {
				SignInID:  "si-owner",
				PersonID:  "owner-1",
				Lane:      lanePersonal,
				TokenHash: hashToken(token),
			},
			"si-member": {
				SignInID:  "si-member",
				PersonID:  "member-2",
				Lane:      lanePersonal,
				TokenHash: hashToken("member-secret-token"),
			},
			"si-other-lane": {
				SignInID:  "si-other-lane",
				PersonID:  "owner-1",
				Lane:      laneSovereign,
				TokenHash: hashToken("sovereign-lane-token"),
			},
		},
		RevokedSignIns: map[string]bool{},
		ActiveVault:    "v1",
		MigrationStage: stageNone,
		ReadableVaults: map[string]string{
			"v1": v1FP,
		},
		Credentials: map[string]credentialRecord{
			"cred-personal": {
				CredID:     "cred-personal",
				Lane:       lanePersonal,
				VaultID:    "v1",
				Ciphertext: "enc-personal",
			},
			"cred-sovereign": {
				CredID:     "cred-sovereign",
				Lane:       laneSovereign,
				VaultID:    "v1",
				Ciphertext: "enc-sovereign",
			},
		},
		OAuthFlows: map[string]oauthFlow{
			"flow-1": {
				Principal:   "owner-1",
				Lane:        lanePersonal,
				Nonce:       "nonce-abc",
				ExpiresAtMs: 2000,
			},
		},
	}
}

func TestRemoteLoopbackPrivilege(t *testing.T) {
	tr := reach.Enable()
	defer reach.Disable()

	env := refEnv{NowMs: 1000}
	st := baseAuthState()

	// 1. Loopback always admitted (cross-checked with live admission.Decide).
	_, effs, err := step(st, refInput{
		Kind:       inputAdmitRequest,
		Origin:     originLoopback,
		RouteClass: routeAPIMutation,
	}, env)
	if err != nil || len(effs) != 1 || effs[0].Kind != effectRequestAdmitted {
		t.Fatalf("expected loopback admission, got effs=%v err=%v", effs, err)
	}
	if d := admission.Decide(admission.Input{
		Origin:        admission.OriginLoopback,
		Action:        admission.ActionRouteOwner,
		AllowRemote:   true,
		TrustedCaller: true,
	}); !d.Allowed {
		t.Fatalf("live admission.Decide denied loopback trusted caller: %+v", d)
	}

	// 2. Spoofed X-Forwarded-For: 127.0.0.1 NEVER downgrades REMOTE to LOOPBACK
	// (cross-checked with live admission.ClassifyOrigin + admission.Decide).
	_, _, err = step(st, refInput{
		Kind:       inputAdmitRequest,
		Origin:     originRemote,
		RouteClass: routeAPIRead,
		ForwardedHeaders: map[string]string{
			"X-Forwarded-For": "127.0.0.1",
			"Forwarded":       "for=127.0.0.1",
		},
	}, env)
	if err == nil || err.Code != "ERR_UNAUTHENTICATED_REMOTE" {
		t.Fatalf("expected ERR_UNAUTHENTICATED_REMOTE on spoofed forwarded header, got %v", err)
	}
	if d := admission.Decide(admission.Input{
		Origin:        admission.ClassifyOrigin(false, false),
		Action:        admission.ActionRouteSignedIn,
		AllowRemote:   true,
		Auth:          admission.AuthNone,
		TrustedCaller: true,
	}); d.Allowed {
		t.Fatalf("live admission.Decide allowed unauthenticated remote caller: %+v", d)
	}

	// 3. Remote with valid bearer admitted for API_READ (cross-checked with live admission.Decide).
	_, effs, err = step(st, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routeAPIRead,
		BearerToken: "owner-secret-token",
	}, env)
	if err != nil || len(effs) != 1 || effs[0].Subject != "owner-1" {
		t.Fatalf("expected remote bearer admission, got effs=%v err=%v", effs, err)
	}
	if d := admission.Decide(admission.Input{
		Origin:      admission.OriginRemote,
		Action:      admission.ActionRouteSignedIn,
		AllowRemote: true,
		Auth:        admission.AuthOwner,
	}); !d.Allowed {
		t.Fatalf("live admission.Decide denied remote authenticated caller: %+v", d)
	}

	// 4. Cross-lane bearer token rejected.
	_, _, err = step(st, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routeAPIRead,
		BearerToken: "sovereign-lane-token",
	}, env)
	if err == nil || err.Code != "ERR_CROSS_LANE_SIGNIN" {
		t.Fatalf("expected ERR_CROSS_LANE_SIGNIN, got %v", err)
	}

	// 5. Remote PTY terminal denied without AllowRemoteTerminal opt-in (cross-checked with live admission.Decide).
	_, _, err = step(st, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routePTYTerminal,
		BearerToken: "owner-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_REMOTE_TERMINAL_DENIED" {
		t.Fatalf("expected ERR_REMOTE_TERMINAL_DENIED, got %v", err)
	}
	if d := admission.Decide(admission.Input{
		Origin:              admission.OriginRemote,
		Action:              admission.ActionTerminal,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
		Auth:                admission.AuthOwner,
	}); d.Allowed {
		t.Fatalf("live admission.Decide allowed remote terminal without opt-in: %+v", d)
	}

	// 6. Remote PTY terminal allowed for owner when AllowRemoteTerminal=true, still denied for non-owner
	// (cross-checked with live admission.Decide).
	stOptIn := cloneState(st)
	stOptIn.AllowRemoteTerminal = true
	_, _, err = step(stOptIn, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routePTYTerminal,
		BearerToken: "member-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_REMOTE_TERMINAL_DENIED" {
		t.Fatalf("expected non-owner remote terminal denial, got %v", err)
	}
	if d := admission.Decide(admission.Input{
		Origin:              admission.OriginRemote,
		Action:              admission.ActionTerminal,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		Auth:                admission.AuthSignedIn,
	}); d.Allowed {
		t.Fatalf("live admission.Decide allowed non-owner remote terminal: %+v", d)
	}
	_, _, err = step(stOptIn, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routePTYTerminal,
		BearerToken: "owner-secret-token",
	}, env)
	if err != nil {
		t.Fatalf("expected owner remote terminal admission, got %v", err)
	}
	if d := admission.Decide(admission.Input{
		Origin:              admission.OriginRemote,
		Action:              admission.ActionTerminal,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		Auth:                admission.AuthOwner,
	}); !d.Allowed {
		t.Fatalf("live admission.Decide denied owner remote terminal with opt-in: %+v", d)
	}

	// 7. Revoking sign-in blocks subsequent remote requests without mutating original state.
	stRevoked, _, err := step(st, refInput{Kind: inputRevokeSignIn, SignInID: "si-owner"}, env)
	if err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if st.RevokedSignIns["si-owner"] {
		t.Fatalf("step mutated caller state")
	}
	_, _, err = step(stRevoked, refInput{
		Kind:        inputAdmitRequest,
		Origin:      originRemote,
		RouteClass:  routeAPIRead,
		BearerToken: "owner-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_SIGNIN_REVOKED" {
		t.Fatalf("expected ERR_SIGNIN_REVOKED, got %v", err)
	}

	// 8. MayAsk trust boundary (cross-checked with live sessions.MayAsk).
	p1 := base.PersonPrincipal(base.PersonId("p1"), "p1", "signin-1")
	p2 := base.PersonPrincipal(base.PersonId("p2"), "p2", "signin-2")
	w1 := base.WorkerPrincipal(base.SessionId("s1"))

	if _, _, err := step(st, refInput{Kind: inputMayAsk, CallerKind: principalServer}, env); err != nil {
		t.Fatalf("server MayAsk failed: %v", err)
	}
	if err := sessions.MayAsk(base.ServerPrincipalValue, sessions.SessionID("s1"), base.CallerKeyOf(p1)); err != nil {
		t.Fatalf("live sessions.MayAsk denied server: %v", err)
	}

	if _, _, err := step(st, refInput{Kind: inputMayAsk, CallerKind: principalPerson, CallerID: "p1", TargetCaller: "p1"}, env); err != nil {
		t.Fatalf("person self MayAsk failed: %v", err)
	}
	if err := sessions.MayAsk(p1, sessions.SessionID("s1"), base.CallerKeyOf(p1)); err != nil {
		t.Fatalf("live sessions.MayAsk denied person self: %v", err)
	}

	if _, _, err := step(st, refInput{Kind: inputMayAsk, CallerKind: principalPerson, CallerID: "p1", TargetCaller: "p2"}, env); err == nil || err.Code != "ERR_MAY_ASK_DENIED" {
		t.Fatalf("expected cross-person MayAsk denial, got %v", err)
	}
	if err := sessions.MayAsk(p1, sessions.SessionID("s1"), base.CallerKeyOf(p2)); err == nil {
		t.Fatalf("live sessions.MayAsk allowed cross-person query")
	}

	if _, _, err := step(st, refInput{Kind: inputMayAsk, CallerKind: principalWorker, WorkerSession: "s1", TargetSession: "s1"}, env); err != nil {
		t.Fatalf("worker same-session MayAsk failed: %v", err)
	}
	if err := sessions.MayAsk(w1, sessions.SessionID("s1"), base.CallerKeyOf(p1)); err != nil {
		t.Fatalf("live sessions.MayAsk denied worker same-session query: %v", err)
	}

	if _, _, err := step(st, refInput{Kind: inputMayAsk, CallerKind: principalWorker, WorkerSession: "s1", TargetSession: "s2"}, env); err == nil || err.Code != "ERR_MAY_ASK_DENIED" {
		t.Fatalf("expected cross-session worker MayAsk denial, got %v", err)
	}
	if err := sessions.MayAsk(w1, sessions.SessionID("s2"), base.CallerKeyOf(p1)); err == nil {
		t.Fatalf("live sessions.MayAsk allowed cross-session worker query")
	}

	// 9. Invite URL fragment-only secret validation.
	if _, _, err := step(st, refInput{
		Kind:         inputValidateInviteURL,
		InviteURL:    "https://roam.example.com/invite#tok=s3cr3t",
		InviteSecret: "s3cr3t",
	}, env); err != nil {
		t.Fatalf("expected valid fragment invite URL, got %v", err)
	}
	if _, _, err := step(st, refInput{
		Kind:         inputValidateInviteURL,
		InviteURL:    "https://roam.example.com/invite?tok=s3cr3t",
		InviteSecret: "s3cr3t",
	}, env); err == nil || err.Code != "ERR_INVITE_SECRET_EXPOSED" {
		t.Fatalf("expected ERR_INVITE_SECRET_EXPOSED for query secret, got %v", err)
	}

	missing := tr.Missing([]string{
		"auth.admit.loopback_allow",
		"auth.admit.spoofed_forwarded_ignored",
		"auth.admit.remote_unauthenticated_deny",
		"auth.admit.remote_bearer_allow",
		"auth.admit.cross_lane_signin_deny",
		"auth.admit.remote_terminal_deny",
		"auth.admit.remote_terminal_allow",
		"auth.admit.remote_revoked_signin_deny",
		"auth.may_ask.worker_cross_session_deny",
		"auth.invite_url.secret_in_path_or_query_deny",
	})
	if len(missing) > 0 {
		t.Fatalf("unreached auth checkpoints: %v", missing)
	}
}

func TestMultiLaneCredentialIsolation(t *testing.T) {
	tr := reach.Enable()
	defer reach.Disable()

	env := refEnv{NowMs: 1500}
	st := baseAuthState()
	v1FP := st.ReadableVaults["v1"]
	v2FP := hashToken("vault-v2-key")

	// 1. KeyFor succeeds for readable vault, fails for unreadable vault
	// (cross-checked with live roamsecrets.KeyFor).
	if _, _, err := step(st, refInput{Kind: inputKeyFor, VaultID: "v1"}, env); err != nil {
		t.Fatalf("expected KeyFor v1 ok, got %v", err)
	}
	if _, _, err := step(st, refInput{Kind: inputKeyFor, VaultID: "v-unknown"}, env); err == nil || err.Code != "ERR_VAULT_UNREADABLE" {
		t.Fatalf("expected ERR_VAULT_UNREADABLE, got %v", err)
	}
	liveSel := roamsecrets.VaultSelection{
		PrimaryVault: &roamsecrets.RegisteredVault{Vault: "v1", Fingerprint: v1FP},
	}
	if _, liveErr := roamsecrets.KeyFor(liveSel, "v1"); liveErr != nil {
		t.Fatalf("live roamsecrets.KeyFor(v1) failed: %v", liveErr)
	}
	if _, liveErr := roamsecrets.KeyFor(liveSel, "v-unknown"); liveErr == nil {
		t.Fatalf("live roamsecrets.KeyFor(v-unknown) unexpectedly succeeded")
	}

	// 2. Vault migration must strictly follow NONE -> PREPARING -> VERIFIED -> SWITCHED -> NONE
	// (cross-checked with live roamsecrets.AdvanceVaultSelection).
	if _, _, err := step(st, refInput{Kind: inputAdvanceVaultMigration, NextStage: stageSwitched, VaultID: "v2"}, env); err == nil || err.Code != "ERR_VAULT_MIGRATION_ORDER" {
		t.Fatalf("expected ERR_VAULT_MIGRATION_ORDER on jump to SWITCHED, got %v", err)
	}
	if _, liveErr := roamsecrets.AdvanceVaultSelection(liveSel, roamsecrets.VaultSelectionChange{Kind: "switch"}); liveErr == nil {
		t.Fatalf("live roamsecrets.AdvanceVaultSelection unexpectedly allowed jump to switch")
	}

	var err *refError
	var liveErr error
	st, _, err = step(st, refInput{Kind: inputAdvanceVaultMigration, NextStage: stagePreparing, VaultID: "v2"}, env)
	if err != nil {
		t.Fatalf("preparing failed: %v", err)
	}
	liveSel, liveErr = roamsecrets.AdvanceVaultSelection(liveSel, roamsecrets.VaultSelectionChange{Kind: "prepare", Vault: "v2"})
	if liveErr != nil {
		t.Fatalf("live AdvanceVaultSelection(prepare) failed: %v", liveErr)
	}

	st, _, err = step(st, refInput{Kind: inputAdvanceVaultMigration, NextStage: stageVerified}, env)
	if err != nil {
		t.Fatalf("verified failed: %v", err)
	}
	liveSel, liveErr = roamsecrets.AdvanceVaultSelection(liveSel, roamsecrets.VaultSelectionChange{
		Kind:   "verify",
		Target: &roamsecrets.RegisteredVault{Vault: "v2", Fingerprint: v2FP},
	})
	if liveErr != nil {
		t.Fatalf("live AdvanceVaultSelection(verify) failed: %v", liveErr)
	}

	st, _, err = step(st, refInput{Kind: inputAdvanceVaultMigration, NextStage: stageSwitched, ExpectedFingerprint: v2FP}, env)
	if err != nil || st.ActiveVault != "v2" {
		t.Fatalf("switched failed: active=%q err=%v", st.ActiveVault, err)
	}
	liveSel, liveErr = roamsecrets.AdvanceVaultSelection(liveSel, roamsecrets.VaultSelectionChange{Kind: "switch"})
	if liveErr != nil || liveSel.PrimaryVault == nil || liveSel.PrimaryVault.Vault != "v2" {
		t.Fatalf("live AdvanceVaultSelection(switch) failed: sel=%+v err=%v", liveSel, liveErr)
	}

	st, _, err = step(st, refInput{Kind: inputAdvanceVaultMigration, NextStage: stageNone}, env)
	if err != nil || st.MigrationStage != stageNone {
		t.Fatalf("finalize failed: stage=%q err=%v", st.MigrationStage, err)
	}
	liveSel, liveErr = roamsecrets.AdvanceVaultSelection(liveSel, roamsecrets.VaultSelectionChange{Kind: "complete"})
	if liveErr != nil || liveSel.ActiveMigration != nil {
		t.Fatalf("live AdvanceVaultSelection(complete) failed: sel=%+v err=%v", liveSel, liveErr)
	}

	// 3. Strict lane isolation on credential reads.
	_, effs, err := step(st, refInput{Kind: inputReadCredential, RequestLane: lanePersonal, CredID: "cred-personal"}, env)
	if err != nil || len(effs) != 1 || effs[0].Ciphertext != "enc-personal" {
		t.Fatalf("expected same-lane credential read, got effs=%v err=%v", effs, err)
	}
	if _, _, err := step(st, refInput{Kind: inputReadCredential, RequestLane: laneSovereign, CredID: "cred-personal"}, env); err == nil || err.Code != "ERR_CROSS_LANE_CREDENTIAL" {
		t.Fatalf("expected ERR_CROSS_LANE_CREDENTIAL on cross-lane request, got %v", err)
	}
	if _, _, err := step(st, refInput{Kind: inputReadCredential, RequestLane: lanePersonal, CredID: "cred-sovereign"}, env); err == nil || err.Code != "ERR_CROSS_LANE_CREDENTIAL" {
		t.Fatalf("expected ERR_CROSS_LANE_CREDENTIAL on cross-lane record, got %v", err)
	}

	// 4. OAuth completion requires matching principal + nonce and is single-use.
	if _, _, err := step(st, refInput{Kind: inputCompleteOAuthFlow, FlowID: "flow-1", Principal: "attacker", Nonce: "nonce-abc"}, env); err == nil || err.Code != "ERR_OAUTH_PRINCIPAL_MISMATCH" {
		t.Fatalf("expected ERR_OAUTH_PRINCIPAL_MISMATCH, got %v", err)
	}
	st, _, err = step(st, refInput{Kind: inputCompleteOAuthFlow, FlowID: "flow-1", Principal: "owner-1", Nonce: "nonce-abc"}, env)
	if err != nil {
		t.Fatalf("expected valid OAuth completion, got %v", err)
	}
	if _, _, err := step(st, refInput{Kind: inputCompleteOAuthFlow, FlowID: "flow-1", Principal: "owner-1", Nonce: "nonce-abc"}, env); err == nil || err.Code != "ERR_OAUTH_REPLAY" {
		t.Fatalf("expected ERR_OAUTH_REPLAY on second completion, got %v", err)
	}

	missing := tr.Missing([]string{
		"auth.key_for.ok",
		"auth.key_for.unreadable_vault_deny",
		"auth.vault_migration.invalid_order_deny",
		"auth.vault_migration.ok",
		"auth.read_credential.ok",
		"auth.read_credential.request_lane_mismatch_deny",
		"auth.read_credential.cred_lane_mismatch_deny",
		"auth.oauth.cross_principal_deny",
		"auth.oauth.complete_ok",
		"auth.oauth.replay_deny",
	})
	if len(missing) > 0 {
		t.Fatalf("unreached multi-lane checkpoints: %v", missing)
	}
}
