package roamsecrets

import (
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// SecretKeyBytes is the required size of an encryption key supplied to Secrets.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:98.
const SecretKeyBytes = 32

// MaxSecretValueBytes is the maximum plaintext size (64 KiB).
const MaxSecretValueBytes = secrets.MaxSecretValueBytes

// Messages holds the pi.secrets English catalog for public errors.
// Upstream: apps/p4/plugins/secrets/messages.ts:6-14.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"itemMissing":    "The saved value is no longer available.",
				"itemUnreadable": "The saved value can no longer be read.",
				"keyMissing":     "The saved value can no longer be unlocked.",
				"accessDenied":   "You do not have access to this saved value.",
				"vaultFailed":    "The saved value could not be accessed. Try again.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("roamsecrets: define messages: %v", err))
	}
	return m
}

// Message returns a contracts.MessageData in the pi.secrets namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// SecretErrorCode is one of the five stable public Secrets short codes.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:100-108.
type SecretErrorCode string

const (
	ErrItemMissing    SecretErrorCode = "item-missing"
	ErrItemUnreadable SecretErrorCode = "item-unreadable"
	ErrKeyMissing     SecretErrorCode = "key-missing"
	ErrAccessDenied   SecretErrorCode = "access-denied"
	ErrVaultFailed    SecretErrorCode = "vault-failed"
)

type errorSpec struct {
	text       string
	messageKey string
}

var errorSpecs = map[SecretErrorCode]errorSpec{
	ErrItemMissing:    {text: "Secret value is missing", messageKey: "itemMissing"},
	ErrItemUnreadable: {text: "Secret value is unreadable", messageKey: "itemUnreadable"},
	ErrKeyMissing:     {text: "Secret vault key is missing", messageKey: "keyMissing"},
	ErrAccessDenied:   {text: "Secret access denied", messageKey: "accessDenied"},
	ErrVaultFailed:    {text: "Secret vault failed", messageKey: "vaultFailed"},
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

// SecretError returns a known Secrets *data.PluginError containing no custodian
// diagnostics, carrying `{ message: Message(<key>) }`.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:111-114.
func SecretError(code SecretErrorCode) *data.PluginError {
	spec, ok := errorSpecs[code]
	if !ok {
		code = ErrVaultFailed
		spec = errorSpecs[ErrVaultFailed]
	}
	return data.NewPluginError(
		PluginID(string(code)),
		spec.text,
		delta.JsonObjectOf("message", messageDataToJSON(Message(spec.messageKey))),
	)
}

// SanitizeVaultError preserves known key/decryption error codes without diagnostics
// and replaces all other failures with `pi.secrets.vault-failed`.
// Upstream: apps/p4/plugins/secrets/vault-backends.ts:117-133.
func SanitizeVaultError(err error) *data.PluginError {
	if err == nil {
		return SecretError(ErrVaultFailed)
	}
	var pe *data.PluginError
	if errors.As(err, &pe) && pe != nil {
		switch pe.Code {
		case PluginID(string(ErrItemUnreadable)):
			return SecretError(ErrItemUnreadable)
		case PluginID(string(ErrKeyMissing)), secrets.PluginID(string(secrets.ErrKeyMissing)):
			return SecretError(ErrKeyMissing)
		case PluginID(string(ErrAccessDenied)), secrets.PluginID(string(secrets.ErrAccessDenied)):
			return SecretError(ErrAccessDenied)
		}
	}
	return SecretError(ErrVaultFailed)
}
