// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

func TestHooksBridgeFacetLoadAndAdmission(t *testing.T) {
	ctx := context.Background()
	addr := GoPluginAddress("acme.http")
	h, err := host.CreateHost(host.HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	report, err := h.Load([]host.HostFacet{
		{Name: "pi.hooks.plugin", Facet: HooksBridgeFacet()},
		{
			Name: "acme.http",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(Http, HTTPContribution{
					Routes: []HTTPRoute{{
						Key:    "GET /sdk-hello/:who",
						Public: true,
						Handler: func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
							return HTTPResponse{
								Kind:   "json",
								Status: 200,
								Value:  delta.JsonObjectOf("who", req.Params["who"]),
							}, nil
						},
					}},
				})
			}),
		},
	}, ctx)
	if err != nil {
		t.Fatalf("Load err: %v", err)
	}
	if len(report.Failed) > 0 {
		t.Fatalf("Load failed facets: %+v", report.Failed)
	}

	// Server principal is admitted and can invoke the contributed Http route.
	ref, err := h.Get(ctx, HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "acme.http"), host.GetOptions{})
	if err != nil {
		t.Fatalf("server Get pi.hooks.plugin: %v", err)
	}
	defer ref.Release()

	entries, err := ref.Member("entries").Value()
	if err != nil {
		t.Fatalf("entries value: %v", err)
	}
	obj, ok := entries.(*delta.JsonObject)
	if !ok || obj == nil {
		t.Fatalf("expected object entries, got %T", entries)
	}
	httpList, _ := obj.Value(HttpRegistryName).([]any)
	if len(httpList) != 1 {
		t.Fatalf("expected 1 http contrib, got %v", httpList)
	}
	first := httpList[0].(*delta.JsonObject)
	contribID, _ := first.Value("contribId").(string)

	resp, err := ref.Call("invoke", delta.JsonObjectOf(
		"hook", HttpRegistryName,
		"plugin", "acme.http",
		"contribId", contribID,
		"slot", "GET /sdk-hello/:who",
		"args", delta.JsonObjectOf("method", "GET", "path", "/sdk-hello/world", "params", delta.JsonObjectOf("who", "world")),
	), ctx)
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}
	ro := resp.(*delta.JsonObject)
	if ro.Value("kind") != "json" {
		t.Fatalf("resp kind = %v, want json", ro.Value("kind"))
	}

	// Negative test (Rule 1): person principal is refused admission to pi.hooks.plugin.
	var personErr error
	_, personErr = h.Root(func(rctx host.Ctx) (any, error) {
		_, err := rctx.Get(HooksPluginBridgeContract(), delta.JsonObjectOf("plugin", "acme.http"), host.GetOptions{})
		return nil, err
	}, ctx, host.RootOptions{Principal: data.Principal(delta.JsonObjectOf("kind", "person", "person", "p-guest"))})
	if personErr == nil {
		t.Fatal("expected person principal to be denied pi.hooks.plugin")
	}
}
