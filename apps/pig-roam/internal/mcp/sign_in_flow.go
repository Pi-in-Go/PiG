package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
	"github.com/Pi-in-Go/PiG/mcp/oauth"
)

const (
	returnToPiPrompt    = "After signing in, switch back to PiG Roam’s Settings. If the return page doesn't open, copy its address."
	returnToLocalPrompt = "Sign in on the server's page. If your browser then shows a page that can't be opened, copy that page's address."
	pasteAddressPrompt  = "Paste the address your browser ended on."
)

var loopbackSignInHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"[::1]":     true,
}

// SignInFlowOptions configures McpSignInFlow.
type SignInFlowOptions struct {
	// Fetch optionally overrides the HTTP client used for OAuth discovery/registration/token requests.
	Fetch pigmcp.McpFetch
}

type signInRefusalError struct {
	msg string
}

func (e *signInRefusalError) Error() string { return e.msg }

// McpSignInFlow returns the MCP server's CredentialFlow (`pi.mcp.server`) with
// browser HTTPS return + loopback/paste fallback methods.
// Upstream: apps/p4/plugins/mcp/sign-in-flow.ts:38-214.
func McpSignInFlow(
	returns func() roamauth.OAuthReturnHandler,
	getHost func() host.Host,
	opts ...SignInFlowOptions,
) AuthCredentialFlow {
	var opt SignInFlowOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	return &roamauth.CredentialFlow{
		Flow:     MCPFlow,
		Failures: roamauth.FailuresOwn,
		Methods: []AuthCredentialMethod{
			{Method: MethodOAuth, Label: Message("signInBrowser")},
			{Method: MethodOAuthLoopback, Label: Message("signInLoopback")},
		},
		Run: func(ctx context.Context, interaction AuthCredentialInteraction, runOpts AuthCredentialFlowOptions) (delta.JsonValue, error) {
			if runOpts.Thing == nil || *runOpts.Thing == "" {
				return nil, &signInRefusalError{msg: "Sign in from the MCP server's settings."}
			}
			server := *runOpts.Thing

			var hCtx host.Ctx
			if c, ok := ctx.(host.Ctx); ok {
				hCtx = c
			}
			var h host.Host
			if getHost != nil {
				h = getHost()
			}
			serverURL, err := signInAddressOf(ctx, hCtx, h, server)
			if err != nil {
				return nil, err
			}
			ch, err := signInChallengeOf(ctx, hCtx, h, server)
			if err != nil {
				return nil, err
			}

			var httpsCfg *httpsSignInTarget
			if runOpts.Method == MethodOAuth && runOpts.BrowserOrigin != "" {
				baseURL, err := url.Parse(runOpts.BrowserOrigin)
				if err != nil {
					return nil, &signInRefusalError{msg: "PiG Roam’s browser return is unavailable. Try a local return address."}
				}
				cbRef, err := url.Parse(OAuthCallbackPath)
				if err != nil {
					return nil, err
				}
				httpsCfg = &httpsSignInTarget{
					returns:     returns,
					redirectURL: baseURL.ResolveReference(cbRef).String(),
				}
			}

			state, err := runMcpOAuthSignIn(ctx, serverURL, ch, interaction, httpsCfg, opt.Fetch)
			if err != nil {
				return nil, failureOfSignIn(err, httpsCfg != nil)
			}
			cred := McpCredential{URL: serverURL, State: state}
			raw, err := json.Marshal(cred)
			if err != nil {
				return nil, err
			}
			var parsed any
			if err := json.Unmarshal(raw, &parsed); err != nil {
				return nil, err
			}
			return goToDelta(parsed), nil
		},
	}
}

type httpsSignInTarget struct {
	returns     func() roamauth.OAuthReturnHandler
	redirectURL string
}

func signInAddressOf(ctx context.Context, hCtx host.Ctx, h host.Host, server McpServerID) (string, error) {
	storeRef, err := getRefFromEither(ctx, hCtx, h, McpStore, delta.NewJsonObject(0))
	if err != nil {
		return "", err
	}
	defer storeRef.Release()

	val, _, err := storeRef.Keyed("servers").Get(ctx, server)
	if err != nil {
		return "", err
	}
	stored := storedFromJSON(val)
	if stored.Transport == nil || stored.Transport.Kind != "http" {
		return "", &signInRefusalError{msg: "Only an MCP server with a web address signs in."}
	}
	u, err := url.Parse(stored.Transport.URL)
	if err != nil || !isSecureSignInURL(u) {
		return "", &signInRefusalError{msg: "Signing in needs the server's address to start with https://."}
	}
	return stored.Transport.URL, nil
}

func signInChallengeOf(ctx context.Context, hCtx host.Ctx, h host.Host, server McpServerID) (*oauth.OAuthChallenge, error) {
	connRef, err := getRefFromEither(ctx, hCtx, h, McpConnection, delta.JsonObjectOf("server", server))
	if err != nil {
		return nil, err
	}
	defer connRef.Release()

	raw, err := connRef.Call("challenge", nil, ctx)
	if err != nil {
		return nil, err
	}
	obj, _ := raw.(*delta.JsonObject)
	if obj == nil {
		return &oauth.OAuthChallenge{}, nil
	}
	ch := &oauth.OAuthChallenge{
		Scope: jsonStr(obj, "scope"),
		Error: jsonStr(obj, "error"),
	}
	if meta := jsonStr(obj, "resourceMetadataUrl"); meta != "" {
		if parsed, err := oauth.ParseURL(meta); err == nil {
			ch.ResourceMetadataURL = &parsed
		}
	}
	return ch, nil
}

func getRefFromEither(ctx context.Context, hCtx host.Ctx, h host.Host, typ *contracts.Contract, params *delta.JsonObject) (*host.Reference, error) {
	if hCtx != nil {
		return hCtx.Get(typ, params, host.GetOptions{})
	}
	if h != nil {
		return h.Get(ctx, typ, params, host.GetOptions{})
	}
	return nil, errors.New("mcp: host context unavailable")
}

func isSecureSignInURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && loopbackSignInHosts[u.Hostname()]
}

type memoryOAuthServerStore struct {
	oauth.MemoryOAuthStateStore
}

func (m *memoryOAuthServerStore) WithRefreshLock(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func runMcpOAuthSignIn(
	ctx context.Context,
	serverURL string,
	challenge *oauth.OAuthChallenge,
	interaction AuthCredentialInteraction,
	httpsCfg *httpsSignInTarget,
	fetch pigmcp.McpFetch,
) (oauth.McpOAuthState, error) {
	memStore := &memoryOAuthServerStore{}
	clientOpts := oauth.McpOAuthClientOptions{
		ServerURL:               serverURL,
		Store:                   memStore,
		Settings:                oauth.McpOAuthSettings{},
		ClientName:              PiClientName,
		ClientMetadataDocuments: PiDocuments,
		Fetch:                   fetch,
	}

	var redirectURL string
	var loopback *oauth.McpLoopbackCallback
	if httpsCfg != nil {
		redirectURL = httpsCfg.redirectURL
	} else {
		lb, err := oauth.ListenForLoopbackSignIn(ctx, oauth.ListenForLoopbackSignInOptions{
			ServerURL:               clientOpts.ServerURL,
			Store:                   clientOpts.Store,
			Settings:                clientOpts.Settings,
			ClientMetadataDocuments: clientOpts.ClientMetadataDocuments,
		})
		if err != nil {
			return oauth.McpOAuthState{}, err
		}
		loopback = &lb
		redirectURL = lb.RedirectURL
		defer func() { _ = lb.Callback.Close() }()
	}

	signInOpts := oauth.McpSignInOptions{
		McpOAuthClientOptions: clientOpts,
		RedirectURL:           redirectURL,
		Challenge:             challenge,
	}
	start, err := oauth.StartMcpSignIn(ctx, signInOpts)
	if err != nil {
		return oauth.McpOAuthState{}, err
	}

	if start.Kind == oauth.McpSignInKindRedirect {
		instructions := returnToPiPrompt
		if httpsCfg == nil {
			instructions = returnToLocalPrompt
		}
		announce := func() {
			if interaction.Notify != nil {
				interaction.Notify(ai.AuthURLEvent{
					URL:          start.AuthorizationURL,
					Instructions: instructions,
				})
			}
		}
		promptRedirect := func(pCtx context.Context) (string, error) {
			if interaction.Prompt == nil {
				return "", oauth.NewMcpSignInCancelledError()
			}
			return interaction.Prompt(pCtx, ai.AuthManualCodePrompt{
				Message:     pasteAddressPrompt,
				Placeholder: start.RedirectURL,
			})
		}

		var response oauth.McpAuthorizationResponse
		if httpsCfg != nil {
			var retHandler roamauth.OAuthReturnHandler
			if httpsCfg.returns != nil {
				retHandler = httpsCfg.returns()
			}
			ret, err := waitForHttpsSignIn(ctx, retHandler, start.Redirect(), announce, promptRedirect)
			if err != nil {
				return oauth.McpOAuthState{}, err
			}
			response = oauth.McpAuthorizationResponse{
				Code:  ret.Code,
				State: ret.State,
				Iss:   ret.ISS,
			}
		} else {
			response, err = oauth.WaitForLoopbackSignIn(ctx, oauth.WaitForLoopbackSignInOptions{
				Callback:             loopback.Callback,
				Authorization:        start.Redirect(),
				OnRegistered:         announce,
				PromptForRedirectURL: promptRedirect,
			})
			if err != nil {
				return oauth.McpOAuthState{}, err
			}
		}

		if interaction.Notify != nil {
			interaction.Notify(ai.AuthProgressEvent{Message: "Finishing signing in…"})
		}
		if err := oauth.CompleteMcpSignIn(ctx, oauth.McpCompleteSignInOptions{
			McpSignInOptions: signInOpts,
			Authorization:    start.Redirect(),
			Response:         response,
		}); err != nil {
			return oauth.McpOAuthState{}, err
		}
	}

	st, err := memStore.Load(ctx)
	if err != nil {
		return oauth.McpOAuthState{}, err
	}
	if st == nil || st.Tokens == nil {
		return oauth.McpOAuthState{}, &signInRefusalError{msg: "Signing in to the server gave PiG Roam no tokens."}
	}
	return *st, nil
}

func waitForHttpsSignIn(
	ctx context.Context,
	returns roamauth.OAuthReturnHandler,
	auth oauth.McpSignInRedirect,
	announce func(),
	prompt func(ctx context.Context) (string, error),
) (roamauth.OAuthReturn, error) {
	if ctx.Err() != nil {
		return roamauth.OAuthReturn{}, oauth.NewMcpSignInCancelledError()
	}
	if returns == nil {
		return roamauth.OAuthReturn{}, &signInRefusalError{msg: "PiG Roam’s browser return is unavailable. Try a local return address."}
	}
	browser, err := returns.Expect(ctx, roamauth.OAuthAuthorization{
		State:       auth.State,
		RedirectURL: auth.RedirectURL,
	})
	if err != nil {
		return roamauth.OAuthReturn{}, err
	}
	defer browser.Close()

	promptCtx, cancelPrompt := context.WithCancel(ctx)
	defer cancelPrompt()

	announce()

	type pasteOutcome struct {
		err error
	}
	pastedCh := make(chan pasteOutcome, 1)
	go func() {
		raw, err := prompt(promptCtx)
		if err != nil {
			pastedCh <- pasteOutcome{err: err}
			return
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			pastedCh <- pasteOutcome{err: oauth.NewMcpSignInCancelledError()}
			return
		}
		pastedURL, err := url.Parse(trimmed)
		if err != nil || !pastedURL.IsAbs() || pastedURL.Query().Get("state") != auth.State {
			pastedCh <- pasteOutcome{err: &signInRefusalError{msg: "Paste the whole return address your browser ended on this time."}}
			return
		}
		origin := strings.ToLower(pastedURL.Scheme) + "://" + strings.ToLower(pastedURL.Host)
		status := returns.Receive(roamauth.OAuthReturnRequest{
			Origin:   origin,
			Path:     pastedURL.EscapedPath(),
			RawQuery: pastedURL.RawQuery,
		})
		if status == roamauth.OAuthReturnInvalid {
			pastedCh <- pasteOutcome{err: &signInRefusalError{msg: "Paste the whole return address your browser ended on this time."}}
			return
		}
		pastedCh <- pasteOutcome{}
	}()

	select {
	case res := <-browser.Response:
		if ctx.Err() != nil {
			return roamauth.OAuthReturn{}, oauth.NewMcpSignInCancelledError()
		}
		if res == nil {
			return roamauth.OAuthReturn{}, &signInRefusalError{msg: "The server refused to sign you in."}
		}
		return *res, nil
	case pasteRes := <-pastedCh:
		if pasteRes.err != nil {
			return roamauth.OAuthReturn{}, pasteRes.err
		}
		// Receive delivered the code/denial to browser.Response; wait for it.
		res := browser.Wait()
		if ctx.Err() != nil {
			return roamauth.OAuthReturn{}, oauth.NewMcpSignInCancelledError()
		}
		if res == nil {
			return roamauth.OAuthReturn{}, &signInRefusalError{msg: "The server refused to sign you in."}
		}
		return *res, nil
	case <-ctx.Done():
		return roamauth.OAuthReturn{}, oauth.NewMcpSignInCancelledError()
	}
}

func failureOfSignIn(err error, isHTTPS bool) error {
	var cancelled *oauth.McpSignInCancelledError
	if errors.As(err, &cancelled) {
		return err
	}
	var refusal *signInRefusalError
	if errors.As(err, &refusal) {
		return err
	}
	var oauthErr *oauth.OAuthError
	if errors.As(err, &oauthErr) {
		return fmt.Errorf("Signing in to the server failed (%s).", oauthErr.Code)
	}
	if isHTTPS {
		return errors.New("PiG Roam couldn't finish signing in to the server. You can try again using a local return address instead.")
	}
	return errors.New("PiG Roam couldn't finish signing in to the server. A pasted address must be the whole address your browser ended on.")
}
