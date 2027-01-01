// SPDX-License-Identifier: MIT

package base

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

// DefaultHost is the secure loopback-only bind host when neither pi.json nor
// explicit CLI flags specify a host.
const DefaultHost = "127.0.0.1"

// StartupConfigOverrides carries explicit caller overrides (such as CLI flags
// explicitly supplied on the command line and tracked via flag.FlagSet.Visit).
type StartupConfigOverrides struct {
	Host                   string
	HostSet                bool
	Port                   int
	PortSet                bool
	AllowRemote            bool
	AllowRemoteSet         bool
	AllowRemoteTerminal    bool
	AllowRemoteTerminalSet bool
	Lane                   transport.Lane
	LaneSet                bool
}

// StartupConfigInput holds every input to ResolveStartupConfig.
//
// Precedence from lowest to highest:
//  1. Secure defaults (Host: 127.0.0.1, Port: DefaultPort, AllowRemote: false,
//     AllowRemoteTerminal: false, AllowUserCLIExtensions: false, Lane: personal)
//  2. Persisted pi.json (PiConfig)
//  3. Environment variable PIG_ROAM_LANE (EnvLane, for Lane only)
//  4. Explicit CLI flag overrides (Overrides)
type StartupConfigInput struct {
	DefaultPort int
	PiConfig    *PiConfig
	EnvLane     string
	Overrides   StartupConfigOverrides
}

// ResolvedStartupConfig is the validated network, policy, and startup
// configuration shared by the server CLI and desktop host.
type ResolvedStartupConfig struct {
	Host                   string
	Port                   int
	AllowRemote            bool
	AllowRemoteTerminal    bool
	AllowUserCLIExtensions bool
	Lane                   transport.Lane
	ActiveTransports       []transport.BackendKind
}

// ResolveStartupConfig merges secure defaults, pi.json, PIG_ROAM_LANE, and
// explicit caller overrides into one startup configuration and enforces lane
// policy invariants. Callers enforce bind-host policy via server.ValidateBind.
func ResolveStartupConfig(in StartupConfigInput) (ResolvedStartupConfig, error) {
	out := ResolvedStartupConfig{
		Host: DefaultHost,
		Port: in.DefaultPort,
		Lane: transport.LanePersonal,
	}

	var lockedFileLane transport.Lane
	if in.PiConfig != nil {
		if h := strings.TrimSpace(in.PiConfig.Host); h != "" {
			out.Host = h
		}
		if in.PiConfig.Port != nil {
			out.Port = *in.PiConfig.Port
		}
		if in.PiConfig.AllowRemote != nil {
			out.AllowRemote = *in.PiConfig.AllowRemote
		}
		if in.PiConfig.AllowRemoteTerminal != nil {
			out.AllowRemoteTerminal = *in.PiConfig.AllowRemoteTerminal
		}
		if in.PiConfig.AllowUserCLIExtensions != nil {
			out.AllowUserCLIExtensions = *in.PiConfig.AllowUserCLIExtensions
		}
		if rawLane := strings.TrimSpace(in.PiConfig.Lane); rawLane != "" {
			lane, err := transport.ParseLane(rawLane)
			if err != nil {
				return ResolvedStartupConfig{}, err
			}
			out.Lane = lane
			if transport.DefaultLanePolicy(lane).Locked {
				lockedFileLane = lane
			}
		}
		activeTransports, err := parsePiConfigActiveTransports(in.PiConfig.Transport)
		if err != nil {
			return ResolvedStartupConfig{}, err
		}
		out.ActiveTransports = activeTransports
	}

	if !in.Overrides.LaneSet {
		if rawEnvLane := strings.TrimSpace(in.EnvLane); rawEnvLane != "" {
			lane, err := transport.ParseLane(rawEnvLane)
			if err != nil {
				return ResolvedStartupConfig{}, err
			}
			if lockedFileLane != "" && lane != lockedFileLane {
				return ResolvedStartupConfig{}, fmt.Errorf("cannot override locked lane %q from pi.json with %q", lockedFileLane, lane)
			}
			out.Lane = lane
		}
	}

	if in.Overrides.HostSet {
		h := strings.TrimSpace(in.Overrides.Host)
		if h == "" {
			h = DefaultHost
		}
		out.Host = h
	}
	if in.Overrides.PortSet {
		out.Port = in.Overrides.Port
	}
	if in.Overrides.AllowRemoteSet {
		out.AllowRemote = in.Overrides.AllowRemote
	}
	if in.Overrides.AllowRemoteTerminalSet {
		out.AllowRemoteTerminal = in.Overrides.AllowRemoteTerminal
	}
	if in.Overrides.LaneSet {
		lane := in.Overrides.Lane
		if lane == "" {
			lane = transport.LanePersonal
		}
		if lockedFileLane != "" && lane != lockedFileLane {
			return ResolvedStartupConfig{}, fmt.Errorf("cannot override locked lane %q from pi.json with %q", lockedFileLane, lane)
		}
		out.Lane = lane
	}

	if out.Port < 0 || out.Port > 65535 {
		return ResolvedStartupConfig{}, fmt.Errorf("invalid port %d (expected 0-65535)", out.Port)
	}
	if !transport.IsLoopbackHost(out.Host) {
		policy := transport.DefaultLanePolicy(out.Lane)
		if err := policy.ValidateBackend(transport.BackendLAN, transport.BackendConfig{
			Lane:        out.Lane,
			BindHost:    out.Host,
			TrustedLAN:  true,
			TLSRequired: false,
		}); err != nil {
			return ResolvedStartupConfig{}, fmt.Errorf("non-loopback bind %q rejected by lane %q: %w", out.Host, out.Lane, err)
		}
	}

	return out, nil
}

func parsePiConfigActiveTransports(raw json.RawMessage) ([]transport.BackendKind, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, errors.New(`invalid pi.json "transport": must be a JSON object`)
	}
	rawActive, hasActive := obj["active"]
	if !hasActive {
		return nil, nil
	}
	activeTrimmed := bytes.TrimSpace(rawActive)
	if len(activeTrimmed) == 0 || bytes.Equal(activeTrimmed, []byte("null")) {
		return nil, nil
	}

	var rawItems []json.RawMessage
	if err := json.Unmarshal(activeTrimmed, &rawItems); err != nil {
		return nil, errors.New(`invalid pi.json "transport.active": must be an array of transport names`)
	}
	if len(rawItems) == 0 {
		return nil, nil
	}

	seen := make(map[transport.BackendKind]struct{}, len(rawItems))
	out := make([]transport.BackendKind, 0, len(rawItems))
	for i, rawItem := range rawItems {
		item := bytes.TrimSpace(rawItem)
		if len(item) == 0 || bytes.Equal(item, []byte("null")) {
			return nil, fmt.Errorf(`invalid pi.json "transport.active"[%d]: must be a non-empty transport name`, i)
		}
		var name string
		if err := json.Unmarshal(item, &name); err != nil {
			return nil, fmt.Errorf(`invalid pi.json "transport.active"[%d]: must be a string`, i)
		}
		kind, err := parseTransportBackendKind(name)
		if err != nil {
			return nil, fmt.Errorf(`invalid pi.json "transport.active"[%d]: %w`, i, err)
		}
		if _, dup := seen[kind]; dup {
			return nil, fmt.Errorf(`duplicate transport %q in pi.json "transport.active"`, kind)
		}
		seen[kind] = struct{}{}
		out = append(out, kind)
	}
	return out, nil
}

func parseTransportBackendKind(raw string) (transport.BackendKind, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return "", errors.New("transport name must not be empty")
	}
	switch transport.BackendKind(norm) {
	case transport.BackendLAN,
		transport.BackendProxy,
		transport.BackendTSNet,
		transport.BackendIroh,
		transport.BackendPortal:
		return transport.BackendKind(norm), nil
	default:
		return "", fmt.Errorf("unknown transport %q (expected lan, proxy, tsnet, iroh, or portal)", raw)
	}
}
