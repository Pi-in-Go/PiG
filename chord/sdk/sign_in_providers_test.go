// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

func TestRunIOStreamsSignInProvidersBridgeAndFlow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()

	pluginErr := make(chan error, 1)
	go func() {
		facet := DefineFacet(func(_ FacetHost, self FacetSelf) error {
			return self.Contribute(SignInProviders, SignInProvider{
				Name:  "generic-oauth",
				Title: "Generic OAuth",
				Routes: map[string]SignInRoute{
					"GET /": func(_ context.Context, req SignInHTTPRequest, _ SignInFlowClient) (SignInHTTPResponse, error) {
						return SignInHTTPResponse{
							Kind:   "redirect",
							Status: http.StatusFound,
							To:     "https://idp.example.test/authorize?origin=" + req.Origin,
						}, nil
					},
					"GET /callback": func(ctx context.Context, req SignInHTTPRequest, flow SignInFlowClient) (SignInHTTPResponse, error) {
						done, err := flow.Complete(ctx, SignInCompleteRequest{
							Provider: "generic-oauth",
							Subject:  req.Query().Get("sub"),
							Name:     "Ada",
							Makes:    "person",
							Groups:   []string{},
							Label:    "test-browser",
							Kind:     "browser",
						})
						if err != nil {
							return SignInHTTPResponse{Kind: "error", Status: http.StatusForbidden}, nil
						}
						return SignInHTTPResponse{
							Kind:  "json",
							Value: map[string]any{"token": done.Token, "person": done.Person},
						}, nil
					},
				},
			})
		})
		pluginErr <- RunIO(ctx, Plugin{
			Manifest: Manifest{Name: "sdk-oauth", Version: "0.1.0"},
			Facet:    facet,
		}, pluginR, pluginW)
	}()

	parentAddr := GoPluginParentHostKind().Address(nil)
	parent, err := host.CreateHost(host.HostOptions{
		Address:   &parentAddr,
		Principal: HostPrincipal(),
		OnError:   func(e host.HostError) { t.Logf("parent error: %+v", e) },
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
				Principal: GoPluginPrincipal("sdk-oauth"),
				Trusted:   true,
				Codec:     link.BinaryCodec,
			}, nil
		},
	}, ctx); err != nil {
		t.Fatalf("Route: %v", err)
	}

	var gotCaller, gotProvider, gotSubject string
	var clearedGroups bool
	flowFacet := host.HostFacet{
		Name: "pi.sign-in.flow-bridge",
		Facet: DefineFacet(func(fh FacetHost, _ FacetSelf) error {
			return fh.Serve(GoHostSignInFlowContract(), RemoteFactory(func(_ *delta.JsonObject, principal data.Principal, _ Self) (contracts.MembersImplementation, error) {
				caller, _ := principal.Value("name").(string)
				return contracts.MembersImplementation{
					Methods: map[string]contracts.MethodFunction{
						"complete": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := args.(*delta.JsonObject)
							gotCaller = caller
							gotProvider, _ = obj.Value("provider").(string)
							gotSubject, _ = obj.Value("subject").(string)
							groups, present := obj.Value("groups").([]any)
							clearedGroups = present && len(groups) == 0
							return delta.JsonObjectOf(
								"kind", "signed-in",
								"person", "person-1",
								"issued", delta.JsonObjectOf("signIn", "si-1", "token", "si-1.secret"),
							), nil
						},
						"personOf":       func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
						"revokeIdentity": func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil },
					},
				}, nil
			}), ServeOptions{})
		}),
	}
	if _, err := parent.Load([]host.HostFacet{flowFacet}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	ref, err := parent.Get(ctx, GoPluginSignInProvidersBridgeContract(), delta.JsonObjectOf("plugin", "sdk-oauth"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(sign-in bridge): %v", err)
	}
	defer ref.Release()

	provsVal, err := ref.Member("providers").Value()
	if err != nil {
		t.Fatalf("providers.Value(): %v", err)
	}
	list, _ := provsVal.([]any)
	if len(list) != 1 {
		t.Fatalf("providers len = %d, want 1 (%+v)", len(list), provsVal)
	}

	// Dispatch GET /callback -> calls SignInFlow.complete back over the stdio link.
	resp, err := ref.Call("handle", delta.JsonObjectOf(
		"provider", "generic-oauth",
		"routeKey", "GET /callback",
		"request", delta.JsonObjectOf("method", "GET", "path", "/_pi-roam/sign-in/generic-oauth/callback", "rawQuery", "sub=user-42", "origin", "http://127.0.0.1:8799"),
	), ctx)
	if err != nil {
		t.Fatalf("handle(callback): %v", err)
	}
	respObj, _ := resp.(*delta.JsonObject)
	if respObj == nil || respObj.Value("kind") != "json" {
		t.Fatalf("unexpected callback response: %+v", resp)
	}
	if !clearedGroups {
		t.Error("an explicit empty group set did not reach the host; existing memberships would be retained")
	}
	if gotCaller != "sdk-oauth" || gotProvider != "generic-oauth" || gotSubject != "user-42" {
		t.Fatalf("flow call = (%q, %q, %q), want (sdk-oauth, generic-oauth, user-42)", gotCaller, gotProvider, gotSubject)
	}

	cancel()
	parentLink.Close()
	<-pluginErr
}
