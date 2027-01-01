// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

func TestRelayAddressPreservesEscapedSegments(t *testing.T) {
	const base = "https://relay.test/team%2Fname"
	addr, ok := ParsePublicAddress(RelayPublicAddress(base, base+"/join"))
	if !ok || addr.BaseURL() != base || addr.InviteURL("/invite/", "sample") != base+"/join/sample" {
		t.Fatalf("relay path changed: %+v", addr)
	}
}

func TestRunIOStreamsPublicAddressesBridge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()

	pluginErr := make(chan error, 1)
	go func() {
		facet := DefineFacet(func(_ FacetHost, self FacetSelf) error {
			return self.Contribute(PublicAddresses, RelayPublicAddress(
				"https://sdk-relay.example.test/pi",
				"https://sdk-relay.example.test/j/sdk1",
			))
		})
		pluginErr <- RunIO(ctx, Plugin{
			Manifest: Manifest{Name: "sdk-relay", Version: "0.1.0"},
			Facet:    facet,
		}, pluginR, pluginW)
	}()

	serverKind, err := contracts.NewHostKind("test-roam-host")
	if err != nil {
		t.Fatalf("NewHostKind: %v", err)
	}
	serverAddr := serverKind.Address(nil)
	parent, err := host.CreateHost(host.HostOptions{
		Address:   &serverAddr,
		Principal: HostPrincipal(),
		OnError:   func(e host.HostError) { t.Logf("parent host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	t.Cleanup(func() { _ = parent.Close(context.Background()) })

	parentLink := NewStreamLink(hostR, hostW)
	if _, err := parent.Route(GoPluginHostKind(), host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Resolve: func(contracts.Address, context.Context) (host.ResolvedLink, error) {
			return host.ResolvedLink{
				Link:      parentLink,
				Principal: GoPluginPrincipal("sdk-relay"),
				Trusted:   true,
				Codec:     link.BinaryCodec,
			}, nil
		},
	}, ctx); err != nil {
		t.Fatalf("Route: %v", err)
	}
	if _, err := parent.Load(nil, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	ref, err := parent.Get(ctx, GoPluginPublicAddressesBridgeContract(), delta.JsonObjectOf("plugin", "sdk-relay"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(bridge): %v", err)
	}
	defer ref.Release()

	val, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries.Value(): %v", err)
	}
	entries := DecodePublicAddressEntries(val)
	if len(entries) != 1 || entries[0].Plugin != "sdk-relay" {
		t.Fatalf("entries = %+v, want 1 entry from sdk-relay", entries)
	}
	parsed, ok := ParsePublicAddress(entries[0].Value)
	if !ok || parsed == nil || parsed.Kind != PublicAddressKindRelay || parsed.JoinURL != "https://sdk-relay.example.test/j/sdk1" {
		t.Fatalf("parsed = (%+v, %v), want relay https://sdk-relay.example.test/j/sdk1", parsed, ok)
	}

	cancel()
	parentLink.Close()
	<-pluginErr
}
