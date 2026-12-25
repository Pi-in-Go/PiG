// SPDX-License-Identifier: MIT

package things

import (
	"reflect"
	"testing"
)

func TestHostNameOf(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"Example.COM", "example.com"},
		{"https://Roam.example.com:443/x", "roam.example.com"},
		{"roam.example.com.:0443", "roam.example.com"},
		{"roam.example.com:08443", "roam.example.com:8443"},
		{"http://lan.local:80/path", "lan.local"},
		{"http://lan.local:8080/path", "lan.local:8080"},
		{"münchen.example", "xn--mnchen-3ya.example"},
		{"100.64.0.10:3000", "100.64.0.10:3000"},
	}
	for _, tc := range valid {
		got, ok := HostNameOf(tc.in)
		if !ok || got != tc.want {
			t.Fatalf("HostNameOf(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"user:pass@example.com",
		"a@b.example",
		"example.com:0",
		"example.com:65536",
		"[::1]:8080",
		"::1",
		"javascript:alert(1)",
		"bad host.example",
		"-bad.example",
	}
	for _, raw := range invalid {
		if got, ok := HostNameOf(raw); ok {
			t.Fatalf("HostNameOf(%q) = (%q, true), want invalid", raw, got)
		}
	}
}

func TestHostAdmissionRegistry(t *testing.T) {
	reg := NewHostAdmissionRegistry()
	var updates [][]string
	unsub := reg.Subscribe(func(hosts []string) { updates = append(updates, hosts) })
	defer unsub()

	if err := reg.Set("public-address", []string{"Mac.Tailnet.ts.net.", "https://mac.tailnet.ts.net:443/foo", "office.example:8443"}); err != nil {
		t.Fatalf("Set public-address: %v", err)
	}
	if err := reg.Set("tailscale-mesh", []string{"peer.tailnet.ts.net", "mac.tailnet.ts.net"}); err != nil {
		t.Fatalf("Set tailscale-mesh: %v", err)
	}

	wantAll := []string{"mac.tailnet.ts.net", "office.example:8443", "peer.tailnet.ts.net"}
	if got := reg.Hosts(); !reflect.DeepEqual(got, wantAll) {
		t.Fatalf("Hosts() = %v, want %v", got, wantAll)
	}
	if got := reg.Others("public-address"); !reflect.DeepEqual(got, []string{"peer.tailnet.ts.net"}) {
		t.Fatalf("Others(public-address) = %v, want [peer.tailnet.ts.net]", got)
	}
	if !reg.Admits("MAC.TAILNET.TS.NET:443") || !reg.Admits("office.example:08443") {
		t.Fatalf("expected admitted hosts to match normalized Host headers")
	}
	if reg.Admits("evil.example") || reg.Admits("user@mac.tailnet.ts.net") {
		t.Fatalf("unexpectedly admitted unauthorized or invalid host")
	}

	// Withdraw one plugin's hosts.
	if err := reg.Set("tailscale-mesh", nil); err != nil {
		t.Fatalf("withdraw tailscale-mesh: %v", err)
	}
	if reg.Admits("peer.tailnet.ts.net") {
		t.Fatalf("withdrawn host still admitted")
	}
	if !reg.Admits("mac.tailnet.ts.net") {
		t.Fatalf("remaining plugin host should stay admitted")
	}
	if len(updates) != 3 {
		t.Fatalf("expected 3 subscriber updates, got %d", len(updates))
	}

	// Reject invalid host in Set without mutating existing entries.
	if err := reg.Set("public-address", []string{"ok.example", "bad:99999"}); err == nil {
		t.Fatalf("expected error for out-of-range port")
	}
	if !reg.Admits("office.example:8443") {
		t.Fatalf("failed Set mutated existing entries")
	}
}
