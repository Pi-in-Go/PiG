// SPDX-License-Identifier: MIT

package base

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestResolveStartupConfig(t *testing.T) {
	t.Run("empty defaults are secure and loopback-only", func(t *testing.T) {
		for _, piCfg := range []*PiConfig{nil, {}} {
			got, err := ResolveStartupConfig(StartupConfigInput{DefaultPort: DefaultPort, PiConfig: piCfg})
			if err != nil {
				t.Fatalf("ResolveStartupConfig(%+v): %v", piCfg, err)
			}
			if got.Host != DefaultHost || got.Port != DefaultPort ||
				got.AllowRemote || got.AllowRemoteTerminal || got.AllowUserCLIExtensions ||
				got.Lane != transport.LanePersonal {
				t.Fatalf("unexpected defaults: %+v", got)
			}
		}
	})

	t.Run("honors pi.json and PIG_ROAM_LANE precedence", func(t *testing.T) {
		got, err := ResolveStartupConfig(StartupConfigInput{
			PiConfig: &PiConfig{
				Host:                   "0.0.0.0",
				Port:                   new(9123),
				AllowRemote:            new(true),
				AllowRemoteTerminal:    new(true),
				AllowUserCLIExtensions: new(true),
				Lane:                   "sandbox",
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		if got.Host != "0.0.0.0" || got.Port != 9123 ||
			!got.AllowRemote || !got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneSandbox {
			t.Fatalf("unexpected file config: %+v", got)
		}

		gotEnv, err := ResolveStartupConfig(StartupConfigInput{
			PiConfig: &PiConfig{Lane: "sandbox"},
			EnvLane:  "enterprise",
		})
		if err != nil || gotEnv.Lane != transport.LaneEnterprise {
			t.Fatalf("env override = (%+v, %v), want enterprise", gotEnv, err)
		}
	})

	t.Run("explicit false and CLI overrides win over pi.json and env", func(t *testing.T) {
		got, err := ResolveStartupConfig(StartupConfigInput{
			DefaultPort: DefaultPort,
			PiConfig: &PiConfig{
				Host:                   "0.0.0.0",
				Port:                   new(9123),
				AllowRemote:            new(true),
				AllowRemoteTerminal:    new(true),
				AllowUserCLIExtensions: new(true),
				Lane:                   "sandbox",
			},
			EnvLane: "bogus-overridden-by-flag",
			Overrides: StartupConfigOverrides{
				Host:                   "",
				HostSet:                true,
				Port:                   0,
				PortSet:                true,
				AllowRemote:            false,
				AllowRemoteSet:         true,
				AllowRemoteTerminal:    false,
				AllowRemoteTerminalSet: true,
				Lane:                   transport.LaneEnterprise,
				LaneSet:                true,
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		if got.Host != DefaultHost || got.Port != 0 ||
			got.AllowRemote || got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneEnterprise {
			t.Fatalf("unexpected overridden config: %+v", got)
		}
	})

	t.Run("invalid inputs and locked sovereign non-loopback binds fail closed", func(t *testing.T) {
		cases := []struct {
			name    string
			in      StartupConfigInput
			wantErr string
		}{
			{
				name: "invalid pi.json lane fails closed even when --lane is set",
				in: StartupConfigInput{
					PiConfig:  &PiConfig{Lane: "bogus"},
					Overrides: StartupConfigOverrides{Lane: transport.LaneEnterprise, LaneSet: true},
				},
				wantErr: "invalid lane",
			},
			{
				name:    "invalid env lane fails when --lane unset",
				in:      StartupConfigInput{EnvLane: "bogus"},
				wantErr: "invalid lane",
			},
			{
				name:    "out-of-range port fails",
				in:      StartupConfigInput{Overrides: StartupConfigOverrides{Port: 70000, PortSet: true}},
				wantErr: "invalid port",
			},
			{
				name: "sovereign rejects non-loopback plaintext bind",
				in: StartupConfigInput{
					PiConfig: &PiConfig{Host: "0.0.0.0", AllowRemote: new(true), Lane: "sovereign"},
				},
				wantErr: `rejected by lane "sovereign"`,
			},
			{
				name: "locked pi.json lane rejects env downgrade",
				in: StartupConfigInput{
					PiConfig: &PiConfig{Lane: "sovereign"},
					EnvLane:  "personal",
				},
				wantErr: `cannot override locked lane "sovereign" from pi.json`,
			},
			{
				name: "locked pi.json lane rejects CLI override downgrade",
				in: StartupConfigInput{
					PiConfig:  &PiConfig{Lane: "sovereign"},
					Overrides: StartupConfigOverrides{Lane: transport.LaneEnterprise, LaneSet: true},
				},
				wantErr: `cannot override locked lane "sovereign" from pi.json`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ResolveStartupConfig(tc.in); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
			})
		}

		// Locked sovereign on loopback succeeds from pi.json, env, and matching override.
		for _, in := range []StartupConfigInput{
			{PiConfig: &PiConfig{Lane: "sovereign"}},
			{PiConfig: &PiConfig{Lane: "sovereign"}, Overrides: StartupConfigOverrides{Lane: transport.LaneSovereign, LaneSet: true}},
			{EnvLane: "sovereign"},
			{Overrides: StartupConfigOverrides{Host: "::1", HostSet: true, Lane: transport.LaneSovereign, LaneSet: true}},
		} {
			got, err := ResolveStartupConfig(in)
			if err != nil || got.Lane != transport.LaneSovereign {
				t.Fatalf("ResolveStartupConfig(%+v) = (%+v, %v), want sovereign", in, got, err)
			}
		}
	})
}
