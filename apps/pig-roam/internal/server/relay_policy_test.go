// SPDX-License-Identifier: MIT

package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

// A locked lane and the host must both grant a registration. Enumerate their
// independent decisions, including an omitted set versus an explicitly disabled set.
func TestRelayPolicyIntersection(t *testing.T) {
	kinds := []string{"iroh", "lan", "proxy", "tsnet", "portal", "custom"}
	providers := []string{"first", "second"}
	// -1 omits the dimension; 0 supplies a map in which every entry is disabled.
	config := func(keys []string, mask int) map[string]bool {
		if mask < 0 {
			return nil
		}
		m := make(map[string]bool, len(keys))
		for i, key := range keys {
			m[" "+strings.ToUpper(key)+" "] = mask&(1<<i) != 0
		}
		return m
	}
	for _, lane := range []transport.Lane{transport.LanePersonal, transport.LaneSovereign} {
		for km := -1; km < 1<<len(kinds); km++ {
			for pm := -1; pm < 1<<len(providers); pm++ {
				var srv Server
				host := platform.RelayPolicy{PolicyLocked: true, AllowedKinds: config(kinds, km), AllowedProviders: config(providers, pm)}
				if err := srv.initV2Transport(Config{Lane: lane, PlatformRelayPolicy: host}); err != nil {
					t.Fatal(err)
				}
				for i, kind := range kinds {
					for j, provider := range providers {
						lanePermits := lane == transport.LanePersonal || (kind != "portal" && kind != "custom")
						configured := lane == transport.LaneSovereign || km >= 0 || pm >= 0
						want := configured && lanePermits && km&(1<<i) != 0 && pm&(1<<j) != 0
						id := kind + "-" + provider
						registry := srv.PlatformRegistries().Relays
						err := registry.Register(platform.Relay{ID: id, Kind: kind, ProviderPlugin: provider, BaseURL: "https://relay.example"})
						_, stored := registry.Get(id)
						if stored != want || (want && err != nil) || (!want && !errors.Is(err, platform.ErrPolicyLocked)) {
							t.Fatalf("lane=%s kinds=%d providers=%d relay=%s: stored=%t error=%v want allowed=%t", lane, km, pm, id, stored, err, want)
						}
					}
				}
			}
		}
	}
}
