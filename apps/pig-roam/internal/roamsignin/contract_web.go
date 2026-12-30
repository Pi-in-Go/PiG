package roamsignin

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

const (
	// PageSignInStorage is the tab storage key for the sign-in token this page started with.
	// Upstream: @earendil-works/p4/v1 PAGE_SIGN_IN_STORAGE.
	PageSignInStorage = "pi.sign-in.page-token"

	// SignOutPath is the authenticated POST sign-out endpoint.
	SignOutPath = base.SignOutPath
)

// TabStorage abstracts per-tab sessionStorage for contract_web helpers.
type TabStorage interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string)
	RemoveItem(key string)
}

// SignOutOptions configures SignOutPage.
type SignOutOptions struct {
	BaseURL      string
	Storage      TabStorage
	DoRequest    func(req *http.Request) (*http.Response, error)
	ForgetSignIn func(token string)
	Reload       func()
}

// SignInOf returns the SignInId prefix of `<id>.<secret>`, or "" when invalid.
// Upstream: apps/p4/plugins/sign-in/contract.ts:99-103.
func SignInOf(token string) base.SignInId {
	return signin.SignInOf(token)
}

// PageSignIn returns the SignInId this page started with from tab storage, or "".
// Upstream: apps/p4/plugins/sign-in/contract.web.ts:43-46.
func PageSignIn(storage TabStorage) base.SignInId {
	if storage == nil {
		return ""
	}
	token, ok := storage.GetItem(PageSignInStorage)
	if !ok || token == "" {
		return ""
	}
	return SignInOf(token)
}

// SignOutPage ends the page's sign-in on the server first (POST /_p4/sign-out
// with Bearer token), forgets the token unless 403/other error, and reloads.
// A 401 (already ended) is treated as ended. A 403 returns Chord CodeForbidden.
// Upstream: apps/p4/plugins/sign-in/contract.web.ts:24-37.
func SignOutPage(ctx context.Context, opts SignOutOptions) error {
	var token string
	var hasToken bool
	if opts.Storage != nil {
		token, hasToken = opts.Storage.GetItem(PageSignInStorage)
	}
	if hasToken && token != "" {
		targetURL := SignOutPath
		if opts.BaseURL != "" {
			targetURL = opts.BaseURL + SignOutPath
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)

		do := opts.DoRequest
		if do == nil {
			do = http.DefaultClient.Do
		}
		resp, err := do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusForbidden {
			return data.NewChordError(data.ChordErrorInit{
				Code:    data.CodeForbidden,
				Message: "pig-roam: the server can't end this sign-in",
			}, nil)
		}
		if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusUnauthorized {
			return fmt.Errorf("pig-roam: signing out failed (%d)", resp.StatusCode)
		}
		if opts.ForgetSignIn != nil {
			opts.ForgetSignIn(token)
		}
	}
	if opts.Reload != nil {
		opts.Reload()
	}
	return nil
}
