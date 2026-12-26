package transport

import (
	"fmt"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/reach"
)

func TestSecureMicroPolicyLocks(t *testing.T) {
	tr := reach.Enable()
	defer reach.Disable()

	env := Env{NowMs: 1000}
	st := State{
		Lane:         LaneSecureMicro,
		PolicyLocked: true,
		AllowedBackends: map[BackendKind]bool{
			BackendProxy: true,
			BackendLAN:   true,
			BackendIroh:  true,
			BackendTSNet: true,
		},
		AuthEnabled: true,
		HasOwner:    true,
	}

	// 1. Portal is hard-blocked in secure-micro.
	_, _, err := Step(st, Input{
		Kind:    InputConfigureBackend,
		Backend: BackendConfig{Kind: BackendPortal},
	}, env)
	if err == nil || err.Code != "ERR_POLICY_LOCKED" {
		t.Fatalf("expected ERR_POLICY_LOCKED for portal in secure-micro, got %v", err)
	}

	// 2. Iroh with public default relay is hard-blocked in secure-micro.
	_, _, err = Step(st, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind:          BackendIroh,
			RelayMode:     RelayDefault,
			DiscoveryMode: DiscoveryNone,
		},
	}, env)
	if err == nil || err.Code != "ERR_SECURE_MICRO_PUBLIC_RELAY" {
		t.Fatalf("expected ERR_SECURE_MICRO_PUBLIC_RELAY, got %v", err)
	}

	// 3. Iroh with pkarr discovery is hard-blocked in secure-micro.
	_, _, err = Step(st, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind:          BackendIroh,
			RelayMode:     RelayCustom,
			RelayURLs:     []string{"https://relay.corp.internal"},
			DiscoveryMode: DiscoveryPkarr,
		},
	}, env)
	if err == nil || err.Code != "ERR_SECURE_MICRO_PUBLIC_RELAY" {
		t.Fatalf("expected ERR_SECURE_MICRO_PUBLIC_RELAY for pkarr, got %v", err)
	}

	// 4. Iroh with custom self-hosted relay and no public discovery succeeds.
	st, _, err = Step(st, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind:          BackendIroh,
			RelayMode:     RelayCustom,
			RelayURLs:     []string{"https://relay.corp.internal"},
			DiscoveryMode: DiscoveryNone,
		},
	}, env)
	if err != nil {
		t.Fatalf("expected custom self-hosted iroh in secure-micro to succeed, got %v", err)
	}

	// 5. Plaintext trusted_lan is forbidden in secure-micro.
	_, _, err = Step(st, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind:        BackendLAN,
			NonLoopback: true,
			TrustedLAN:  true,
		},
	}, env)
	if err == nil || err.Code != "ERR_SECURE_MICRO_PLAINTEXT_LAN" {
		t.Fatalf("expected ERR_SECURE_MICRO_PLAINTEXT_LAN, got %v", err)
	}

	// 6. tsnet without self-hosted Headscale control_url is forbidden in secure-micro.
	_, _, err = Step(st, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind: BackendTSNet,
		},
	}, env)
	if err == nil || err.Code != "ERR_SECURE_MICRO_SAAS_TSNET" {
		t.Fatalf("expected ERR_SECURE_MICRO_SAAS_TSNET, got %v", err)
	}

	// 7. Non-loopback without auth is refused.
	stNoAuth := CloneState(st)
	stNoAuth.AuthEnabled = false
	_, _, err = Step(stNoAuth, Input{
		Kind: InputConfigureBackend,
		Backend: BackendConfig{
			Kind:        BackendProxy,
			NonLoopback: true,
		},
	}, env)
	if err == nil || err.Code != "ERR_NON_LOOPBACK_REQUIRES_AUTH" {
		t.Fatalf("expected ERR_NON_LOOPBACK_REQUIRES_AUTH, got %v", err)
	}

	missing := tr.Missing([]string{
		"transport.secure_micro.portal_hard_block",
		"transport.secure_micro.public_relay_hard_block",
		"transport.secure_micro.pkarr_hard_block",
		"transport.secure_micro.plaintext_lan_hard_block",
		"transport.secure_micro.saas_tsnet_hard_block",
		"transport.backend.non_loopback_no_auth_deny",
		"transport.backend.configured_ok",
	})
	if len(missing) > 0 {
		t.Fatalf("unreached secure-micro checkpoints: %v", missing)
	}
}

func TestPairingSingleUseRevocationAndHostsMax(t *testing.T) {
	tr := reach.Enable()
	defer reach.Disable()

	env := Env{NowMs: 10_000}
	st := State{
		Lane:        LanePersonal,
		AuthEnabled: true,
		HasOwner:    true,
	}

	// 1. Mint single-use pairing token (TTL > 5m rejected).
	_, _, err := Step(st, Input{
		Kind:     InputMintPairingToken,
		TokenID:  "tok-too-long",
		RawToken: "raw-secret",
		MaxRole:  "editor",
		TTLMs:    MaxPairingTTLMs + 1,
	}, env)
	if err == nil || err.Code != "ERR_PAIR_TTL_INVALID" {
		t.Fatalf("expected ERR_PAIR_TTL_INVALID, got %v", err)
	}

	st, _, err = Step(st, Input{
		Kind:     InputMintPairingToken,
		TokenID:  "tok-1",
		RawToken: "raw-secret-256bit",
		MaxRole:  "editor",
		TTLMs:    60_000,
	}, env)
	if err != nil {
		t.Fatalf("mint failed: %v", err)
	}

	// 2. Redeem once -> succeeds; replay -> ERR_PAIR_TOKEN_USED.
	st, effs, err := Step(st, Input{
		Kind:        InputRedeemPairingToken,
		TokenID:     "tok-1",
		RawToken:    "raw-secret-256bit",
		PeerSubject: "ed25519:peerA",
		Provider:    BackendIroh,
	}, Env{NowMs: 20_000})
	if err != nil || len(effs) != 1 || effs[0].Kind != EffectPeerAuthorized {
		t.Fatalf("redeem failed: effs=%v err=%v", effs, err)
	}
	_, _, err = Step(st, Input{
		Kind:        InputRedeemPairingToken,
		TokenID:     "tok-1",
		RawToken:    "raw-secret-256bit",
		PeerSubject: "ed25519:peerB",
		Provider:    BackendIroh,
	}, Env{NowMs: 21_000})
	if err == nil || err.Code != "ERR_PAIR_TOKEN_USED" {
		t.Fatalf("expected ERR_PAIR_TOKEN_USED on replay, got %v", err)
	}

	// 3. Revoke peer emits immediate connection teardown effect.
	st, effs, err = Step(st, Input{
		Kind:        InputRevokePeer,
		PeerSubject: "ed25519:peerA",
	}, Env{NowMs: 22_000})
	if err != nil || len(effs) != 1 || effs[0].Kind != EffectClosePeerConnections {
		t.Fatalf("revoke peer failed: effs=%v err=%v", effs, err)
	}
	if !st.AuthorizedPeers["ed25519:peerA"].Revoked {
		t.Fatalf("expected peerA marked revoked")
	}

	// 4. HOSTS_MAX = 32 enforced; 33rd host rejected.
	hosts32 := make([]string, HostsMax)
	for i := range HostsMax {
		hosts32[i] = fmt.Sprintf("host-%02d.example.com", i)
	}
	st, _, err = Step(st, Input{Kind: InputUpdateHosts, AddHosts: hosts32}, env)
	if err != nil || len(st.AllowedHosts) != HostsMax {
		t.Fatalf("expected 32 hosts accepted, len=%d err=%v", len(st.AllowedHosts), err)
	}
	_, _, err = Step(st, Input{Kind: InputUpdateHosts, AddHosts: []string{"host-33.example.com"}}, env)
	if err == nil || err.Code != "ERR_HOSTS_MAX_EXCEEDED" {
		t.Fatalf("expected ERR_HOSTS_MAX_EXCEEDED on 33rd host, got %v", err)
	}

	// 5. DNS-rebinding Host header guard.
	if _, _, err := Step(st, Input{Kind: InputAdmitHostHeader, HostHeader: "127.0.0.1:8080"}, env); err != nil {
		t.Fatalf("loopback host should be admitted: %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputAdmitHostHeader, HostHeader: "host-00.example.com"}, env); err != nil {
		t.Fatalf("allowlisted host should be admitted: %v", err)
	}
	if _, _, err := Step(st, Input{Kind: InputAdmitHostHeader, HostHeader: "evil.attacker.test"}, env); err == nil || err.Code != "ERR_HOST_NOT_ALLOWED" {
		t.Fatalf("expected ERR_HOST_NOT_ALLOWED, got %v", err)
	}

	// 6. Monotonic ApplyRecords + stale disk write skip.
	st, _, err = Step(st, Input{Kind: InputRecordApply}, env)
	if err != nil || st.PublishedSeq != 1 || st.PendingWrite != 1 {
		t.Fatalf("record apply 1 failed: %+v %v", st, err)
	}
	st, _, err = Step(st, Input{Kind: InputRecordApply}, env)
	if err != nil || st.PublishedSeq != 2 || st.PendingWrite != 2 {
		t.Fatalf("record apply 2 failed: %+v %v", st, err)
	}
	st, _, err = Step(st, Input{Kind: InputFlushApplyDisk}, env)
	if err != nil || st.DiskSeq != 2 || st.PendingWrite != 0 {
		t.Fatalf("flush apply failed: %+v %v", st, err)
	}

	missing := tr.Missing([]string{
		"transport.pair.mint_ttl_deny",
		"transport.pair.mint_ok",
		"transport.pair.redeem_ok",
		"transport.pair.redeem_replay_deny",
		"transport.peer.revoke_ok",
		"transport.hosts.updated_ok",
		"transport.hosts.max_exceeded_deny",
		"transport.host_header.dns_rebinding_deny",
		"transport.apply.record_ok",
		"transport.apply.flush_ok",
	})
	if len(missing) > 0 {
		t.Fatalf("unreached transport checkpoints: %v", missing)
	}
}
