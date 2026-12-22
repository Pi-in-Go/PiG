package providers

import (
	"strings"
	"testing"
)

func TestRewriteAuthProviderErrorCategories(t *testing.T) {
	cases := []struct {
		name         string
		provider     string
		raw          string
		wantCategory AuthErrorCategory
		wantStatus   int
		wantSubstr   string
		forbidSubstr string
	}{
		{
			name:         "invalid api key hides raw payload",
			provider:     "Anthropic",
			raw:          `401 {"type":"error","error":{"type":"invalid_api_key","message":"sk-ant-secret"}}`,
			wantCategory: AuthErrorInvalidAPIKey,
			wantStatus:   401,
			wantSubstr:   "rejected the API key",
			forbidSubstr: "sk-ant-secret",
		},
		{
			name:         "401 unauthorized",
			provider:     "OpenAI",
			raw:          `HTTP 401 Unauthorized: {"error":"bad bearer"}`,
			wantCategory: AuthErrorUnauthorized,
			wantStatus:   401,
			wantSubstr:   "refused authorization (HTTP 401)",
			forbidSubstr: "bad bearer",
		},
		{
			name:         "403 forbidden",
			provider:     "GitHub Copilot",
			raw:          `403 Forbidden: <html>raw body</html>`,
			wantCategory: AuthErrorUnauthorized,
			wantStatus:   403,
			wantSubstr:   "refused authorization (HTTP 403)",
			forbidSubstr: "<html>",
		},
		{
			name:         "429 rate limit",
			provider:     "OpenAI",
			raw:          `429 Too Many Requests: rate_limit_exceeded`,
			wantCategory: AuthErrorRateLimited,
			wantStatus:   429,
			wantSubstr:   "rate limit reached",
		},
		{
			name:         "timeout network",
			provider:     "OpenRouter",
			raw:          `fetch failed: dial tcp 1.2.3.4:443: i/o timeout`,
			wantCategory: AuthErrorNetwork,
			wantSubstr:   "Could not reach OpenRouter",
		},
		{
			name:         "expired token",
			provider:     "OpenAI Codex",
			raw:          `Device flow failed: expired_token: {"raw":"secret"}`,
			wantCategory: AuthErrorExpiredToken,
			wantSubstr:   "sign-in or token expired",
			forbidSubstr: "secret",
		},
		{
			name:         "oauth state mismatch",
			provider:     "Anthropic",
			raw:          `OAuth state mismatch`,
			wantCategory: AuthErrorExpiredToken,
			wantSubstr:   "earlier attempt",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RewriteAuthProviderError(tc.provider, tc.raw)
			if got.Category != tc.wantCategory {
				t.Fatalf("Category = %q, want %q", got.Category, tc.wantCategory)
			}
			if tc.wantStatus != 0 && got.Status != tc.wantStatus {
				t.Fatalf("Status = %d, want %d", got.Status, tc.wantStatus)
			}
			if !strings.Contains(got.Message, tc.wantSubstr) {
				t.Fatalf("Message = %q, want substring %q", got.Message, tc.wantSubstr)
			}
			if got.Action == "" {
				t.Fatal("expected non-empty Action")
			}
			if tc.forbidSubstr != "" {
				combined := got.Message + " " + got.Action + " " + got.Detail
				if strings.Contains(combined, tc.forbidSubstr) {
					t.Fatalf("notice leaked raw payload %q in %q", tc.forbidSubstr, combined)
				}
			}
		})
	}
}
