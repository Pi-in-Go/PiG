// SPDX-License-Identifier: MIT

package base

import (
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
