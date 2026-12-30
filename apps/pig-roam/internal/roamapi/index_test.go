package roamapi_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

func TestContributeAndUntil(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")
	greetingsReg, err := testNames.Registry("greetings", registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	namesContract, err := testNames.Local("names", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{contracts.Mem("name", contracts.Str())},
	})
	if err != nil {
		t.Fatal(err)
	}

	facet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := fh.Serve(greetingsReg, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				out := make([]string, len(table))
				for i, row := range table {
					out[i], _ = row.Value.(string)
				}
				return out, nil
			},
		}, host.ServeOptions{}); err != nil {
			return err
		}
		if err := fh.Serve(namesContract, host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name": host.Expose(state.NewConstant("Pi")),
				},
			}, nil
		}), host.ServeOptions{}); err != nil {
			return err
		}
		return roamapi.Contribute(fh, "test.greeter", func(self host.StoreSelf) error {
			names := self.Get(namesContract, delta.JsonObjectOf())
			derived := self.Derive([]any{names.Member("name")}, func(vals []any) (delta.JsonValue, error) {
				s, _ := vals[0].(string)
				return "hello " + s, nil
			})
			self.Contribute(greetingsReg, derived)
			return nil
		})
	})

	h, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()
	soonCtx, cancelSoon := context.WithTimeout(ctx, 5*time.Second)
	defer cancelSoon()
	report, err := h.Load([]host.HostFacet{{Name: "test.contribute", Facet: facet}}, soonCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Failed) > 0 {
		t.Fatalf("Load failed: %+v", report.Failed)
	}
	regVal, err := h.Registry(soonCtx, greetingsReg, host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := regVal.Value().([]string)
	if len(got) != 1 || got[0] != "hello Pi" {
		t.Fatalf("greetings = %v, want [hello Pi]", got)
	}
}

func TestUntilWatchBehavior(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")
	countsReg, err := registries.DefineRegistry[int, int]("test.counts", registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	var countWritable state.Writable[any]
	counting := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := fh.Serve(base.EraseRegistry(countsReg), registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				sum := 0
				for _, row := range table {
					if n, ok := row.Value.(int); ok {
						sum += n
					}
				}
				return sum, nil
			},
		}, host.ServeOptions{}); err != nil {
			return err
		}
		return roamapi.Contribute(fh, "test.count", func(self host.StoreSelf) error {
			countWritable = self.Writable(0)
			self.Contribute(base.EraseRegistry(countsReg), countWritable)
			return nil
		})
	})

	h, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()
	soonCtx, cancelSoon := context.WithTimeout(ctx, 5*time.Second)
	defer cancelSoon()
	report, err := h.Load([]host.HostFacet{{Name: "test.until", Facet: counting}}, soonCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Failed) > 0 {
		t.Fatalf("Load failed: %+v", report.Failed)
	}
	counts, err := h.Registry(soonCtx, base.EraseRegistry(countsReg), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	v, err := roamapi.Until(soonCtx, counts, func(val any) bool { return val == 0 })
	if err != nil || v != 0 {
		t.Fatalf("Until immediate = (%v, %v)", v, err)
	}

	type waitRes struct {
		val any
		err error
	}
	ch := make(chan waitRes, 1)
	go func() {
		res, err := roamapi.Until(soonCtx, counts, func(val any) bool {
			n, ok := val.(int)
			return ok && n >= 2
		})
		ch <- waitRes{res, err}
	}()
	countWritable.Set(1)
	countWritable.Set(2)
	got := <-ch
	if got.err != nil || got.val != 2 {
		t.Fatalf("Until later = (%v, %v)", got.val, got.err)
	}

	// Pre-canceled context never returns a matching value
	preCtx, cancelPre := context.WithCancel(ctx)
	cancelPre()
	if _, err := roamapi.Until(preCtx, counts, func(val any) bool { return val == 2 }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Watch ended when host closes
	endCh := make(chan error, 1)
	go func() {
		_, err := roamapi.Until(soonCtx, counts, func(val any) bool {
			n, ok := val.(int)
			return ok && n > 100
		})
		endCh <- err
	}()
	time.Sleep(20 * time.Millisecond)
	_ = h.Close(ctx)
	if err := <-endCh; err == nil || !strings.Contains(err.Error(), "until: the watch") {
		t.Fatalf("expected watch ended error, got %v", err)
	}
	_ = testNames
}

func TestReportErrorFormattingAndCycles(t *testing.T) {
	printed := func(v any) string {
		var buf bytes.Buffer
		roamapi.ReportError("p4 test", v, context.Background(), &buf)
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != 1 {
			t.Fatalf("expected 1 line, got %d: %q", len(lines), buf.String())
		}
		return lines[0]
	}

	ce := data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeUnavailable,
		Reason:  data.ReasonStorageFailed,
		Message: "store: storage failed",
	}, errors.New("disk full"))
	if line := printed(ce); !strings.HasSuffix(line, "p4 test: unavailable: store: storage failed (cause: disk full)") {
		t.Fatalf("chord line = %q", line)
	}

	se := &roamapi.SafeError{
		Code:    "interface_version",
		Message: "incompatible",
		Details: map[string]any{"wanted": 2, "has": 1},
	}
	if line := printed(se); !strings.Contains(line, `p4 test: interface_version: incompatible {"has":1,"wanted":2}`) {
		t.Fatalf("safe error line = %q", line)
	}

	pe := plugins.NewPluginError(nil, nil)
	if line := printed(pe); !strings.Contains(line, "p4 test: plugin_error:") {
		t.Fatalf("plugin error line = %q", line)
	}

	if line := printed("plain"); !strings.HasSuffix(line, "p4 test: plain") {
		t.Fatalf("plain string line = %q", line)
	}

	// Cyclic pointer graph vs shared non-cyclic struct
	type node struct {
		Name string `json:"name"`
		Self *node  `json:"self"`
	}
	cyc := &node{Name: "loop"}
	cyc.Self = cyc
	if line := printed(cyc); !strings.HasSuffix(line, `{"name":"loop","self":"[cycle]"}`) {
		t.Fatalf("cyclic line = %q", line)
	}

	shared := &node{Name: "shared"}
	pair := struct {
		A *node   `json:"a"`
		B []*node `json:"b"`
	}{A: shared, B: []*node{shared}}
	if line := printed(pair); !strings.HasSuffix(line, `{"a":{"name":"shared","self":null},"b":[{"name":"shared","self":null}]}`) {
		t.Fatalf("shared non-cycle line = %q", line)
	}
}
