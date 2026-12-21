// Package providers ports upstream apps/p4/plugins/providers (server and worker
// sides): the ModelProviderV1 interface, all 43 built-in provider thing kinds,
// remote and local Chord contracts, registries, Secrets-backed credential store
// with refresh lease serialization and crash recovery, interactive credential
// sign-in flows, per-account model cutting, session/workspace model sets, and
// session worker held-provider / ModelsInUse / models_list tool.
package providers

import (
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// PluginName is the providers plugin's declared name (`p4.providers`).
// Upstream: apps/p4/plugins/providers/plugin.ts:7.
const PluginName = "p4.providers"

// PluginID builds a `p4.providers.<short>` identifier.
// Upstream: apps/p4/plugins/providers/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}

// Branded ID types matching upstream apps/p4/plugins/providers/contract.ts and contract.server.ts.
type (
	// ModelID is a model's id within its model provider (pi-ai's Model.id).
	ModelID string
	// ProviderTypeID is a pi-ai provider's id (e.g. "anthropic").
	ProviderTypeID string
	// AttemptID is a sign-in attempt's id.
	AttemptID string
	// FlowName is a sign-in flow's name (a model provider kind's flow is named as the kind).
	FlowName string
	// PromptID is a sign-in question's id.
	PromptID string
	// ProviderID is a model provider thing's id (a thing implementing ModelProviderV1).
	ProviderID string
	// DeviceID is this Pi's OAuth device id.
	DeviceID string
	// OperationID is one credential write's id (its pending row's operation).
	OperationID string
)

// SignInMethod is how a model provider signs in: "api_key" or "oauth".
type SignInMethod string

const (
	SignInMethodAPIKey SignInMethod = "api_key"
	SignInMethodOAuth  SignInMethod = "oauth"
)

// ProviderStatus reports whether a model provider's last refresh worked.
type ProviderStatus string

const (
	ProviderStatusSignedIn    ProviderStatus = "signedIn"
	ProviderStatusSignInAgain ProviderStatus = "signInAgain"
)

// FlowOf returns the sign-in flow name of a model provider kind (named as the kind).
// Upstream: apps/p4/plugins/providers/contract.ts:54.
func FlowOf(kindName string) FlowName {
	return FlowName(kindName)
}

// Stable plugin error codes matching upstream apps/p4/plugins/providers.
var (
	NotOfferedCode        = PluginID("not-offered")
	SignInAgainCode       = PluginID("sign-in-again")
	AuthFailedCode        = PluginID("auth-failed")
	CredentialBusyCode    = PluginID("credential-busy")
	UnknownProviderCode   = PluginID("unknown")
	ProviderFailedCode    = PluginID("provider-failed")
	ModelsFailedCode      = PluginID("models-failed")
	CredentialInvalidCode = PluginID("credential-invalid")
	LoadingCode           = PluginID("loading")
	NoCodeErrorCode       = PluginID("no-code")
)

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	for i, p := range msg.Params {
		params[i] = p
	}
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

func pluginErrorWithMessage(code, text string, msg contracts.MessageData) *data.PluginError {
	return data.NewPluginError(code, text, delta.JsonObjectOf("message", messageDataToJSON(msg)))
}

// NotOfferedError returns the refusal of a model a provider does not offer (or an unlisted provider).
// Upstream: apps/p4/plugins/providers/session-models.ts:116.
func NotOfferedError(provider ProviderID, model ModelID) *data.PluginError {
	return pluginErrorWithMessage(
		NotOfferedCode,
		fmt.Sprintf("providers: %s offers no model %s here", provider, model),
		Message("notOffered"),
	)
}

// NeedsSignInError returns the sanitized error for a model provider that needs sign-in again.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:776.
func NeedsSignInError(provider ProviderID) *data.PluginError {
	return pluginErrorWithMessage(
		SignInAgainCode,
		fmt.Sprintf("providers: model provider %s needs a sign-in again", provider),
		Message("signInFirst"),
	)
}

// CredentialBusyError returns the refusal when another credential change is unresolved.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:592.
func CredentialBusyError() *data.PluginError {
	return pluginErrorWithMessage(
		CredentialBusyCode,
		"A credential replacement is unresolved",
		Message("credentialBusy"),
	)
}

// AuthFailedError returns the sanitized error when request auth resolution fails.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:654.
func AuthFailedError(provider ProviderID) *data.PluginError {
	return data.NewPluginError(
		AuthFailedCode,
		fmt.Sprintf("providers: model provider %s: its request auth failed", provider),
		nil,
	)
}

// UnknownProviderError returns the error for an unknown providerType.
func UnknownProviderError(providerType ProviderTypeID) *data.PluginError {
	return data.NewPluginError(
		UnknownProviderCode,
		fmt.Sprintf("providers: no provider %s here", providerType),
		nil,
	)
}

// ProviderFailedError returns the error when a provider loader fails.
func ProviderFailedError() *data.PluginError {
	return data.NewPluginError(ProviderFailedCode, "providers: its provider could not load", nil)
}

// ModelsFailedError returns the error when a provider's model cut throws/fails.
func ModelsFailedError() *data.PluginError {
	return data.NewPluginError(ModelsFailedCode, "providers: its provider could not tell its models", nil)
}

// CredentialInvalidError returns the error for a malformed or non-JSON credential.
func CredentialInvalidError(msg string) *data.PluginError {
	return data.NewPluginError(CredentialInvalidCode, msg, nil)
}

// LoadingError returns the error when session models are still loading.
func LoadingError(msg string, loading []ProviderID) *data.PluginError {
	var details delta.JsonValue
	if len(loading) > 0 {
		items := make([]any, len(loading))
		for i, id := range loading {
			items[i] = string(id)
		}
		details = delta.JsonObjectOf("loading", items)
	}
	return data.NewPluginError(LoadingCode, msg, details)
}

// NoCodeError returns the error when a worker has no request code registered for a kind.
func NoCodeError(kind string) *data.PluginError {
	return data.NewPluginError(NoCodeErrorCode, fmt.Sprintf("providers: no request code for %s", kind), nil)
}

// IsPluginError reports whether err is a *data.PluginError with the given code.
func IsPluginError(err error, code string) bool {
	var pe *data.PluginError
	return errors.As(err, &pe) && pe.Code == code
}

// InvalidArgsError returns a Chord invalid/args error with an optional person-facing MessageData.
func InvalidArgsError(msg string, personMsg ...contracts.MessageData) *data.ChordError {
	details := delta.JsonObjectOf("kind", "args")
	if len(personMsg) > 0 {
		details.Set("message", messageDataToJSON(personMsg[0]))
	}
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeInvalid,
		Message: msg,
		Details: details,
	}, nil)
}

// allowedModelsErrorCodes are pi-ai's fixed ModelsError codes allowed in logs.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:787.
var allowedModelsErrorCodes = map[ai.ModelsErrorCode]bool{
	ai.ModelsErrorModelSource:     true,
	ai.ModelsErrorModelValidation: true,
	ai.ModelsErrorProvider:        true,
	ai.ModelsErrorStream:          true,
	ai.ModelsErrorAuth:            true,
	ai.ModelsErrorOAuth:           true,
}

// NameOf returns a safe log label for err: "ModelsError(<code>)" for known pi-ai
// ModelsError codes, and "an error" for everything else so provider diagnostics
// or tokens are never leaked to logs.
// Upstream: apps/p4/plugins/providers/model-provider-store.ts:800.
func NameOf(err error) string {
	var me *ai.ModelsError
	if errors.As(err, &me) && me != nil && allowedModelsErrorCodes[me.Code] {
		return fmt.Sprintf("ModelsError(%s)", me.Code)
	}
	return "an error"
}
