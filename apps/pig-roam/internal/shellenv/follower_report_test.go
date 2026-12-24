// SPDX-License-Identifier: MIT
package shellenv

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Upstream server.ts:65-71: a follower that fails is reported by name, with nothing of what it threw.
func TestAFailedFollowerIsReportedWithoutItsError(t *testing.T) {
	m := newStandInMachine()
	m.answer = func() (ShellRead, error) { return regAns(map[string]string{"A": "sk-secret"}), nil }
	lines := make(chan string, 8)
	deps := m.deps
	deps.Log = func(line string) { lines <- line }

	address := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{Address: &address, Principal: delta.JsonObjectOf("kind", "server")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(context.Background()) }()
	loaded, err := h.Load([]host.HostFacet{
		{Name: PluginName, Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return ServeShellEnv(fh, func() ShellSetup { return ShellSetup{} }, func() WatchDeps { return deps })
		})},
		{Name: "test-follower", Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(ShellVariableFollowers), []ShellVariableFollower{{
				Follower: "test.failing",
				Changed: func(_ context.Context, _ string, value *string) error {
					return errors.New("could not store " + *value)
				},
			}})
		})},
	}, t.Context())
	if err != nil || len(loaded.Failed) > 0 {
		t.Fatalf("Load: %v %+v", err, loaded.Failed)
	}
	ref, err := h.Get(t.Context(), ShellEnv, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.failing", "names", []any{"A"}), t.Context()); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(10 * time.Second)
	for {
		select {
		case line := <-lines:
			if strings.Contains(line, "sk-secret") {
				t.Fatalf("the report holds the value: %q", line)
			}
			if strings.Contains(line, "test.failing did not take A's change") {
				return
			}
		case <-timeout:
			t.Fatal("the failure was not reported")
		}
	}
}
