package auth

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/reach"
)

func baseAuthState() State {
	token := "owner-secret-token"
	v1FP := HashToken("vault-v1-key")
	return State{
		Lane:                LanePersonal,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
		Owners:              map[string]bool{"owner-1": true},
		SignIns: map[string]SignInRecord{
			"si-owner": {
				SignInID:  "si-owner",
				PersonID:  "owner-1",
				Lane:      LanePersonal,
				TokenHash: HashToken(token),
			},
			"si-member": {
				SignInID:  "si-member",
				PersonID:  "member-2",
				Lane:      LanePersonal,
				TokenHash: HashToken("member-secret-token"),
			},
			"si-other-lane": {
				SignInID:  "si-other-lane",
				PersonID:  "owner-1",
				Lane:      LaneSecureMicro,
				TokenHash: HashToken("secure-lane-token"),
			},
		},
		RevokedSignIns: map[string]bool{},
		ActiveVault:    "v1",
		MigrationStage: StageNone,
		ReadableVaults: map[string]string{
			"v1": v1FP,
		},
		Credentials: map[string]CredentialRecord{
			"cred-personal": {
				CredID:     "cred-personal",
				Lane:       LanePersonal,
				VaultID:    "v1",
				Scope:      "provider/openai",
				Ciphertext: "enc-personal",
			},
			"cred-secure": {
				CredID:     "cred-secure",
				Lane:       LaneSecureMicro,
				VaultID:    "v1",
				Scope:      "provider/local",
				Ciphertext: "enc-secure",
			},
		},
		OAuthFlows: map[string]OAuthFlow{
			"flow-1": {
				FlowID:      "flow-1",
				Principal:   "owner-1",
				Lane:        LanePersonal,
				Method:      OAuthLoopback,
				Nonce:       "nonce-abc",
				ExpiresAtMs: 2000,
			},
		},
	}
}

func TestRemoteLoopbackPrivilege(t *testing.T) {
	tr := reach.Enable()
	defer reach.Disable()

	env := Env{NowMs: 1000}
	st := baseAuthState()

	// 1. Loopback always admitted.
	_, effs, err := Step(st, Input{
		Kind:       InputAdmitRequest,
		Origin:     OriginLoopback,
		RouteClass: RouteAPIMutation,
	}, env)
	if err != nil || len(effs) != 1 || effs[0].Kind != EffectRequestAdmitted {
		t.Fatalf("expected loopback admission, got effs=%v err=%v", effs, err)
	}

	// 2. Spoofed X-Forwarded-For: 127.0.0.1 NEVER downgrades REMOTE to LOOPBACK.
	_, _, err = Step(st, Input{
		Kind:       InputAdmitRequest,
		Origin:     OriginRemote,
		RouteClass: RouteAPIRead,
		ForwardedHeaders: map[string]string{
			"X-Forwarded-For": "127.0.0.1",
			"Forwarded":       "for=127.0.0.1",
		},
	}, env)
	if err == nil || err.Code != "ERR_UNAUTHENTICATED_REMOTE" {
		t.Fatalf("expected ERR_UNAUTHENTICATED_REMOTE on spoofed forwarded header, got %v", err)
	}

	// 3. Remote with valid bearer admitted for API_READ.
	_, effs, err = Step(st, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RouteAPIRead,
		BearerToken: "owner-secret-token",
	}, env)
	if err != nil || len(effs) != 1 || effs[0].Subject != "owner-1" {
		t.Fatalf("expected remote bearer admission, got effs=%v err=%v", effs, err)
	}

	// 4. Cross-lane bearer token rejected.
	_, _, err = Step(st, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RouteAPIRead,
		BearerToken: "secure-lane-token",
	}, env)
	if err == nil || err.Code != "ERR_CROSS_LANE_SIGNIN" {
		t.Fatalf("expected ERR_CROSS_LANE_SIGNIN, got %v", err)
	}

	// 5. Remote PTY terminal denied without AllowRemoteTerminal opt-in.
	_, _, err = Step(st, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RoutePTYTerminal,
		BearerToken: "owner-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_REMOTE_TERMINAL_DENIED" {
		t.Fatalf("expected ERR_REMOTE_TERMINAL_DENIED, got %v", err)
	}

	// 6. Remote PTY terminal allowed for owner when AllowRemoteTerminal=true, still denied for non-owner.
	stOptIn := CloneState(st)
	stOptIn.AllowRemoteTerminal = true
	_, _, err = Step(stOptIn, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RoutePTYTerminal,
		BearerToken: "member-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_REMOTE_TERMINAL_DENIED" {
		t.Fatalf("expected non-owner remote terminal denial, got %v", err)
	}
	_, _, err = Step(stOptIn, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RoutePTYTerminal,
		BearerToken: "owner-secret-token",
	}, env)
	if err != nil {
		t.Fatalf("expected owner remote terminal admission, got %v", err)
	}

	// 7. Revoking sign-in blocks subsequent remote requests without mutating original state.
	stRevoked, _, err := Step(st, Input{Kind: InputRevokeSignIn, SignInID: "si-owner"}, env)
	if err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if st.RevokedSignIns["si-owner"] {
		t.Fatalf("Step mutated caller state")
	}
	_, _, err = Step(stRevoked, Input{
		Kind:        InputAdmitRequest,
		Origin:      OriginRemote,
		RouteClass:  RouteAPIRead,
		BearerToken: "owner-secret-token",
	}, env)
	if err == nil || err.Code != "ERR_SIGNIN_REVOKED" {
		t.Fatalf("expected ERR_SIGNIN_REVOKED, got %v", err)
	}

	// 8. MayAsk trust boundary.
	if _, _, err := Step(st, Input{Kind: InputMayAsk, CallerKind: PrincipalServer}, env); err != nil {
		t.Fatalf("server MayAsk failed: %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputMayAsk, CallerKind: PrincipalPerson, CallerID: "p1", TargetCaller: "p1"}, env); err != nil {
		t.Fatalf("person self MayAsk failed: %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputMayAsk, CallerKind: PrincipalPerson, CallerID: "p1", TargetCaller: "p2"}, env); err == nil || err.Code != "ERR_MAY_ASK_DENIED" {
		t.Fatalf("expected cross-person MayAsk denial, got %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputMayAsk, CallerKind: PrincipalWorker, WorkerSession: "s1", TargetSession: "s1"}, env); err != nil {
		t.Fatalf("worker same-session MayAsk failed: %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputMayAsk, CallerKind: PrincipalWorker, WorkerSession: "s1", TargetSession: "s2"}, env); err == nil || err.Code != "ERR_MAY_ASK_DENIED" {
		t.Fatalf("expected cross-session worker MayAsk denial, got %v", err)
	}

	// 9. Invite URL fragment-only secret validation.
	if _, _, err := Step(st, Input{
		Kind:         InputValidateInviteURL,
		InviteURL:    "https://roam.example.com/invite#tok=s3cr3t",
		InviteSecret: "s3cr3t",
	}, env); err != nil {
		t.Fatalf("expected valid fragment invite URL, got %v", err)
	}
	if _, _, err := Step(st, Input{
		Kind:         InputValidateInviteURL,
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

	env := Env{NowMs: 1500}
	st := baseAuthState()

	// 1. KeyFor succeeds for readable vault, fails for unreadable vault.
	if _, _, err := Step(st, Input{Kind: InputKeyFor, VaultID: "v1"}, env); err != nil {
		t.Fatalf("expected KeyFor v1 ok, got %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputKeyFor, VaultID: "v-unknown"}, env); err == nil || err.Code != "ERR_VAULT_UNREADABLE" {
		t.Fatalf("expected ERR_VAULT_UNREADABLE, got %v", err)
	}

	// 2. Vault migration must strictly follow NONE -> PREPARING -> VERIFIED -> SWITCHED -> NONE.
	if _, _, err := Step(st, Input{Kind: InputAdvanceVaultMigration, NextStage: StageSwitched, VaultID: "v2"}, env); err == nil || err.Code != "ERR_VAULT_MIGRATION_ORDER" {
		t.Fatalf("expected ERR_VAULT_MIGRATION_ORDER on jump to SWITCHED, got %v", err)
	}
	v2FP := HashToken("vault-v2-key")
	var err *KernelError
	st, _, err = Step(st, Input{Kind: InputAdvanceVaultMigration, NextStage: StagePreparing, VaultID: "v2"}, env)
	if err != nil {
		t.Fatalf("preparing failed: %v", err)
	}
	st, _, err = Step(st, Input{Kind: InputAdvanceVaultMigration, NextStage: StageVerified}, env)
	if err != nil {
		t.Fatalf("verified failed: %v", err)
	}
	st, _, err = Step(st, Input{Kind: InputAdvanceVaultMigration, NextStage: StageSwitched, ExpectedFingerprint: v2FP}, env)
	if err != nil || st.ActiveVault != "v2" {
		t.Fatalf("switched failed: active=%q err=%v", st.ActiveVault, err)
	}
	st, _, err = Step(st, Input{Kind: InputAdvanceVaultMigration, NextStage: StageNone}, env)
	if err != nil || st.MigrationStage != StageNone {
		t.Fatalf("finalize failed: stage=%q err=%v", st.MigrationStage, err)
	}

	// 3. Strict lane isolation on credential reads.
	_, effs, err := Step(st, Input{Kind: InputReadCredential, RequestLane: LanePersonal, CredID: "cred-personal"}, env)
	if err != nil || len(effs) != 1 || effs[0].Ciphertext != "enc-personal" {
		t.Fatalf("expected same-lane credential read, got effs=%v err=%v", effs, err)
	}
	if _, _, err := Step(st, Input{Kind: InputReadCredential, RequestLane: LaneSecureMicro, CredID: "cred-personal"}, env); err == nil || err.Code != "ERR_CROSS_LANE_CREDENTIAL" {
		t.Fatalf("expected ERR_CROSS_LANE_CREDENTIAL on cross-lane request, got %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputReadCredential, RequestLane: LanePersonal, CredID: "cred-secure"}, env); err == nil || err.Code != "ERR_CROSS_LANE_CREDENTIAL" {
		t.Fatalf("expected ERR_CROSS_LANE_CREDENTIAL on cross-lane record, got %v", err)
	}

	// 4. OAuth completion requires matching principal + nonce and is single-use.
	if _, _, err := Step(st, Input{Kind: InputCompleteOAuthFlow, FlowID: "flow-1", Principal: "attacker", Nonce: "nonce-abc"}, env); err == nil || err.Code != "ERR_OAUTH_PRINCIPAL_MISMATCH" {
		t.Fatalf("expected ERR_OAUTH_PRINCIPAL_MISMATCH, got %v", err)
	}
	st, _, err = Step(st, Input{Kind: InputCompleteOAuthFlow, FlowID: "flow-1", Principal: "owner-1", Nonce: "nonce-abc"}, env)
	if err != nil {
		t.Fatalf("expected valid OAuth completion, got %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputCompleteOAuthFlow, FlowID: "flow-1", Principal: "owner-1", Nonce: "nonce-abc"}, env); err == nil || err.Code != "ERR_OAUTH_REPLAY" {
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
