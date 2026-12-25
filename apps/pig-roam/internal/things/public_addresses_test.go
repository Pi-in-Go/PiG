// SPDX-License-Identifier: MIT

package things

import (
	"testing"
)

func TestPublicAddresses(t *testing.T) {
	const invitePath = "/_p4/sign-in/invite/"
	const token = "11111111-2222-3333-4444-555555555555.secret_tok"

	relayed := PublicAddress{
		Kind:    PublicAddressRelay,
		Base:    "https://relay.test/pi/example/server/",
		JoinURL: "https://relay.test/j/abc/",
	}
	hosted := PublicAddress{
		Kind:   PublicAddressHost,
		Origin: "https://pi.example.test/",
	}

	t.Run("relay alone starts invite at joinUrl with token in path and withdraws cleanly", func(t *testing.T) {
		reg := NewPublicAddressRegistry(nil)
		var observed []PublicBase
		unsub := reg.Subscribe(func(b PublicBase) { observed = append(observed, b) })
		defer unsub()

		if err := reg.Set("test-relay", &relayed); err != nil {
			t.Fatalf("Set relay: %v", err)
		}
		if got := reg.InviteURL(invitePath, token); got != "https://relay.test/j/abc/"+token {
			t.Fatalf("InviteURL = %q, want relay joinUrl + token", got)
		}
		base := reg.Base()
		if base.Base != "https://relay.test/pi/example/server" || base.Host != "" {
			t.Fatalf("Base = %+v, want {Base: relay.Base, Host: \"\"}", base)
		}

		if err := reg.Set("test-relay", nil); err != nil {
			t.Fatalf("withdraw relay: %v", err)
		}
		if base := reg.Base(); base.Base != "" || base.Host != "" {
			t.Fatalf("after withdraw Base = %+v, want empty", base)
		}
		if got := reg.InviteURL(invitePath, token); got != invitePath+"#"+token {
			t.Fatalf("after withdraw InviteURL = %q, want %q", got, invitePath+"#"+token)
		}
		if len(observed) != 2 || observed[0].Base != "https://relay.test/pi/example/server" || observed[1].Base != "" {
			t.Fatalf("unexpected subscriber updates: %+v", observed)
		}
	})

	t.Run("host alone starts invite at host origin with token after # and sets both base and host", func(t *testing.T) {
		reg := NewPublicAddressRegistry(nil)
		if err := reg.Set("test-host", &hosted); err != nil {
			t.Fatalf("Set host: %v", err)
		}
		if got := reg.InviteURL(invitePath, token); got != "https://pi.example.test"+invitePath+"#"+token {
			t.Fatalf("InviteURL = %q", got)
		}
		base := reg.Base()
		if base.Base != "https://pi.example.test" || base.Host != "https://pi.example.test" {
			t.Fatalf("Base = %+v, want both https://pi.example.test", base)
		}
	})

	t.Run("relay ranks before host regardless of registration order and falls back on withdrawal", func(t *testing.T) {
		reg := NewPublicAddressRegistry(nil)
		if err := reg.Set("test-host", &hosted); err != nil {
			t.Fatalf("Set host: %v", err)
		}
		if err := reg.Set("test-relay", &relayed); err != nil {
			t.Fatalf("Set relay: %v", err)
		}
		if got := reg.InviteURL(invitePath, token); got != "https://relay.test/j/abc/"+token {
			t.Fatalf("InviteURL = %q, want relay joinUrl", got)
		}
		base := reg.Base()
		if base.Base != "https://relay.test/pi/example/server" || base.Host != "https://pi.example.test" {
			t.Fatalf("Base = %+v, want relay base + kept host", base)
		}

		if err := reg.Set("test-relay", nil); err != nil {
			t.Fatalf("withdraw relay: %v", err)
		}
		base = reg.Base()
		if base.Base != "https://pi.example.test" || base.Host != "https://pi.example.test" {
			t.Fatalf("fallback Base = %+v, want host origin", base)
		}
		if got := reg.InviteURL(invitePath, token); got != "https://pi.example.test"+invitePath+"#"+token {
			t.Fatalf("fallback InviteURL = %q", got)
		}
	})

	t.Run("none without contribution returns relative invite path and empty base/host", func(t *testing.T) {
		reg := NewPublicAddressRegistry(nil)
		if snap := reg.Snapshot(); len(snap) != 0 {
			t.Fatalf("Snapshot = %+v, want empty", snap)
		}
		if base := reg.Base(); base.Base != "" || base.Host != "" {
			t.Fatalf("Base = %+v, want empty", base)
		}
		if got := reg.InviteURL(invitePath, token); got != invitePath+"#"+token {
			t.Fatalf("InviteURL = %q, want %q", got, invitePath+"#"+token)
		}
	})

	t.Run("second contribution of same kind reports registry_conflict and keeps first", func(t *testing.T) {
		var conflicts []RegistryConflict
		reg := NewPublicAddressRegistry(func(c RegistryConflict) { conflicts = append(conflicts, c) })
		if err := reg.Set("test-relay-a", &relayed); err != nil {
			t.Fatalf("Set a: %v", err)
		}
		other := PublicAddress{Kind: PublicAddressRelay, Base: "https://b.test", JoinURL: "https://b.test/j/2"}
		if err := reg.Set("test-relay-b", &other); err != nil {
			t.Fatalf("Set b: %v", err)
		}
		if got := reg.Base().Base; got != "https://relay.test/pi/example/server" {
			t.Fatalf("Base = %q, want first relay kept", got)
		}
		if len(conflicts) != 1 || conflicts[0].Kind != "registry_conflict" || conflicts[0].Plugin != "test-relay-b" || conflicts[0].KeptPlugin != "test-relay-a" {
			t.Fatalf("unexpected conflicts: %+v", conflicts)
		}
	})

	t.Run("invalid URLs and kinds are rejected", func(t *testing.T) {
		reg := NewPublicAddressRegistry(nil)
		bad := []PublicAddress{
			{Kind: "bogus", Origin: "https://ok.test"},
			{Kind: PublicAddressHost, Origin: "javascript:alert(1)"},
			{Kind: PublicAddressHost, Origin: "https://user:pass@ok.test"},
			{Kind: PublicAddressHost, Origin: "https://ok.test?q=1"},
			{Kind: PublicAddressHost, Origin: "https://ok.test#frag"},
			{Kind: PublicAddressRelay, Base: "https://ok.test", JoinURL: ""},
		}
		for _, addr := range bad {
			if err := reg.Set("bad-plugin", &addr); err == nil {
				t.Fatalf("expected error for invalid address %+v", addr)
			}
		}
	})
}
