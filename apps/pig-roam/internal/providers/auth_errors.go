package providers

import (
	"fmt"
	"regexp"
	"strings"
)

// AuthErrorCategory classifies a provider or OAuth failure for actionable user notices.
type AuthErrorCategory string

const (
	AuthErrorInvalidAPIKey AuthErrorCategory = "invalid_api_key"
	AuthErrorUnauthorized  AuthErrorCategory = "unauthorized"
	AuthErrorRateLimited   AuthErrorCategory = "rate_limited"
	AuthErrorNetwork       AuthErrorCategory = "network_timeout"
	AuthErrorExpiredToken  AuthErrorCategory = "expired_token"
	AuthErrorRefused       AuthErrorCategory = "refused"
	AuthErrorUnknown       AuthErrorCategory = "unknown"
)

// AuthFailureNotice is the scrubbed, user-actionable notice produced for a provider or OAuth failure.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (ERNDL-1677).
type AuthFailureNotice struct {
	Category AuthErrorCategory `json:"category"`
	Message  string            `json:"message"`
	Action   string            `json:"action"`
	Detail   string            `json:"detail,omitempty"`
	Retry    string            `json:"retry"` // "same" | "choose" | "reauth"
	Status   int               `json:"status,omitempty"`
}

var (
	statusPattern      = regexp.MustCompile(`(?i)(?:^|\bstatus[= ]|\bHTTP\s+|\(HTTP\s+|\(status\s+|\()([1-5]\d\d)\b`)
	oauthCodePattern   = regexp.MustCompile(`(?i)\b(?:device flow failed|oauth[^:]*failed|authorization failed)\s*:\s*([a-z_]+)`)
	portTakenPattern   = regexp.MustCompile(`(?i)^Port\s+\d+\s+is in use\b`)
	callbackURLPattern = regexp.MustCompile(`(?i)^The pasted callback URL must start with http://\S+$`)
)

func providerDisplayName(provider string) string {
	p := strings.TrimSpace(provider)
	if p == "" {
		return "the provider"
	}
	return p
}

// ExtractHTTPStatus extracts a 3-digit HTTP status code from a provider/OAuth failure string if present.
func ExtractHTTPStatus(raw string) int {
	m := statusPattern.FindStringSubmatch(raw)
	if len(m) < 2 {
		return 0
	}
	var code int
	for i := 0; i < len(m[1]); i++ {
		code = code*10 + int(m[1][i]-'0')
	}
	return code
}

// ScrubPublicAuthError strips raw server response bodies (JSON/HTML/tokens) from provider/OAuth errors
// so upstream endpoint payloads never reach the browser (ERNDL-1677 publicText parity).
func ScrubPublicAuthError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if portTakenPattern.MatchString(s) {
		return "OAuth callback port in use"
	}
	if callbackURLPattern.MatchString(s) {
		return "Invalid callback URL"
	}
	if m := oauthCodePattern.FindStringSubmatch(s); len(m) >= 2 {
		return "OAuth error: " + strings.ToLower(m[1])
	}
	if status := ExtractHTTPStatus(s); status > 0 {
		return fmt.Sprintf("HTTP %d", status)
	}
	// Drop anything that looks like serialized JSON or HTML from a token/API endpoint.
	if idx := strings.IndexAny(s, "{[<"); idx >= 0 {
		prefix := strings.TrimSpace(s[:idx])
		if prefix == "" {
			return ""
		}
		s = strings.TrimRight(prefix, ": -")
	}
	if len(s) > 120 {
		s = strings.TrimSpace(s[:120]) + "…"
	}
	return s
}

// RewriteAuthProviderError maps raw provider, API-key, or OAuth errors into a clear,
// actionable AuthFailureNotice without leaking raw server response bodies.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts & messages.ts (ERNDL-1677).
func RewriteAuthProviderError(provider, rawErr string) AuthFailureNotice {
	prov := providerDisplayName(provider)
	raw := strings.TrimSpace(rawErr)
	lower := strings.ToLower(raw)
	status := ExtractHTTPStatus(raw)
	detail := ScrubPublicAuthError(raw)

	// 1. Expired token / state mismatch / clock drift / device code expiry.
	switch {
	case strings.Contains(lower, "state mismatch") || strings.Contains(lower, "oauth state"):
		return AuthFailureNotice{
			Category: AuthErrorExpiredToken,
			Message:  fmt.Sprintf("That sign-in code or address for %s is from an earlier attempt.", prov),
			Action:   "Try signing in again and paste the new code or redirect address.",
			Detail:   detail,
			Retry:    "same",
			Status:   status,
		}
	case strings.Contains(lower, "clock drift") || strings.Contains(lower, "slow_down"):
		return AuthFailureNotice{
			Category: AuthErrorExpiredToken,
			Message:  fmt.Sprintf("The code ran out before %s confirmed your sign-in (clock drift).", prov),
			Action:   "Check this device's system clock, then try signing in again.",
			Detail:   detail,
			Retry:    "same",
			Status:   status,
		}
	case strings.Contains(lower, "expired_token") ||
		strings.Contains(lower, "token expired") ||
		strings.Contains(lower, "token has expired") ||
		strings.Contains(lower, "session expired") ||
		strings.Contains(lower, "authorization expired") ||
		strings.Contains(lower, "code expired") ||
		strings.Contains(lower, "refresh token") ||
		strings.Contains(lower, "re-authenticate"):
		return AuthFailureNotice{
			Category: AuthErrorExpiredToken,
			Message:  fmt.Sprintf("Your %s sign-in or token expired.", prov),
			Action:   "Sign in again to refresh credentials.",
			Detail:   detail,
			Retry:    "reauth",
			Status:   status,
		}
	}

	// 2. Invalid API key (check before generic 401/403 so key errors give key-specific guidance).
	if strings.Contains(lower, "invalid_api_key") ||
		strings.Contains(lower, "invalid api key") ||
		strings.Contains(lower, "incorrect api key") ||
		strings.Contains(lower, "invalid x-api-key") ||
		strings.Contains(lower, "api key not valid") ||
		strings.Contains(lower, "api_key_invalid") ||
		strings.Contains(lower, "did not issue an api key") {
		return AuthFailureNotice{
			Category: AuthErrorInvalidAPIKey,
			Message:  fmt.Sprintf("%s rejected the API key.", prov),
			Action:   "Check the key in Secrets & Providers or sign in again.",
			Detail:   detail,
			Retry:    "choose",
			Status:   status,
		}
	}

	// 3. Rate limit (429 / quota / too many requests).
	if status == 429 ||
		strings.Contains(lower, "rate_limit") ||
		strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "insufficient_quota") ||
		strings.Contains(lower, "quota exceeded") {
		return AuthFailureNotice{
			Category: AuthErrorRateLimited,
			Message:  fmt.Sprintf("%s rate limit reached (HTTP 429).", prov),
			Action:   "Wait a moment or switch to another model or provider, then try again.",
			Detail:   detail,
			Retry:    "same",
			Status:   429,
		}
	}

	// 4. 401 / 403 unauthorized / forbidden / access denied.
	if status == 401 ||
		status == 403 ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "authentication_error") ||
		strings.Contains(lower, "permission_error") ||
		strings.Contains(lower, "access_denied") ||
		strings.Contains(lower, "was denied") ||
		strings.Contains(lower, "refused to sign") {
		if status == 0 {
			status = 401
		}
		return AuthFailureNotice{
			Category: AuthErrorUnauthorized,
			Message:  fmt.Sprintf("%s refused authorization (HTTP %d).", prov, status),
			Action:   "Verify your credentials or account permissions and sign in again.",
			Detail:   detail,
			Retry:    "reauth",
			Status:   status,
		}
	}

	// 5. Timeout / network unreachable.
	if status == 408 ||
		status == 502 ||
		status == 503 ||
		status == 504 ||
		strings.Contains(lower, "timed out") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "fetch failed") ||
		strings.Contains(lower, "econnrefused") ||
		strings.Contains(lower, "enotfound") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "network") ||
		strings.Contains(lower, "unreachable") ||
		strings.Contains(lower, "dial tcp") {
		return AuthFailureNotice{
			Category: AuthErrorNetwork,
			Message:  fmt.Sprintf("Could not reach %s (network or timeout).", prov),
			Action:   "Check your network connection and try again.",
			Detail:   detail,
			Retry:    "choose",
			Status:   status,
		}
	}

	// 6. Port / callback address issues during OAuth.
	if portTakenPattern.MatchString(raw) {
		return AuthFailureNotice{
			Category: AuthErrorRefused,
			Message:  fmt.Sprintf("Another sign-in to %s is already waiting for a browser callback.", prov),
			Action:   "Finish or cancel the other sign-in, then try again.",
			Detail:   detail,
			Retry:    "same",
			Status:   status,
		}
	}

	// Fallback: never return raw upstream server payloads.
	msg := fmt.Sprintf("Signing in to %s failed.", prov)
	if status > 0 {
		msg = fmt.Sprintf("%s returned HTTP %d.", prov, status)
	}
	return AuthFailureNotice{
		Category: AuthErrorUnknown,
		Message:  msg,
		Action:   "Try signing in again or check Secrets & Providers.",
		Detail:   detail,
		Retry:    "choose",
		Status:   status,
	}
}
