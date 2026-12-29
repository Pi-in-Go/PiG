package roamauth

import (
	"regexp"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Said matches a literal pi-ai string or a compiled regular expression.
// When KeepGroup is true, submatch[1] is the matched prefix kept by PublicText (porting JS lookahead patterns).
type Said struct {
	Exact     string
	Pattern   *regexp.Regexp
	KeepGroup bool
}

func saidExact(s string) Said { return Said{Exact: s} }

func saidRegex(expr string) Said {
	return Said{Pattern: regexp.MustCompile(expr)}
}

// saidRegexKeepPrefix compiles a pattern whose first capture group is the prefix kept by PublicText
// (replacing JS positive lookahead `(?=...)` which RE2 does not support).
func saidRegexKeepPrefix(expr string) Said {
	return Said{Pattern: regexp.MustCompile(expr), KeepGroup: true}
}

func (s Said) match(input string) (string, bool) {
	if s.Pattern == nil {
		if input == s.Exact {
			return input, true
		}
		return "", false
	}
	if s.KeepGroup {
		m := s.Pattern.FindStringSubmatch(input)
		if len(m) < 2 {
			return "", false
		}
		return m[1], true
	}
	m := s.Pattern.FindString(input)
	if m == "" && !s.Pattern.MatchString(input) {
		return "", false
	}
	return m, true
}

func (s Said) matches(input string) bool {
	if s.Pattern == nil {
		return input == s.Exact
	}
	return s.Pattern.MatchString(input)
}

// Pasted describes what a flow asked the person to paste: a code alone or the final redirect address.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`Pasted`).
type Pasted string

const (
	PastedCode    Pasted = "code"
	PastedAddress Pasted = "address"
)

// RetryPolicy describes what "Try again" does after a failure: "same" or "choose".
type RetryPolicy string

const (
	RetrySame   RetryPolicy = "same"
	RetryChoose RetryPolicy = "choose"
)

// QuestionRule maps pi-ai's prompt text to an Auth message.
// PlaceholderTheirs keeps the flow's placeholder; otherwise technical placeholders are dropped.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`QuestionRule`).
type QuestionRule struct {
	Said              []Said
	As                func(provider string) contracts.MessageData
	PlaceholderTheirs bool
}

// OptionRule maps pi-ai's select option label to an Auth message.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`OptionRule`).
type OptionRule struct {
	Said []Said
	As   func() contracts.MessageData
}

// NoteRule maps pi-ai's notice/instruction text to an Auth message, or marks it hidden.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`NoteRule`).
type NoteRule struct {
	Said     []Said
	Hidden   bool
	As       func(provider string) contracts.MessageData
	AsksCode bool
}

// FailureRule maps pi-ai's error text to an Auth message, detail visibility, and retry policy.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`FailureRule`).
type FailureRule struct {
	Said  []Said
	As    func(provider string, pasted Pasted) contracts.MessageData
	Shown bool
	Retry RetryPolicy
}

// Failure is a known pi-ai failure as the person reads it.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`Failure`).
type Failure struct {
	Message contracts.MessageData
	Detail  string
	Retry   RetryPolicy
}

// Questions lists the questions pi-ai's flows ask (a prompt's message).
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`QUESTIONS`).
var Questions = []QuestionRule{
	{
		Said: []Said{
			saidExact("Select Anthropic login method:"),
			saidExact("Select OpenAI Codex login method:"),
			saidExact("Sign in to Radius:"),
		},
		As: func(string) contracts.MessageData { return Message("chooseMethod") },
	},
	{
		Said:              []Said{saidExact("GitHub Enterprise URL/domain (blank for github.com)")},
		As:                func(string) contracts.MessageData { return Message("enterpriseAddress") },
		PlaceholderTheirs: true,
	},
	{
		Said: []Said{saidExact("Paste the code Anthropic shows after you sign in:")},
		As:   func(provider string) contracts.MessageData { return Message("pasteProviderCode", provider) },
	},
	{
		Said: []Said{
			saidExact("Complete login in your browser, or paste the authorization code / redirect URL here:"),
			saidExact("Complete login in your browser, or paste the final redirect URL here:"),
			saidExact("Complete sign-in in your browser, or paste the authorization code / redirect URL here:"),
		},
		As: func(string) contracts.MessageData { return Message("pasteAddress") },
	},
}

// Options lists the choices of pi-ai's questions (an option's label).
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`OPTIONS`).
var Options = []OptionRule{
	{
		Said: []Said{
			saidExact("Browser login (default)"),
			saidExact("Sign in with browser (recommended)"),
		},
		As: func() contracts.MessageData { return Message("withBrowser") },
	},
	{
		Said: []Said{saidExact("Copy code login (headless)")},
		As:   func() contracts.MessageData { return Message("pasteCode") },
	},
	{
		Said: []Said{
			saidExact("Device code login (headless)"),
			saidExact("Sign in with device code (when signing in from another device)"),
		},
		As: func() contracts.MessageData { return Message("codeElsewhere") },
	},
}

// Notes lists what pi-ai's flows tell on the way (an address's instructions, progress).
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`NOTES`).
var Notes = []NoteRule{
	{
		Said:     []Said{saidExact("Complete login in your browser, then copy the code Anthropic shows and paste it here.")},
		Hidden:   true,
		AsksCode: true,
	},
	{
		Said: []Said{
			saidExact("Complete login in your browser. If the browser is on another machine, paste the final redirect URL here."),
			saidExact("A browser window should open. Complete login to finish."),
			saidExact("Complete sign-in in your browser. If the callback does not complete, paste the final redirect URL here."),
			saidExact("Complete sign-in in your browser. If the browser is on another machine, paste the final redirect URL here."),
			saidExact("Continue in your browser."),
		},
		Hidden: true,
	},
	{
		Said: []Said{
			saidExact("Exchanging authorization code for tokens..."),
			saidExact("Exchanging authorization code for an API key..."),
		},
		As: func(string) contracts.MessageData { return Message("finishing") },
	},
	{
		Said: []Said{
			saidRegex(`^Listening for OAuth callback on http://\S+$`),
			saidRegex(`^Listening for OpenRouter OAuth callback on http://\S+$`),
		},
		As: func(string) contracts.MessageData { return Message("waitingForYou") },
	},
	{
		Said: []Said{saidExact("Enabling models...")},
		As:   func(string) contracts.MessageData { return Message("enablingModels") },
	},
	{
		Said: []Said{saidExact("Enabling Meta Model API access...")},
		As:   func(provider string) contracts.MessageData { return Message("enablingAccess", provider) },
	},
}

// Failures lists how pi-ai's flows fail (an error's message), first match wins.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`FAILURES`).
var Failures = []FailureRule{
	{
		Said: []Said{saidExact("OAuth state mismatch"), saidExact("State mismatch")},
		As: func(_ string, pasted Pasted) contracts.MessageData {
			if pasted == PastedCode {
				return Message("olderCode")
			}
			return Message("olderAddress")
		},
		Retry: RetrySame,
	},
	{
		Said: []Said{saidExact("Missing authorization code")},
		As: func(provider string, pasted Pasted) contracts.MessageData {
			if pasted == PastedCode {
				return Message("noCode", provider)
			}
			return Message("noCodeInAddress", provider)
		},
		Retry: RetrySame,
	},
	{
		Said:  []Said{saidExact("Paste the full callback URL from the browser"), saidExact("Missing OAuth state")},
		As:    func(string, Pasted) contracts.MessageData { return Message("wholeAddress") },
		Retry: RetrySame,
	},
	{
		Said:  []Said{saidRegex(`^The pasted callback URL must start with http://\S+$`)},
		As:    func(string, Pasted) contracts.MessageData { return Message("otherAddress") },
		Retry: RetrySame,
	},
	{
		Said:  []Said{saidRegex(`^Port \d+ is in use, probably by an unfinished login in another pi session or by the Codex CLI\.`)},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("portTaken", provider) },
		Retry: RetrySame,
	},
	{
		Said:  []Said{saidExact("Invalid GitHub Enterprise URL/domain")},
		As:    func(string, Pasted) contracts.MessageData { return Message("notEnterprise") },
		Retry: RetrySame,
	},
	{
		Said: []Said{
			saidExact("Device flow timed out after one or more slow_down responses. This is often caused by clock drift in WSL or VM environments. Please sync or restart the VM clock and try again."),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("clockDrift", provider) },
		Retry: RetrySame,
	},
	{
		Said: []Said{
			saidExact("Device flow timed out"),
			saidExact("Kimi Code device authorization expired. Please restart login."),
			saidExact("xAI device code expired"),
			saidExact("Device authorization expired."),
			saidExact("Meta device authorization expired. Please restart login."),
			saidRegexKeepPrefix(`^(Device flow failed: expired_token)(?:: |$)`),
		},
		As:    func(string, Pasted) contracts.MessageData { return Message("codeRanOut") },
		Retry: RetrySame,
	},
	{
		Said: []Said{
			saidExact("Kimi Code login was denied."),
			saidExact("xAI device authorization was denied"),
			saidExact("Device authorization was denied."),
			saidExact("Meta login was denied."),
			saidRegexKeepPrefix(`^(Device flow failed: access_denied)(?:: |$)`),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("declined", provider) },
		Retry: RetrySame,
	},
	{
		Said:  []Said{saidExact("Login cancelled")},
		As:    func(string, Pasted) contracts.MessageData { return Message("cancelled") },
		Retry: RetrySame,
	},
	{
		Said: []Said{
			saidExact("OpenRouter sign-in timed out"),
			saidExact("OpenRouter OAuth token exchange timed out"),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("slowAnswer", provider) },
		Retry: RetryChoose,
	},
	{
		Said:  []Said{saidExact("OAuth callback did not complete.")},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("noReturn", provider) },
		Retry: RetryChoose,
	},
	{
		Said: []Said{
			saidExact("OpenAI Codex device code login is not enabled for this server. Use browser login or verify the server URL."),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("noCodeSignIn", provider) },
		Retry: RetryChoose,
	},
	{
		Said:  []Said{saidRegex(`^Meta did not issue an API key\.(?: Complete setup at https?://\S+)?$`)},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("noApiKey", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
	{
		Said:  []Said{saidRegex(`^Meta session expired \(status \d+\)\.`)},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("notAccepted", provider) },
		Retry: RetryChoose,
	},
	{
		Said: []Said{
			saidRegex(`^Token exchange request failed\.`),
			saidRegex(`^OpenAI Codex token exchange failed \(\d+\)`),
			saidRegex(`^OpenAI OAuth token request failed \(\d+\)`),
			saidRegex(`^OpenRouter OAuth key exchange failed \(HTTP \d+\)`),
			saidRegexKeepPrefix(`^(Radius OAuth token request failed)(?:: |$)`),
			saidRegex(`^Meta API key mint failed with status \d+`),
			saidRegex(`^OpenAI Codex device code request failed with status \d+`),
			saidRegex(`^OpenAI Codex device auth failed with status \d+`),
			saidRegex(`^Kimi Code device authorization failed with status \d+`),
			saidRegex(`^Kimi Code device token request failed with status \d+`),
			saidRegex(`^Kimi Code device token request failed \(status \d+\)`),
			saidRegex(`^Meta device authorization failed with status \d+`),
			saidRegex(`^Meta device token request failed with status \d+`),
			saidRegexKeepPrefix(`^(Radius OAuth device authorization failed)(?:: |$)`),
			saidRegexKeepPrefix(`^(Could not load Radius OAuth config from \S+: \d{3})(?: |$)`),
			saidRegex(`^xAI OAuth device (?:authorization|token polling) failed \(HTTP \d+\)`),
			saidRegexKeepPrefix(`^(Device flow failed: [a-z_]+)(?:: |$)`),
			saidRegexKeepPrefix(`^(\d{3})(?:(?: [A-Za-z' -]*)?: |$)`),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("notCompleted", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
	{
		Said: []Said{
			saidRegex(`^ChatGPT authorization failed: [a-z_]+`),
			saidRegexKeepPrefix(`^((?:Anthropic|OpenAI|OpenRouter|Radius) authorization failed)(?:: |$)`),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("refused", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
	{
		Said: []Said{
			saidRegexKeepPrefix(`^(Invalid OpenAI Codex device code response)(?:: |$)`),
			saidRegexKeepPrefix(`^(Invalid OpenAI Codex device auth token response)(?:: |$)`),
			saidRegexKeepPrefix(`^(Invalid Kimi Code device authorization response)(?:: |$)`),
			saidRegexKeepPrefix(`^(Invalid Meta device authorization response)(?:: |$)`),
			saidRegexKeepPrefix(`^(OpenAI Codex token exchange response missing fields)(?:: |$)`),
			saidRegexKeepPrefix(`^(Kimi Code token poll response missing fields)(?:: |$)`),
			saidRegex(`^Token exchange returned invalid JSON\.`),
			saidRegex(`^Invalid xAI OAuth response field: [a-z_]+$`),
			saidRegex(`^xAI OAuth returned invalid JSON \(HTTP \d+\)$`),
			saidRegex(`^Invalid Radius OAuth config from https?://\S+$`),
			saidRegex(`^OpenAI OAuth token response has invalid [a-z_]+$`),
			saidRegex(`^OpenAI OAuth grant did not include \S+$`),
			saidExact("Invalid Copilot models response"),
			saidExact("Invalid device code response"),
			saidExact("Invalid device code response fields"),
			saidExact("Invalid device token response"),
			saidExact("Invalid Copilot token response"),
			saidExact("Invalid Copilot token response fields"),
			saidExact("Untrusted verification_uri in device code response"),
			saidExact("Untrusted verification URI in xAI OAuth response"),
			saidExact("Untrusted verification_uri in Radius OAuth device authorization response"),
			saidExact("Radius OAuth device authorization response is missing required fields"),
			saidExact("Failed to extract accountId from token"),
			saidExact("OpenAI OAuth token response must be an object"),
			saidExact("OpenAI OAuth token response did not contain an ID token"),
			saidExact("OpenAI OAuth registration callback did not contain an issued client ID"),
			saidExact("OpenRouter OAuth returned invalid JSON"),
			saidExact(`OpenRouter OAuth response carries no "key"`),
		},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("notUnderstood", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
	{
		Said:  []Said{saidExact("fetch failed")},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("unreachable", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
	{
		Said:  []Said{saidRegex(`^HTTP [1-5]\d\d$`)},
		As:    func(provider string, _ Pasted) contracts.MessageData { return Message("failedTo", provider) },
		Shown: true,
		Retry: RetryChoose,
	},
}

// QuestionOf maps question said to the person-facing message for provider; ok=false means show as the flow said it.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`questionOf`).
func QuestionOf(said, provider string) (contracts.MessageData, bool) {
	for i := range Questions {
		if matchesAny(Questions[i].Said, said) {
			return Questions[i].As(provider), true
		}
	}
	return contracts.MessageData{}, false
}

// PlaceholderOf returns the placeholder for question said: theirs when the rule keeps it or no rule matches; empty otherwise.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`placeholderOf`).
func PlaceholderOf(said, theirs string) string {
	for i := range Questions {
		if matchesAny(Questions[i].Said, said) {
			if Questions[i].PlaceholderTheirs {
				return theirs
			}
			return ""
		}
	}
	return theirs
}

// OptionOf maps choice said to the person-facing message; ok=false means show as the flow said it.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`optionOf`).
func OptionOf(said string) (contracts.MessageData, bool) {
	for i := range Options {
		if matchesAny(Options[i].Said, said) {
			return Options[i].As(), true
		}
	}
	return contracts.MessageData{}, false
}

// NoteResult represents the mapped outcome of NoteOf: either hidden, a mapped MessageData, or unmatched (Shown=false).
type NoteResult struct {
	Matched bool
	Hidden  bool
	Message contracts.MessageData
}

// NoteOf maps note said for provider: Matched=true & Hidden=true when omitted, Matched=true & Message when mapped,
// Matched=false when unknown (show as the flow said it).
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`noteOf`).
func NoteOf(said, provider string) NoteResult {
	for i := range Notes {
		if matchesAny(Notes[i].Said, said) {
			if Notes[i].Hidden {
				return NoteResult{Matched: true, Hidden: true}
			}
			return NoteResult{Matched: true, Message: Notes[i].As(provider)}
		}
	}
	return NoteResult{}
}

// PastedOf determines whether a flow that emitted notes asked the person to paste a code or an address.
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`pastedOf`).
func PastedOf(notes []string) Pasted {
	for _, note := range notes {
		for i := range Notes {
			if matchesAny(Notes[i].Said, note) && Notes[i].AsksCode {
				return PastedCode
			}
		}
	}
	return PastedAddress
}

// FailureOf maps failure said for provider after asking to paste pasted.
// Returns (Failure, true) when matched, or (zero, false) for a text no table lists (e.g. a flow's own words).
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`failureOf`).
func FailureOf(said, provider string, pasted Pasted) (Failure, bool) {
	rule, kept, ok := failureEntryOf(said)
	if !ok {
		return Failure{}, false
	}
	detail := ""
	if rule.Shown {
		detail = kept
	}
	return Failure{
		Message: rule.As(provider, pasted),
		Detail:  detail,
		Retry:   rule.Retry,
	}, true
}

var statusRe = regexp.MustCompile(`(?:^|\bstatus[= ]|\(HTTP |\(status |\()([1-5]\d\d)\b`)

// PublicText returns what of pi-ai's failure said may leave the server:
// a known rule's kept match, or at most "HTTP <code>" when an HTTP status is present, else "".
// Upstream: apps/p4/plugins/auth/pi-ai-texts.ts (`publicText`).
func PublicText(said string) string {
	if _, kept, ok := failureEntryOf(said); ok {
		return kept
	}
	if m := statusRe.FindStringSubmatch(said); len(m) >= 2 {
		return "HTTP " + m[1]
	}
	return ""
}

func failureEntryOf(said string) (*FailureRule, string, bool) {
	for i := range Failures {
		for _, known := range Failures[i].Said {
			if kept, ok := known.match(said); ok {
				return &Failures[i], kept, true
			}
		}
	}
	return nil, "", false
}

func matchesAny(patterns []Said, input string) bool {
	for _, s := range patterns {
		if s.matches(input) {
			return true
		}
	}
	return false
}
