package ai

// Ports packages/ai/src/auth/types.ts (AuthInteraction, AuthPrompt and AuthEvent).

import (
	"context"
	"encoding/json"
)

type AuthType = CredentialType

// AuthPrompt is a closed login-prompt union. The callback context carries the per-prompt signal.
type AuthPrompt interface {
	authPrompt()
	Type() string
}
type AuthTextPrompt struct {
	Message     string `json:"message"`
	Placeholder string `json:"placeholder,omitempty"`
}
type AuthSecretPrompt struct {
	Message     string `json:"message"`
	Placeholder string `json:"placeholder,omitempty"`
}
type AuthManualCodePrompt struct {
	Message     string `json:"message"`
	Placeholder string `json:"placeholder,omitempty"`
}
type AuthSelectOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}
type AuthSelectPrompt struct {
	Message string             `json:"message"`
	Options []AuthSelectOption `json:"options"`
	// Default is the option ID an app may pick without asking, or a CLI may preselect.
	Default string `json:"default,omitempty"`
}

func (AuthTextPrompt) authPrompt()        {}
func (AuthSecretPrompt) authPrompt()      {}
func (AuthManualCodePrompt) authPrompt()  {}
func (AuthSelectPrompt) authPrompt()      {}
func (AuthTextPrompt) Type() string       { return "text" }
func (AuthSecretPrompt) Type() string     { return "secret" }
func (AuthManualCodePrompt) Type() string { return "manual_code" }
func (AuthSelectPrompt) Type() string     { return "select" }

type AuthInfoLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}
type AuthEvent interface {
	authEvent()
	Type() string
}
type AuthInfoEvent struct {
	Message string         `json:"message"`
	Links   []AuthInfoLink `json:"links,omitempty"`
}
type AuthURLEvent struct {
	URL          string `json:"url"`
	Instructions string `json:"instructions,omitempty"`
}
type AuthDeviceCodeEvent struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	// VerificationURIComplete is VerificationURI with the code filled in, when the provider names one.
	VerificationURIComplete string `json:"verificationUriComplete,omitempty"`
	// OpenBrowserOnConfirm offers best-effort browser opening on user confirmation; nil (Pi's undefined) means true, and clients may ignore it.
	OpenBrowserOnConfirm *bool `json:"openBrowserOnConfirm,omitempty"`
	// CopyCodeOnConfirm offers copying UserCode on user confirmation, replacing the clipboard; nil (Pi's undefined) means true.
	CopyCodeOnConfirm *bool    `json:"copyCodeOnConfirm,omitempty"`
	IntervalSeconds   *float64 `json:"intervalSeconds,omitempty"`
	ExpiresInSeconds  *float64 `json:"expiresInSeconds,omitempty"`
}
type AuthProgressEvent struct {
	Message string `json:"message"`
}

func (AuthInfoEvent) authEvent()         {}
func (AuthURLEvent) authEvent()          {}
func (AuthDeviceCodeEvent) authEvent()   {}
func (AuthProgressEvent) authEvent()     {}
func (AuthInfoEvent) Type() string       { return "info" }
func (AuthURLEvent) Type() string        { return "auth_url" }
func (AuthDeviceCodeEvent) Type() string { return "device_code" }
func (AuthProgressEvent) Type() string   { return "progress" }

// AuthRedirectAccepts is a closed union describing addresses a login flow can send the browser back to,
// as its provider accepts them.
//
// Ports packages/ai/src/auth/types.ts (AuthRedirectAccepts).
type AuthRedirectAccepts interface {
	authRedirectAccepts()
	Type() string
}

// AuthRedirectExact accepts only this exact redirect URI, e.g. "http://localhost:1455/auth/callback".
type AuthRedirectExact struct {
	URI string `json:"uri"`
}

// AuthRedirectLoopback accepts any http://localhost or http://127.0.0.1 address with an explicit port;
// with Path non-empty, only that path.
type AuthRedirectLoopback struct {
	Path string `json:"path,omitempty"`
}

// AuthRedirectAny accepts any https address, or a loopback address as for AuthRedirectLoopback.
type AuthRedirectAny struct{}

func (AuthRedirectExact) authRedirectAccepts()    {}
func (AuthRedirectLoopback) authRedirectAccepts() {}
func (AuthRedirectAny) authRedirectAccepts()      {}
func (AuthRedirectExact) Type() string            { return "exact" }
func (AuthRedirectLoopback) Type() string         { return "loopback" }
func (AuthRedirectAny) Type() string              { return "any" }

// AuthRedirectRequest is a login flow's request to the app to catch the browser's redirect for it.
// The context passed to CatchRedirect is cancelled once the flow no longer waits for the redirect.
type AuthRedirectRequest struct {
	Accepts AuthRedirectAccepts `json:"accepts"`
	// State is the state parameter the redirect carries; nil when the provider sends none.
	State *string `json:"state,omitempty"`
}

// AuthRedirect is a redirect the app catches for a login flow.
type AuthRedirect struct {
	// URI is the address the flow puts into the authorization request; one of the request's Accepts.
	URI string
	// Wait resolves with the full address the browser reached (with code and state, or error).
	Wait func(ctx context.Context) (string, error)
}

// AuthInteraction supplies awaited prompts and synchronous notifications. Login receives its owning context separately.
type AuthInteraction struct {
	Prompt func(context.Context, AuthPrompt) (string, error)
	Notify func(AuthEvent)
	// CatchRedirect is optional: the app catches the browser's redirect for a browser sign-in itself.
	// Returning (nil, nil) means it cannot catch this request; the flow then listens itself.
	CatchRedirect func(ctx context.Context, request AuthRedirectRequest) (*AuthRedirect, error)
}

func marshalAuthVariant(kind string, value any) ([]byte, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	tag, err := json.Marshal(kind)
	if err != nil {
		return nil, err
	}
	out := append([]byte(`{"type":`), tag...)
	if len(body) > 2 {
		out = append(out, ',')
		out = append(out, body[1:]...)
	} else {
		out = append(out, '}')
	}
	return out, nil
}
func (value AuthTextPrompt) MarshalJSON() ([]byte, error) {
	type fields AuthTextPrompt
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthSecretPrompt) MarshalJSON() ([]byte, error) {
	type fields AuthSecretPrompt
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthManualCodePrompt) MarshalJSON() ([]byte, error) {
	type fields AuthManualCodePrompt
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthSelectPrompt) MarshalJSON() ([]byte, error) {
	type fields AuthSelectPrompt
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthInfoEvent) MarshalJSON() ([]byte, error) {
	type fields AuthInfoEvent
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthURLEvent) MarshalJSON() ([]byte, error) {
	type fields AuthURLEvent
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthDeviceCodeEvent) MarshalJSON() ([]byte, error) {
	type fields AuthDeviceCodeEvent
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthProgressEvent) MarshalJSON() ([]byte, error) {
	type fields AuthProgressEvent
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthRedirectExact) MarshalJSON() ([]byte, error) {
	type fields AuthRedirectExact
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthRedirectLoopback) MarshalJSON() ([]byte, error) {
	type fields AuthRedirectLoopback
	return marshalAuthVariant(value.Type(), fields(value))
}
func (value AuthRedirectAny) MarshalJSON() ([]byte, error) {
	type fields AuthRedirectAny
	return marshalAuthVariant(value.Type(), fields(value))
}
