package secrets

import (
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Messages holds the secrets plugin's translated, non-sensitive messages for
// public errors.
// Upstream: apps/p4/plugins/secrets/messages.ts:6-14.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"itemMissing":  "The saved value is no longer available.",
				"keyMissing":   "The saved value can no longer be unlocked.",
				"accessDenied": "You do not have access to this saved value.",
				"vaultFailed":  "The saved value could not be accessed. Try again.",
				"changed":      "The saved value changed. Try again.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("secrets: define messages: %v", err))
	}
	return m
}

// SecretKeyBytes is the required size of an encryption key supplied to Secrets.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:8.
const SecretKeyBytes = 32

// SecretErrorCode is one of the five stable public error short codes.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:10-18.
type SecretErrorCode string

const (
	ErrItemMissing  SecretErrorCode = "item-missing"
	ErrKeyMissing   SecretErrorCode = "key-missing"
	ErrAccessDenied SecretErrorCode = "access-denied"
	ErrVaultFailed  SecretErrorCode = "vault-failed"
	ErrChanged      SecretErrorCode = "changed"
)

type errorSpec struct {
	text       string
	messageKey string
}

var errorSpecs = map[SecretErrorCode]errorSpec{
	ErrItemMissing:  {text: "Secret value is missing", messageKey: "itemMissing"},
	ErrKeyMissing:   {text: "Secret vault key is missing", messageKey: "keyMissing"},
	ErrAccessDenied: {text: "Secret access denied", messageKey: "accessDenied"},
	ErrVaultFailed:  {text: "Secret vault failed", messageKey: "vaultFailed"},
	ErrChanged:      {text: "Secret value changed", messageKey: "changed"},
}

// ErrorMessageData returns the translated MessageData for code.
func ErrorMessageData(code SecretErrorCode) surfaces.MessageData {
	spec, ok := errorSpecs[code]
	if !ok {
		spec = errorSpecs[ErrVaultFailed]
	}
	return Messages.Message(spec.messageKey)
}

func messageDataToJSON(msg surfaces.MessageData) *delta.JsonObject {
	params := make([]delta.JsonValue, len(msg.Params))
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

// SecretError returns a known Secrets *data.PluginError containing no custodian
// details, with details `{ message: Messages.Message(<key>) }`.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:21-24.
func SecretError(code SecretErrorCode) *data.PluginError {
	spec, ok := errorSpecs[code]
	if !ok {
		code = ErrVaultFailed
		spec = errorSpecs[ErrVaultFailed]
	}
	msg := Messages.Message(spec.messageKey)
	return data.NewPluginError(
		PluginID(string(code)),
		spec.text,
		delta.JsonObjectOf("message", messageDataToJSON(msg)),
	)
}

// vaultCauseError carries an internal diagnostic cause alongside a public
// Secrets error code. SanitizeVaultError strips the cause before returning
// the public *data.PluginError, while recording it for package-internal tests.
type vaultCauseError struct {
	code  SecretErrorCode
	cause error
}

func (e *vaultCauseError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %v", e.code, e.cause)
	}
	return string(e.code)
}

func (e *vaultCauseError) Unwrap() error { return e.cause }

func secretCauseError(code SecretErrorCode, format string, args ...any) error {
	return &vaultCauseError{code: code, cause: fmt.Errorf(format, args...)}
}

var (
	lastVaultCauseMu sync.Mutex
	lastVaultCause   error
)

func recordVaultCause(err error) {
	lastVaultCauseMu.Lock()
	lastVaultCause = err
	lastVaultCauseMu.Unlock()
}

// lastVaultCauseForTest returns the most recent unsanitized vault boundary
// error recorded by SanitizeVaultError (for diagnostics in tests only).
func lastVaultCauseForTest() error {
	lastVaultCauseMu.Lock()
	defer lastVaultCauseMu.Unlock()
	return lastVaultCause
}

// SanitizeVaultError preserves an allowed custody error (`key-missing` or
// `access-denied`, stripped of any untrusted message/details) and replaces
// every other error with `vault-failed`.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:27-41.
func SanitizeVaultError(err error) *data.PluginError {
	recordVaultCause(err)
	if vce, ok := err.(*vaultCauseError); ok && vce != nil {
		switch vce.code {
		case ErrKeyMissing:
			return SecretError(ErrKeyMissing)
		case ErrAccessDenied:
			return SecretError(ErrAccessDenied)
		}
		return SecretError(ErrVaultFailed)
	}
	if pe, ok := err.(*data.PluginError); ok && pe != nil {
		switch pe.Code {
		case PluginID(string(ErrKeyMissing)):
			return SecretError(ErrKeyMissing)
		case PluginID(string(ErrAccessDenied)):
			return SecretError(ErrAccessDenied)
		}
	}
	return SecretError(ErrVaultFailed)
}

// IsSecretError reports whether err is a *data.PluginError with the given
// Secrets error code.
func IsSecretError(err error, code SecretErrorCode) bool {
	pe, ok := err.(*data.PluginError)
	return ok && pe != nil && pe.Code == PluginID(string(code))
}
