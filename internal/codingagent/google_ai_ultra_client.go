// SPDX-License-Identifier: MIT

package codingagent

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
)

// Build-time ldflags variables for PiG's own Google Desktop OAuth client for Google AI Ultra.
// Intentionally empty by default until PiG's own OAuth client is allowlisted by Google (issue #585).
var (
	pigGoogleAIUltraClientID     string
	pigGoogleAIUltraClientSecret string
)

// GoogleAIUltraClientConfig returns PiG's configured Google AI Ultra OAuth client, if any.
//
// pig divergence (D26): PiG does not embed Pi's Google AI Ultra OAuth client (clientId/clientSecret).
// Google approves each app's Desktop OAuth client separately for generative-language.peruserquota,
// and D26 forbids PiG from identifying as Pi. PiG reads its own client from build-time ldflags or
// PIG_GOOGLE_AI_ULTRA_CLIENT_ID / PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET and omits google-ai-ultra until
// configured (tracking issue #585).
func GoogleAIUltraClientConfig() (ai.GoogleAIUltraClient, bool) {
	id := strings.TrimSpace(os.Getenv("PIG_GOOGLE_AI_ULTRA_CLIENT_ID")) //perf:ok cold startup/config check for PiG OAuth client env var
	if id == "" {
		id = strings.TrimSpace(pigGoogleAIUltraClientID)
	}
	secret := strings.TrimSpace(os.Getenv("PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET")) //perf:ok cold startup/config check for PiG OAuth client env var
	if secret == "" {
		secret = strings.TrimSpace(pigGoogleAIUltraClientSecret)
	}
	if id == "" || secret == "" {
		return ai.GoogleAIUltraClient{}, false
	}
	return ai.GoogleAIUltraClient{ClientID: id, ClientSecret: secret}, true
}

func googleAIUltraCodingAgentProvider() (*ai.ModelsProvider, bool) {
	client, ok := GoogleAIUltraClientConfig()
	if !ok {
		return nil, false
	}
	return ai.GoogleAIUltraProvider(client), true
}

// runtimeBuiltinProviderIDs returns the built-in provider IDs in Pi's model-runtime order:
// all built-in catalog providers except google-ai-ultra, followed by google-ai-ultra at the end
// when a PiG client is configured (packages/coding-agent/src/core/model-runtime.ts:231-233).
var runtimeBuiltinProviderIDsCache struct {
	once         sync.Once
	withoutUltra []string
	withUltra    []string
}

func runtimeBuiltinProviderIDs() []string {
	runtimeBuiltinProviderIDsCache.once.Do(func() {
		all := ai.GeneratedProviders
		without := make([]string, 0, len(all))
		for _, id := range all {
			if id == ai.GoogleAIUltraProviderID {
				continue
			}
			without = append(without, id)
		}
		with := make([]string, len(without)+1)
		copy(with, without)
		with[len(without)] = ai.GoogleAIUltraProviderID
		runtimeBuiltinProviderIDsCache.withoutUltra = without[:len(without):len(without)]
		runtimeBuiltinProviderIDsCache.withUltra = with[:len(with):len(with)]
	})
	if _, ok := GoogleAIUltraClientConfig(); ok {
		return runtimeBuiltinProviderIDsCache.withUltra
	}
	return runtimeBuiltinProviderIDsCache.withoutUltra
}

type googleAIUltraOAuthAdapter struct {
	auth *ai.OAuthAuth
}

func newGoogleAIUltraOAuthAdapter() (ai.OAuthProviderInterface, bool) {
	client, ok := GoogleAIUltraClientConfig()
	if !ok {
		return nil, false
	}
	return googleAIUltraOAuthAdapter{auth: ai.CreateGoogleAIUltraOAuth(client)}, true
}

func (a googleAIUltraOAuthAdapter) ID() string               { return ai.GoogleAIUltraProviderID }
func (a googleAIUltraOAuthAdapter) Name() string             { return a.auth.Name }
func (a googleAIUltraOAuthAdapter) IsSubscription() bool     { return a.auth.IsSubscription }
func (a googleAIUltraOAuthAdapter) UsesCallbackServer() bool { return true }
func (a googleAIUltraOAuthAdapter) Login(_ ai.OAuthLoginCallbacks) (ai.OAuthCredentials, error) {
	return ai.OAuthCredentials{}, context.Canceled
}
func (a googleAIUltraOAuthAdapter) LoginInteraction(ctx context.Context, interaction ai.AuthInteraction, options ai.LoginOptions) (ai.OAuthCredentials, error) {
	cred, err := a.auth.Login(ctx, interaction, options)
	if err != nil {
		return ai.OAuthCredentials{}, err
	}
	return ai.OAuthCredentials{
		Access:  cred.Access,
		Refresh: cred.Refresh,
		Expires: cred.Expires,
		Extra:   cred.Extra,
	}, nil
}
func (a googleAIUltraOAuthAdapter) RefreshToken(creds ai.OAuthCredentials) (ai.OAuthCredentials, error) {
	cred, err := a.auth.Refresh(context.Background(), ai.Credential{ //portlint:allow ctxbackground OAuthProviderInterface.RefreshToken has no context parameter
		Type:    ai.CredentialOAuth,
		Access:  creds.Access,
		Refresh: creds.Refresh,
		Expires: creds.Expires,
		Extra:   creds.Extra,
	})
	if err != nil {
		return ai.OAuthCredentials{}, err
	}
	return ai.OAuthCredentials{
		Access:  cred.Access,
		Refresh: cred.Refresh,
		Expires: cred.Expires,
		Extra:   cred.Extra,
	}, nil
}
func (a googleAIUltraOAuthAdapter) GetAPIKey(creds ai.OAuthCredentials) string {
	return creds.Access
}
