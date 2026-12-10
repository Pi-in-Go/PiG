// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/src/api/google-interactions-errors.ts.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
)

// GoogleInteractionsError is what the user sees for a non-2xx Interactions API response,
// and whether the request fails at once instead of going through the shared retry rules.
type GoogleInteractionsError struct {
	Message string
	Final   bool
}

// GoogleInteractionsErrorInput is the HTTP response metadata classified by ClassifyGoogleInteractionsError.
type GoogleInteractionsErrorInput struct {
	Status  int
	Headers http.Header
	Body    string
	ModelID string
}

type googleInteractionsErrorBody struct {
	message string
	reason  string
	quota   *googleInteractionsQuota
}

type googleInteractionsQuota struct {
	allowance bool
	hasLimit  bool
	limit     float64
}

type googleInteractionsRateLimitKind int

const (
	googleInteractionsRateLimitPerMinute googleInteractionsRateLimitKind = iota
	googleInteractionsRateLimitNotOnPlan
	googleInteractionsRateLimitAllowance
)

type googleInteractionsRateLimit struct {
	kind            googleInteractionsRateLimitKind
	explained       bool
	hasResetSeconds bool
	resetSeconds    float64
}

const (
	googleInteractionsUpgradeURL      = "https://ai.dev/ultra"
	googleInteractionsGuideURL        = "https://ai.dev/connect"
	googleInteractionsSignInAgain     = "Run /login to sign in again."
	googleInteractionsMinResetSeconds = 300.0 // upstream: packages/ai/src/api/google-interactions-errors.ts:formatResetDuration
)

var (
	googleInteractionsAllowanceRe   = lazyregexp.NewJSIgnoreCase(`reached (?:your monthly|today's) .*?(?:allowance|limit)`)
	googleInteractionsSanitizedRe   = lazyregexp.NewJSIgnoreCase(`rate limit exceeded(?: for model \S+)? \((?:limit: (\d+) )?(?:tokens|requests|usage|allowance) per (?:month|day)\)`)
	googleInteractionsNotSupported  = lazyregexp.NewJSIgnoreCase(`not supported for per-user quota|(?:isn't|aren't) supported for this request`)
	googleInteractionsScopeRe       = lazyregexp.NewJSIgnoreCase(`insufficient authentication scopes`)
	googleInteractionsClientUnauth  = lazyregexp.NewJSIgnoreCase(`oauth client is not authorized`)
	googleInteractionsAllowanceIDRe = lazyregexp.New(`Month|Per30Days|Week|PerDay`)
)

// ClassifyGoogleInteractionsError turns a non-2xx response from `:createPerUserQuota`
// into Google's message plus an actionable hint, and decides whether a 429 must not be retried.
func ClassifyGoogleInteractionsError(input GoogleInteractionsErrorInput) GoogleInteractionsError {
	parsed := parseGoogleInteractionsErrorBody(input.Body)
	joinMessage := func(hint string) string {
		var parts []string
		parts = append(parts, strconv.Itoa(input.Status))
		if parsed.message != "" {
			parts = append(parts, parsed.message)
		}
		if hint != "" {
			parts = append(parts, hint)
		}
		return strings.Join(parts, " ")
	}

	if input.Status == http.StatusTooManyRequests {
		limit := classifyGoogleInteractionsRateLimit(parsed, input.Headers)
		switch limit.kind {
		case googleInteractionsRateLimitPerMinute:
			return GoogleInteractionsError{Message: joinMessage(""), Final: false}
		case googleInteractionsRateLimitNotOnPlan:
			return GoogleInteractionsError{Message: joinMessage(googleInteractionsNotOnPlan(input.ModelID)), Final: true}
		case googleInteractionsRateLimitAllowance:
			resetsIn := ""
			if limit.hasResetSeconds {
				resetsIn = formatGoogleInteractionsDuration(limit.resetSeconds)
			}
			learnMore := "Learn more: " + googleInteractionsGuideURL
			var hint string
			if limit.explained {
				if resetsIn != "" {
					hint = "Resets in " + resetsIn + ". " + learnMore
				} else {
					hint = learnMore
				}
			} else {
				if resetsIn != "" {
					hint = fmt.Sprintf("Monthly Google AI Ultra allowance reached (resets in %s). Use a Gemini API key until then. %s", resetsIn, learnMore)
				} else {
					hint = fmt.Sprintf("Monthly Google AI Ultra allowance reached. Use a Gemini API key until then. %s", learnMore)
				}
			}
			return GoogleInteractionsError{Message: joinMessage(hint), Final: true}
		}
	}

	return GoogleInteractionsError{Message: joinMessage(googleInteractionsHintFor(input.Status, parsed, input.ModelID)), Final: false}
}

func classifyGoogleInteractionsRateLimit(errBody googleInteractionsErrorBody, headers http.Header) googleInteractionsRateLimit {
	var wait float64
	hasWait := false
	if headers != nil {
		if raw := strings.TrimSpace(headers.Get("Retry-After")); raw != "" {
			if parsed, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed >= 0 { //portlint:allow numbers HTTP Retry-After header seconds
				wait = parsed
				hasWait = true
			}
		}
	}
	allowanceMessage := googleInteractionsAllowanceRe.MatchString(errBody.message)
	sanitized := googleInteractionsSanitizedRe.FindStringSubmatch(errBody.message)
	upgradeOnly := strings.Contains(errBody.message, "Please upgrade your tier") &&
		!strings.Contains(errBody.message, "Please retry in") &&
		!hasWait
	if (len(sanitized) > 1 && sanitized[1] == "0") ||
		(!allowanceMessage && ((errBody.quota != nil && errBody.quota.hasLimit && errBody.quota.limit == 0) || upgradeOnly)) {
		return googleInteractionsRateLimit{kind: googleInteractionsRateLimitNotOnPlan}
	}
	if allowanceMessage || sanitized != nil || (errBody.quota != nil && errBody.quota.allowance) || (hasWait && wait >= googleInteractionsMinResetSeconds) {
		res := googleInteractionsRateLimit{
			kind:      googleInteractionsRateLimitAllowance,
			explained: allowanceMessage,
		}
		if hasWait && wait >= googleInteractionsMinResetSeconds {
			res.hasResetSeconds = true
			res.resetSeconds = wait
		}
		return res
	}
	return googleInteractionsRateLimit{kind: googleInteractionsRateLimitPerMinute}
}

func googleInteractionsHintFor(status int, errBody googleInteractionsErrorBody, modelID string) string {
	if status == http.StatusBadRequest && googleInteractionsNotSupported.MatchString(errBody.message) {
		return googleInteractionsNotOnPlan(modelID)
	}
	if status == http.StatusUnauthorized {
		return googleInteractionsSignInAgain
	}
	if status == http.StatusForbidden && (errBody.reason == "ACCESS_TOKEN_SCOPE_INSUFFICIENT" || googleInteractionsScopeRe.MatchString(errBody.message)) {
		return googleInteractionsSignInAgain
	}
	if status == http.StatusForbidden && (errBody.reason == "SERVICE_DISABLED" || googleInteractionsClientUnauth.MatchString(errBody.message)) {
		return "The Google AI Ultra plan is currently unavailable in Pi."
	}
	if status == http.StatusPaymentRequired || status == http.StatusForbidden {
		return fmt.Sprintf("Your Google account does not have an eligible Google AI Ultra plan. Upgrade at %s, or use a Gemini API key.", googleInteractionsUpgradeURL)
	}
	return ""
}

func googleInteractionsNotOnPlan(modelID string) string {
	return modelID + " is not available on the Google AI Ultra plan. Choose another model."
}

func formatGoogleInteractionsDuration(seconds float64) string {
	totalMinutes := int(math.Ceil(seconds / 60)) //portlint:allow numbers positive finite duration seconds
	days := totalMinutes / 1440                  //portlint:allow numbers integer minutes to days
	hours := (totalMinutes % 1440) / 60          //portlint:allow numbers integer minutes to hours
	minutes := totalMinutes % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func parseGoogleInteractionsErrorBody(body string) googleInteractionsErrorBody {
	trimmed := strings.TrimSpace(body)
	rawJSON := ""
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		rawJSON = trimmed
	} else {
		dec := newSSEDecoder(strings.NewReader(trimmed))
		if dec.Next() {
			rawJSON = strings.TrimSpace(dec.Event().Data)
		}
	}
	if rawJSON == "" {
		return googleInteractionsErrorBody{message: trimmed}
	}

	type quotaViolation struct {
		QuotaID    string          `json:"quotaId"`
		QuotaValue json.RawMessage `json:"quotaValue"`
	}
	type errorDetail struct {
		Type       string           `json:"@type"`
		Reason     string           `json:"reason"`
		Violations []quotaViolation `json:"violations"`
	}
	type errorPayload struct {
		Message *string       `json:"message"`
		Details []errorDetail `json:"details"`
	}
	type errorEnvelope struct {
		Error *errorPayload `json:"error"`
	}
	var env errorEnvelope
	if strings.HasPrefix(rawJSON, "[") {
		var list []errorEnvelope
		if err := json.Unmarshal([]byte(rawJSON), &list); err != nil || len(list) == 0 {
			return googleInteractionsErrorBody{message: trimmed}
		}
		env = list[0]
	} else if err := json.Unmarshal([]byte(rawJSON), &env); err != nil {
		return googleInteractionsErrorBody{message: trimmed}
	}
	if env.Error == nil || env.Error.Message == nil {
		return googleInteractionsErrorBody{message: trimmed}
	}

	res := googleInteractionsErrorBody{message: *env.Error.Message}
	for _, detail := range env.Error.Details {
		if res.reason == "" && strings.HasSuffix(detail.Type, "google.rpc.ErrorInfo") && detail.Reason != "" {
			res.reason = detail.Reason
		}
		if res.quota == nil && strings.HasSuffix(detail.Type, "google.rpc.QuotaFailure") {
			var chosen *quotaViolation
			chosenAllowance := false
			for i := range detail.Violations {
				v := &detail.Violations[i]
				if googleInteractionsAllowanceIDRe.MatchString(v.QuotaID) {
					chosen = v
					chosenAllowance = true
					break
				}
				if chosen == nil {
					chosen = v
				}
			}
			if chosen != nil {
				q := &googleInteractionsQuota{allowance: chosenAllowance}
				if len(chosen.QuotaValue) > 0 {
					var num float64
					var str string
					if err := json.Unmarshal(chosen.QuotaValue, &num); err == nil {
						if !math.IsNaN(num) && !math.IsInf(num, 0) {
							q.hasLimit = true
							q.limit = num
						}
					} else if err := json.Unmarshal(chosen.QuotaValue, &str); err == nil {
						if s := strings.TrimSpace(str); s != "" {
							if parsedVal, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(parsedVal) && !math.IsInf(parsedVal, 0) { //portlint:allow numbers quotaValue decimal string from Google RPC QuotaFailure
								q.hasLimit = true
								q.limit = parsedVal
							}
						}
					}
				}
				res.quota = q
			}
		}
	}
	return res
}
