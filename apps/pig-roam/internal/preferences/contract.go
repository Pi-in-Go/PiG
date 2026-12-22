package preferences

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/chord"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// CurrentPreferencesVersion is the schema version for personal PreferencesDoc.
const CurrentPreferencesVersion = 1

// PreferenceValue is the wire representation `{version, value}` of a preference.
// Version 0 indicates no declaration is registered.
// Upstream: apps/p4/plugins/preferences/contract.ts:36-43.
type PreferenceValue struct {
	Version int `json:"version"`
	Value   any `json:"value"`
}

// PreferenceDeclaration is an untyped preference declaration registered in Preferences.
type PreferenceDeclaration struct {
	Name    string
	Version int
	Schema  contracts.Schema
	Default any
	Migrate func(value any, fromVersion int) (any, error)
}

// Preference is a typed personal preference declaration.
// Upstream: apps/p4/plugins/preferences/contract.ts:23-31.
type Preference[T any] struct {
	Name    string
	Version int
	Schema  contracts.Schema
	Default T
	Migrate func(value any, fromVersion int) (T, error)
}

// Declaration converts a typed Preference[T] into an untyped PreferenceDeclaration.
func (p Preference[T]) Declaration() PreferenceDeclaration {
	var migrate func(value any, fromVersion int) (any, error)
	if p.Migrate != nil {
		fn := p.Migrate
		migrate = func(value any, fromVersion int) (any, error) {
			return fn(value, fromVersion)
		}
	}
	return PreferenceDeclaration{
		Name:    p.Name,
		Version: p.Version,
		Schema:  p.Schema,
		Default: p.Default,
		Migrate: migrate,
	}
}

// CheckSchemaValue validates value against schema using Chord's schema compiler.
// Returns nil when valid, or an error when schema is invalid or value does not conform.
func CheckSchemaValue(schema contracts.Schema, value any) error {
	if schema.Node == nil {
		return fmt.Errorf("preferences: missing schema")
	}
	snap, err := contracts.SnapshotSchema(schema, "preferences.schema")
	if err != nil {
		return err
	}
	v, err := data.ValidatorFor(snap, context.Background())
	if err != nil {
		return err
	}
	return data.Check(v, value, data.ReasonArgs, context.Background())
}

// IsJSONValue reports whether v can be represented as strict JSON (no NaN/Inf/func/chan).
func IsJSONValue(v any) bool {
	if chord.IsJsonValue(v) {
		return true
	}
	_, err := chord.CopyJSON(v)
	return err == nil
}

// ReadPreferenceValue reads a preference's wire value only at its declared version and schema,
// falling back to preference.Default otherwise.
// Upstream: apps/p4/plugins/preferences/contract.ts:23-31.
func ReadPreferenceValue[T any](pref Preference[T], current PreferenceValue) T {
	if current.Version != pref.Version {
		return pref.Default
	}
	if err := CheckSchemaValue(pref.Schema, current.Value); err != nil {
		return pref.Default
	}
	if typed, ok := convertPreferenceTyped[T](current.Value); ok {
		return typed
	}
	return pref.Default
}

func convertPreferenceTyped[T any](val any) (T, bool) {
	if typed, ok := val.(T); ok {
		return typed, true
	}
	var zero T
	// Handle numeric JSON conversions (e.g. float64/int64 <-> int) safely.
	raw, err := json.Marshal(val)
	if err != nil {
		return zero, false
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, false
	}
	return out, true
}

// MyPreferences is the remote contract `p4.preferences.mine` v1:
// the signed-in person's effective value for `key`; version 0 means unregistered.
// Upstream: apps/p4/plugins/preferences/contract.ts:37-44.
var MyPreferences = mustRemoteContract(PluginID("mine"), contracts.RemoteDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("key", PreferenceKeySchema)},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: new(contracts.Obj(contracts.Prop("person", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("current", contracts.Obj(
			contracts.Prop("version", contracts.Int()),
			contracts.Prop("value", contracts.Unknown()),
		)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("version", contracts.Int()),
			contracts.Prop("value", contracts.Unknown()),
		))),
	},
})

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("preferences: declare remote contract %s: %v", name, err))
	}
	return c
}

// NotificationPreferences stores per-person notification delivery preferences.
type NotificationPreferences struct {
	Desktop    bool `json:"desktop"`
	Sound      bool `json:"sound"`
	OnComplete bool `json:"onComplete"`
	OnApproval bool `json:"onApproval"`
	OnError    bool `json:"onError"`
}

// NotificationPreferencesPatch describes optional partial updates to NotificationPreferences.
type NotificationPreferencesPatch struct {
	Desktop    *bool `json:"desktop,omitempty"`
	Sound      *bool `json:"sound,omitempty"`
	OnComplete *bool `json:"onComplete,omitempty"`
	OnApproval *bool `json:"onApproval,omitempty"`
	OnError    *bool `json:"onError,omitempty"`
}

// PreferencesDoc is the versioned personal preferences document persisted per signed-in person.
// Aligned with internal/server/prompt_sources_preferences.go.
type PreferencesDoc struct {
	Version       int                     `json:"version"`
	Theme         string                  `json:"theme"`
	Density       string                  `json:"density"`
	Locale        string                  `json:"locale"`
	Notifications NotificationPreferences `json:"notifications"`
	UpdatedAt     string                  `json:"updatedAt,omitempty"`
}

// PreferencesDocPatch describes partial updates to a PreferencesDoc.
type PreferencesDocPatch struct {
	Version       *int                          `json:"version,omitempty"`
	Theme         *string                       `json:"theme,omitempty"`
	Density       *string                       `json:"density,omitempty"`
	Locale        *string                       `json:"locale,omitempty"`
	Notifications *NotificationPreferencesPatch `json:"notifications,omitempty"`
}

// DefaultPreferencesDoc returns the default personal preferences document.
func DefaultPreferencesDoc() PreferencesDoc {
	return PreferencesDoc{
		Version: CurrentPreferencesVersion,
		Theme:   "system",
		Density: "comfortable",
		Locale:  "en",
		Notifications: NotificationPreferences{
			Desktop:    false,
			Sound:      false,
			OnComplete: true,
			OnApproval: true,
			OnError:    true,
		},
	}
}

// ValidateAndNormalizePreferencesDoc validates and normalizes a PreferencesDoc.
func ValidateAndNormalizePreferencesDoc(doc PreferencesDoc) (PreferencesDoc, error) {
	if doc.Version != CurrentPreferencesVersion {
		return PreferencesDoc{}, fmt.Errorf("unsupported preferences version %d", doc.Version)
	}
	theme := strings.ToLower(strings.TrimSpace(doc.Theme))
	if theme != "system" && theme != "light" && theme != "dark" {
		return PreferencesDoc{}, fmt.Errorf("invalid theme preference %q", doc.Theme)
	}
	density := strings.ToLower(strings.TrimSpace(doc.Density))
	if density != "comfortable" && density != "compact" {
		return PreferencesDoc{}, fmt.Errorf("invalid density preference %q", doc.Density)
	}
	locale := strings.ToLower(strings.TrimSpace(doc.Locale))
	if locale != "en" && locale != "de" && locale != "system" {
		return PreferencesDoc{}, fmt.Errorf("invalid locale preference %q", doc.Locale)
	}
	doc.Theme = theme
	doc.Density = density
	doc.Locale = locale
	return doc, nil
}

// ApplyPreferencesDocPatch applies patch onto cur after validation.
func ApplyPreferencesDocPatch(cur PreferencesDoc, patch PreferencesDocPatch) (PreferencesDoc, error) {
	if patch.Version != nil && *patch.Version != CurrentPreferencesVersion {
		return PreferencesDoc{}, fmt.Errorf("unsupported preferences version %d", *patch.Version)
	}
	next := cur
	next.Version = CurrentPreferencesVersion
	if patch.Theme != nil {
		next.Theme = *patch.Theme
	}
	if patch.Density != nil {
		next.Density = *patch.Density
	}
	if patch.Locale != nil {
		next.Locale = *patch.Locale
	}
	if patch.Notifications != nil {
		if patch.Notifications.Desktop != nil {
			next.Notifications.Desktop = *patch.Notifications.Desktop
		}
		if patch.Notifications.Sound != nil {
			next.Notifications.Sound = *patch.Notifications.Sound
		}
		if patch.Notifications.OnComplete != nil {
			next.Notifications.OnComplete = *patch.Notifications.OnComplete
		}
		if patch.Notifications.OnApproval != nil {
			next.Notifications.OnApproval = *patch.Notifications.OnApproval
		}
		if patch.Notifications.OnError != nil {
			next.Notifications.OnError = *patch.Notifications.OnError
		}
	}
	return ValidateAndNormalizePreferencesDoc(next)
}

// SafePreferenceFileKey sanitizes a person ID to `[A-Za-z0-9_-]`, defaulting to `"owner"`.
func SafePreferenceFileKey(personID string) string {
	var b strings.Builder
	for i := 0; i < len(personID); i++ {
		c := personID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "owner"
	}
	return b.String()
}
