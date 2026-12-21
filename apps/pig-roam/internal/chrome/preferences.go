package chrome

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/preferences"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Theme values: the person's appearance choice, not the scheme resolved by the device.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Theme is the person's appearance preference (`pi.chrome.theme`), "system" by default.
// Upstream: apps/p4/plugins/chrome/preferences.ts.
var Theme = preferences.Preference[string]{
	Name:    PluginID("theme"),
	Version: 1,
	Schema:  contracts.OneOf(ThemeSystem, ThemeLight, ThemeDark),
	Default: ThemeSystem,
}

// LanguagePattern is a language tag: 2-8 letters, then `-` subtags of 1-8 letters or digits.
const LanguagePattern = "^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$"

// LanguageMax is the longest language tag (BCP 47's practical bound).
const LanguageMax = 35

// Language is the person's language choice (`pi.chrome.language`): a language tag,
// or nil to follow the browser's languages. The chrome's server facet also serves
// it as Chord's `LocaleChoice`.
//
// Typed as Preference[any] so Default is an untyped JSON null (satisfying
// preferences.IsJSONValue and contracts.Nul()). Use ReadLanguage for typed reads.
// Upstream: apps/p4/plugins/chrome/language-preference.ts.
var Language = preferences.Preference[any]{
	Name:    PluginID("language"),
	Version: 1,
	Schema: contracts.Union([]contracts.Schema{
		contracts.Str(contracts.Max(LanguageMax), contracts.Pattern(LanguagePattern)),
		contracts.Nul(),
	}),
	Default: nil,
}

// ReadLanguage returns the effective language tag from a wire PreferenceValue,
// or ("", false) when unset / following browser language.
func ReadLanguage(current preferences.PreferenceValue) (string, bool) {
	v := preferences.ReadPreferenceValue(Language, current)
	s, ok := v.(string)
	return s, ok
}
