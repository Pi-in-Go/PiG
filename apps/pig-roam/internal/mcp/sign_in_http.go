package mcp

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
)

type browserOriginKey struct{}

// BrowserOriginOf returns the admitted HTTPS browser origin carried on ctx, if any.
// Upstream: apps/p4/plugins/mcp/sign-in-http.ts:23.
func BrowserOriginOf(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	origin, _ := ctx.Value(browserOriginKey{}).(string)
	return origin
}

// WithBrowserOrigin attaches the HTTP-admitted browser origin to ctx.
// Upstream: apps/p4/plugins/mcp/sign-in-http.ts:28.
func WithBrowserOrigin(ctx context.Context, origin string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, browserOriginKey{}, origin)
}

// ServeMcpOAuth contributes the two MCP OAuth HTTP routes to chordhttp.Http:
//   - POST /x/pi.mcp/oauth/start/:workspace/:thing (authenticated person, HTTPS origin, Edit tick)
//   - GET /x/pi.mcp/oauth/callback (public cross-site browser navigation)
//
// Upstream: apps/p4/plugins/mcp/sign-in-http.ts:45-99.
func ServeMcpOAuth(self host.FacetSelf, returns func() roamauth.OAuthReturnHandler) error {
	startHandler := func(request chordhttp.HttpRequest, ctx host.Ctx) (chordhttp.HttpResponse, error) {
		principal, ok := base.ParsePrincipal(ctx.Principal())
		if !ok || principal.Kind != "person" || !strings.HasPrefix(request.Origin(), "https://") {
			return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
		}
		params := request.Params()
		workspace := params["workspace"]
		thing := params["thing"]
		if workspace == "" || thing == "" {
			return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusBadRequest}, nil
		}

		ref, err := ctx.Get(McpServerKind.Contract, delta.JsonObjectOf(
			"workspace", workspace,
			"thing", thing,
		), host.GetOptions{})
		if err != nil {
			if _, ok := data.IsChordErrorCode(err, data.CodeInvalid); ok {
				return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusBadRequest}, nil
			}
			if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); ok {
				return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
			}
			if _, ok := data.IsChordErrorCode(err, data.CodeGone); ok {
				return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
			}
			return chordhttp.HttpResponse{}, err
		}
		defer ref.Release()

		granted, gerr := ref.Granted()
		if gerr != nil || !granted["startSignIn"] {
			return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusForbidden}, nil
		}
		callCtx := WithBrowserOrigin(ctx, request.Origin())
		attempt, err := ref.Call("startSignIn", delta.JsonObjectOf("method", MethodOAuth), callCtx)
		if err != nil {
			if _, ok := data.IsChordErrorCode(err, data.CodeInvalid); ok {
				return chordhttp.HttpResponse{Kind: chordhttp.KindError, Status: http.StatusBadRequest}, nil
			}
			return chordhttp.HttpResponse{}, err
		}
		return chordhttp.HttpResponse{
			Kind:  chordhttp.KindJSON,
			Value: attempt,
		}, nil
	}

	callbackHandler := func(request chordhttp.HttpRequest, _ host.Ctx) (chordhttp.HttpResponse, error) {
		result := roamauth.OAuthReturnInvalid
		if request.Method() == http.MethodGet && returns != nil {
			if r := returns(); r != nil {
				values := make(url.Values)
				if q := request.Query(); q != nil {
					for _, pair := range q.Pairs() {
						values.Add(pair.Name, pair.Value)
					}
				}
				result = r.Receive(roamauth.OAuthReturnRequest{
					Origin: request.Origin(),
					Path:   request.Path(),
					Query:  values,
				})
			}
		}
		return oauthCallbackPage(result), nil
	}

	return self.Contribute(
		registries.Registry[any, any](chordhttp.Http),
		chordhttp.HttpContribution{
			Routes: []chordhttp.HttpRouteEntry{
				chordhttp.RouteFunc("POST "+OAuthStartPath+"/:workspace/:thing", startHandler),
				{
					Key: "GET " + OAuthCallbackPath,
					Route: chordhttp.HttpRouteOptions{
						CrossSite: true,
						Handler:   callbackHandler,
					},
				},
			},
		},
	)
}

func oauthCallbackPage(result roamauth.OAuthReturnStatus) chordhttp.HttpResponse {
	msg := "PiG Roam couldn't finish signing in. Return to PiG Roam’s Settings to try again."
	status := http.StatusOK
	switch result {
	case roamauth.OAuthReturnReceived:
		msg = "PiG Roam has the server's answer. Return to PiG Roam’s Settings to finish signing in."
	case roamauth.OAuthReturnInvalid:
		status = http.StatusBadRequest
	}
	return chordhttp.HttpResponse{
		Kind:   chordhttp.KindHTML,
		Status: status,
		Body:   "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>Signing in to an MCP server</title><p>" + msg + "</p></html>",
		Headers: []chordhttp.ResponseHeader{
			chordhttp.HeaderOf("Cache-Control", "no-store"),
			chordhttp.HeaderOf("Referrer-Policy", "no-referrer"),
			chordhttp.HeaderOf("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox"),
		},
	}
}
