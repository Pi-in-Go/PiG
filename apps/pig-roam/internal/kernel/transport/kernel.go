// Package transport implements the AST-pure deterministic kernel enforcing
// 4-lane transport policy locks, single-use pairing token consumption &
// revocation, HOSTS_MAX=32 DNS-rebinding host lists, and monotonic ApplyRecord
// write coalescing.
package transport

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/reach"
)

// HostsMax is the upstream pi.public-address maximum number of configured hosts.
const HostsMax = 32

// MaxPairingTTLMs is the maximum allowed lifetime of a single-use pairing token (5 minutes).
const MaxPairingTTLMs int64 = 5 * 60 * 1000

// LaneID identifies one of the 4 isolated PiG Roam lanes.
type LaneID string

const (
	LanePersonal    LaneID = "personal"
	LaneMainstAI    LaneID = "mainstai"
	LaneGameADE     LaneID = "game-ade"
	LaneSecureMicro LaneID = "secure-micro"
)

// BackendKind identifies a pluggable transport backend.
type BackendKind string

const (
	BackendLAN    BackendKind = "lan"
	BackendProxy  BackendKind = "proxy"
	BackendTSNet  BackendKind = "tsnet"
	BackendIroh   BackendKind = "iroh"
	BackendPortal BackendKind = "portal"
)

// RelayMode controls relay selection for the iroh backend.
type RelayMode string

const (
	RelayDefault RelayMode = "default" // Public default relays (hard-blocked in secure-micro)
	RelayCustom  RelayMode = "custom"  // Self-hosted relay URLs only
	RelayNone    RelayMode = "none"    // Direct UDP/LAN only
)

// DiscoveryMode controls peer discovery for the iroh backend.
type DiscoveryMode string

const (
	DiscoveryPkarr DiscoveryMode = "pkarr" // Public DNS/pkarr (hard-blocked in secure-micro)
	DiscoveryMDNS  DiscoveryMode = "mdns"
	DiscoveryNone  DiscoveryMode = "none"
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

// Env injects deterministic clock and ID generation from the shell.
type Env struct {
	NowMs  int64
	NextID func() string
}

// BackendConfig describes a requested backend configuration.
type BackendConfig struct {
	Kind          BackendKind
	NonLoopback   bool
	TrustedLAN    bool          // Plaintext LAN opt-in (forbidden in secure-micro)
	ControlURL    string        // Self-hosted Headscale URL for tsnet
	RelayMode     RelayMode     // For iroh
	RelayURLs     []string      // Custom self-hosted relay URLs for iroh
	DiscoveryMode DiscoveryMode // For iroh
}

// PairingToken represents a single-use, hashed pairing token.
type PairingToken struct {
	TokenID     string
	TokenHash   string // 64-hex SHA-256
	MaxRole     string // "viewer" | "editor" | "admin" | "owner-device"
	ExpiresAtMs int64
	Used        bool
}

// AuthorizedPeer represents a cryptographically paired peer.
type AuthorizedPeer struct {
	Subject   string
	Provider  BackendKind
	Role      string
	Revoked   bool
	RevokedAt int64
}

// State is the deterministic state snapshot for the transport kernel.
type State struct {
	Lane            LaneID
	PolicyLocked    bool
	AllowedBackends map[BackendKind]bool
	AuthEnabled     bool
	HasOwner        bool

	ActiveBackends  map[BackendKind]BackendConfig
	AllowedHosts    []string // Max HostsMax (32) lowercase RFC-1123 host[:port]
	PairingTokens   map[string]PairingToken
	AuthorizedPeers map[string]AuthorizedPeer

	// ApplyRecords monotonic sequence & write coalescing (ChordSyncApplyOrdering)
	NextSeq      int64
	PublishedSeq int64
	DiskSeq      int64
	PendingWrite int64 // 0 means NONE
}

// CloneState returns a deep copy of State so Step never mutates its input.
func CloneState(s State) State {
	out := s
	if s.AllowedBackends != nil {
		out.AllowedBackends = maps.Clone(s.AllowedBackends)
	} else {
		out.AllowedBackends = make(map[BackendKind]bool)
	}
	if s.ActiveBackends != nil {
		out.ActiveBackends = make(map[BackendKind]BackendConfig, len(s.ActiveBackends))
		for k, v := range s.ActiveBackends {
			v.RelayURLs = slices.Clone(v.RelayURLs)
			out.ActiveBackends[k] = v
		}
	} else {
		out.ActiveBackends = make(map[BackendKind]BackendConfig)
	}
	out.AllowedHosts = slices.Clone(s.AllowedHosts)
	if s.PairingTokens != nil {
		out.PairingTokens = maps.Clone(s.PairingTokens)
	} else {
		out.PairingTokens = make(map[string]PairingToken)
	}
	if s.AuthorizedPeers != nil {
		out.AuthorizedPeers = maps.Clone(s.AuthorizedPeers)
	} else {
		out.AuthorizedPeers = make(map[string]AuthorizedPeer)
	}
	return out
}

// InputKind discriminates tagged transport kernel inputs.
type InputKind string

const (
	InputConfigureBackend   InputKind = "configure_backend"
	InputUpdateHosts        InputKind = "update_hosts"
	InputAdmitHostHeader    InputKind = "admit_host_header"
	InputMintPairingToken   InputKind = "mint_pairing_token"
	InputRedeemPairingToken InputKind = "redeem_pairing_token"
	InputRevokePeer         InputKind = "revoke_peer"
	InputRecordApply        InputKind = "record_apply"
	InputFlushApplyDisk     InputKind = "flush_apply_disk"
)

// Input is the tagged union of commands accepted by Step.
type Input struct {
	Kind InputKind

	// ConfigureBackend
	Backend BackendConfig

	// UpdateHosts (atomic add/remove)
	AddHosts    []string
	RemoveHosts []string

	// AdmitHostHeader
	HostHeader string

	// MintPairingToken / RedeemPairingToken
	TokenID     string
	RawToken    string
	MaxRole     string
	TTLMs       int64
	PeerSubject string
	Provider    BackendKind
}

// EffectKind discriminates pure intent records emitted by Step.
type EffectKind string

const (
	EffectBackendConfigured    EffectKind = "backend_configured"
	EffectHostsUpdated         EffectKind = "hosts_updated"
	EffectHostAdmitted         EffectKind = "host_admitted"
	EffectPairingTokenMinted   EffectKind = "pairing_token_minted"
	EffectPeerAuthorized       EffectKind = "peer_authorized"
	EffectClosePeerConnections EffectKind = "close_peer_connections"
	EffectApplyRecorded        EffectKind = "apply_recorded"
	EffectApplyFlushed         EffectKind = "apply_flushed"
)

// Effect is a pure intent record executed by the imperative shell.
type Effect struct {
	Kind    EffectKind
	Backend BackendKind
	Subject string
	TokenID string
	Seq     int64
}

// HashToken computes the 64-char hex SHA-256 of a pairing token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

var rfc1123HostRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*(?::[0-9]{1,5})?$`)

// IsValidPublicHost checks lowercase RFC-1123 hostname with optional :port.
func IsValidPublicHost(h string) bool {
	if h == "" || len(h) > 259 {
		return false
	}
	return rfc1123HostRe.MatchString(h)
}

// IsLoopbackHostHeader reports whether a Host header targets loopback.
func IsLoopbackHostHeader(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || strings.HasPrefix(h, "localhost:") {
		return true
	}
	if h == "127.0.0.1" || strings.HasPrefix(h, "127.0.0.1:") {
		return true
	}
	if h == "[::1]" || strings.HasPrefix(h, "[::1]:") || h == "::1" {
		return true
	}
	return false
}

// Step executes one deterministic transport kernel transition.
func Step(state State, input Input, env Env) (State, []Effect, *KernelError) {
	next := CloneState(state)

	switch input.Kind {
	case InputConfigureBackend:
		return stepConfigureBackend(next, input.Backend)
	case InputUpdateHosts:
		return stepUpdateHosts(next, input.AddHosts, input.RemoveHosts)
	case InputAdmitHostHeader:
		return stepAdmitHostHeader(next, input.HostHeader)
	case InputMintPairingToken:
		return stepMintPairingToken(next, input, env)
	case InputRedeemPairingToken:
		return stepRedeemPairingToken(next, input, env)
	case InputRevokePeer:
		return stepRevokePeer(next, input, env)
	case InputRecordApply:
		return stepRecordApply(next)
	case InputFlushApplyDisk:
		return stepFlushApplyDisk(next)
	default:
		reach.Sometimes("transport.step.unknown_input")
		return state, nil, kernelErr("ERR_UNKNOWN_INPUT", string(input.Kind))
	}
}

func stepConfigureBackend(state State, cfg BackendConfig) (State, []Effect, *KernelError) {
	// Zero anonymous non-loopback rule: remote backends or non-loopback bind
	// require AuthEnabled and at least one Owner.
	isRemote := cfg.NonLoopback ||
		cfg.Kind == BackendTSNet ||
		cfg.Kind == BackendIroh ||
		cfg.Kind == BackendPortal
	if isRemote && (!state.AuthEnabled || !state.HasOwner) {
		reach.Sometimes("transport.backend.non_loopback_no_auth_deny")
		return state, nil, kernelErr("ERR_NON_LOOPBACK_REQUIRES_AUTH", "remote or non-loopback transport requires auth and an owner")
	}

	// Hard-coded sovereign invariants for LaneSecureMicro (cannot be bypassed).
	if state.Lane == LaneSecureMicro {
		switch cfg.Kind {
		case BackendPortal:
			reach.Sometimes("transport.secure_micro.portal_hard_block")
			return state, nil, kernelErr("ERR_POLICY_LOCKED", "portal backend is hard-blocked in secure-micro lane")
		case BackendIroh:
			if cfg.RelayMode == "" || cfg.RelayMode == RelayDefault {
				reach.Sometimes("transport.secure_micro.public_relay_hard_block")
				return state, nil, kernelErr("ERR_SECURE_MICRO_PUBLIC_RELAY", "public default relays are hard-blocked in secure-micro lane")
			}
			if cfg.RelayMode == RelayCustom && len(cfg.RelayURLs) == 0 {
				reach.Sometimes("transport.secure_micro.empty_custom_relay_deny")
				return state, nil, kernelErr("ERR_SECURE_MICRO_PUBLIC_RELAY", "custom relay mode requires explicit self-hosted relay URLs")
			}
			if cfg.DiscoveryMode == DiscoveryPkarr {
				reach.Sometimes("transport.secure_micro.pkarr_hard_block")
				return state, nil, kernelErr("ERR_SECURE_MICRO_PUBLIC_RELAY", "public pkarr discovery is hard-blocked in secure-micro lane")
			}
		case BackendLAN:
			if cfg.TrustedLAN {
				reach.Sometimes("transport.secure_micro.plaintext_lan_hard_block")
				return state, nil, kernelErr("ERR_SECURE_MICRO_PLAINTEXT_LAN", "plaintext trusted_lan is forbidden in secure-micro lane")
			}
		case BackendTSNet:
			if strings.TrimSpace(cfg.ControlURL) == "" {
				reach.Sometimes("transport.secure_micro.saas_tsnet_hard_block")
				return state, nil, kernelErr("ERR_SECURE_MICRO_SAAS_TSNET", "tsnet in secure-micro requires a self-hosted Headscale control_url")
			}
		}
	}

	// General policy lock enforcement for any lane.
	if state.PolicyLocked && !state.AllowedBackends[cfg.Kind] {
		reach.Sometimes("transport.backend.policy_locked_deny")
		return state, nil, kernelErr("ERR_POLICY_LOCKED", fmt.Sprintf("backend %q is not allowed under locked lane policy", cfg.Kind))
	}

	cfg.RelayURLs = slices.Clone(cfg.RelayURLs)
	state.ActiveBackends[cfg.Kind] = cfg
	reach.Hit("transport.backend.configured_ok")
	return state, []Effect{{Kind: EffectBackendConfigured, Backend: cfg.Kind}}, nil
}

func stepUpdateHosts(state State, addHosts, removeHosts []string) (State, []Effect, *KernelError) {
	removeSet := make(map[string]bool, len(removeHosts))
	for _, h := range removeHosts {
		removeSet[h] = true
	}

	var updated []string
	seen := make(map[string]bool, len(state.AllowedHosts)+len(addHosts))
	for _, h := range state.AllowedHosts {
		if removeSet[h] {
			continue
		}
		if !seen[h] {
			seen[h] = true
			updated = append(updated, h)
		}
	}

	for _, h := range addHosts {
		if !IsValidPublicHost(h) {
			reach.Sometimes("transport.hosts.invalid_host_deny")
			return state, nil, kernelErr("ERR_INVALID_HOST", h)
		}
		if !seen[h] {
			seen[h] = true
			updated = append(updated, h)
		}
	}

	if len(updated) > HostsMax {
		reach.Sometimes("transport.hosts.max_exceeded_deny")
		return state, nil, kernelErr("ERR_HOSTS_MAX_EXCEEDED", fmt.Sprintf("host count %d exceeds HOSTS_MAX=%d", len(updated), HostsMax))
	}

	state.AllowedHosts = updated
	reach.Hit("transport.hosts.updated_ok")
	return state, []Effect{{Kind: EffectHostsUpdated}}, nil
}

func stepAdmitHostHeader(state State, hostHeader string) (State, []Effect, *KernelError) {
	if IsLoopbackHostHeader(hostHeader) {
		reach.Hit("transport.host_header.loopback_allow")
		return state, []Effect{{Kind: EffectHostAdmitted, Subject: hostHeader}}, nil
	}
	norm := strings.ToLower(strings.TrimSpace(hostHeader))
	if slices.Contains(state.AllowedHosts, norm) {
		reach.Hit("transport.host_header.allowlist_allow")
		return state, []Effect{{Kind: EffectHostAdmitted, Subject: norm}}, nil
	}
	reach.Sometimes("transport.host_header.dns_rebinding_deny")
	return state, nil, kernelErr("ERR_HOST_NOT_ALLOWED", hostHeader)
}

func stepMintPairingToken(state State, input Input, env Env) (State, []Effect, *KernelError) {
	if input.RawToken == "" || input.MaxRole == "" {
		reach.Sometimes("transport.pair.mint_invalid_args_deny")
		return state, nil, kernelErr("ERR_PAIR_INVALID", "raw token and max role are required")
	}
	if input.TTLMs <= 0 || input.TTLMs > MaxPairingTTLMs {
		reach.Sometimes("transport.pair.mint_ttl_deny")
		return state, nil, kernelErr("ERR_PAIR_TTL_INVALID", fmt.Sprintf("ttl %dms must be in (0, %d]", input.TTLMs, MaxPairingTTLMs))
	}
	id := input.TokenID
	if id == "" && env.NextID != nil {
		id = env.NextID()
	}
	if id == "" {
		reach.Sometimes("transport.pair.mint_missing_id_deny")
		return state, nil, kernelErr("ERR_PAIR_INVALID", "token ID is required")
	}

	state.PairingTokens[id] = PairingToken{
		TokenID:     id,
		TokenHash:   HashToken(input.RawToken),
		MaxRole:     input.MaxRole,
		ExpiresAtMs: env.NowMs + input.TTLMs,
		Used:        false,
	}
	reach.Hit("transport.pair.mint_ok")
	return state, []Effect{{Kind: EffectPairingTokenMinted, TokenID: id}}, nil
}

func stepRedeemPairingToken(state State, input Input, env Env) (State, []Effect, *KernelError) {
	tok, ok := state.PairingTokens[input.TokenID]
	if !ok {
		reach.Sometimes("transport.pair.redeem_not_found_deny")
		return state, nil, kernelErr("ERR_PAIR_TOKEN_NOT_FOUND", input.TokenID)
	}
	if tok.Used {
		reach.Sometimes("transport.pair.redeem_replay_deny")
		return state, nil, kernelErr("ERR_PAIR_TOKEN_USED", input.TokenID)
	}
	if env.NowMs > tok.ExpiresAtMs {
		reach.Sometimes("transport.pair.redeem_expired_deny")
		return state, nil, kernelErr("ERR_PAIR_TOKEN_EXPIRED", input.TokenID)
	}
	gotHash := HashToken(input.RawToken)
	if subtle.ConstantTimeCompare([]byte(tok.TokenHash), []byte(gotHash)) != 1 {
		reach.Sometimes("transport.pair.redeem_hash_mismatch_deny")
		return state, nil, kernelErr("ERR_PAIR_TOKEN_INVALID", input.TokenID)
	}
	if input.PeerSubject == "" {
		reach.Sometimes("transport.pair.redeem_empty_subject_deny")
		return state, nil, kernelErr("ERR_PAIR_INVALID", "peer subject is required")
	}

	tok.Used = true
	state.PairingTokens[input.TokenID] = tok
	state.AuthorizedPeers[input.PeerSubject] = AuthorizedPeer{
		Subject:  input.PeerSubject,
		Provider: input.Provider,
		Role:     tok.MaxRole,
		Revoked:  false,
	}
	reach.Hit("transport.pair.redeem_ok")
	return state, []Effect{{
		Kind:    EffectPeerAuthorized,
		Backend: input.Provider,
		Subject: input.PeerSubject,
		TokenID: input.TokenID,
	}}, nil
}

func stepRevokePeer(state State, input Input, env Env) (State, []Effect, *KernelError) {
	if input.PeerSubject == "" {
		reach.Sometimes("transport.peer.revoke_empty_subject_deny")
		return state, nil, kernelErr("ERR_PEER_INVALID", "peer subject is required")
	}
	peer, ok := state.AuthorizedPeers[input.PeerSubject]
	if !ok {
		peer = AuthorizedPeer{Subject: input.PeerSubject}
	}
	peer.Revoked = true
	peer.RevokedAt = env.NowMs
	state.AuthorizedPeers[input.PeerSubject] = peer
	reach.Hit("transport.peer.revoke_ok")
	return state, []Effect{{
		Kind:    EffectClosePeerConnections,
		Backend: peer.Provider,
		Subject: input.PeerSubject,
	}}, nil
}

func stepRecordApply(state State) (State, []Effect, *KernelError) {
	if state.NextSeq < 1 {
		state.NextSeq = 1
	}
	seq := state.NextSeq
	state.NextSeq = seq + 1
	state.PublishedSeq = seq
	// SkipStaleDiskWrite: coalescing pendingWrite directly to the latest seq.
	state.PendingWrite = seq
	reach.Hit("transport.apply.record_ok")
	return state, []Effect{{Kind: EffectApplyRecorded, Seq: seq}}, nil
}

func stepFlushApplyDisk(state State) (State, []Effect, *KernelError) {
	if state.PendingWrite == 0 {
		reach.Sometimes("transport.apply.flush_noop")
		return state, nil, nil
	}
	if state.PendingWrite < state.DiskSeq {
		reach.Sometimes("transport.apply.flush_regression_deny")
		return state, nil, kernelErr("ERR_APPLY_SEQ_REGRESSION", fmt.Sprintf("pending %d < disk %d", state.PendingWrite, state.DiskSeq))
	}
	seq := state.PendingWrite
	state.DiskSeq = seq
	state.PendingWrite = 0
	reach.Hit("transport.apply.flush_ok")
	return state, []Effect{{Kind: EffectApplyFlushed, Seq: seq}}, nil
}
