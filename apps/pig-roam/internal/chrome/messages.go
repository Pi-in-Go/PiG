package chrome

import (
	"fmt"
	"math"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// The chrome's texts (everything that reaches the page is a message): the bar,
// the app switcher, the View sheet, a title row's Settings, the Plugins chip,
// the connection, the account menu, the corner button, `/me` and its sign-ins,
// the page's notes and what a view that throws shows.
//
// Upstream: apps/p4/plugins/chrome/messages.ts.

// Message keys of the chrome's catalog.
const (
	MsgPlugin              = "plugin"
	MsgHome                = "home"
	MsgApps                = "apps"
	MsgMore                = "more"
	MsgView                = "view"
	MsgSettings            = "settings"
	MsgSettingsOf          = "settingsOf"
	MsgThisTab             = "thisTab"
	MsgPluginsChanged      = "pluginsChanged"
	MsgApplyFailed         = "applyFailed"
	MsgRestartNeeded       = "restartNeeded"
	MsgRestartShort        = "restartShort"
	MsgPlugins             = "plugins"
	MsgPluginsFailed       = "pluginsFailed"
	MsgRestartWhy          = "restartWhy"
	MsgChangesToApply      = "changesToApply"
	MsgAllRunning          = "allRunning"
	MsgApplyChanges        = "applyChanges"
	MsgApplying            = "applying"
	MsgRestartFiles        = "restartFiles"
	MsgRestart             = "restart"
	MsgRestarting          = "restarting"
	MsgRestartAsk          = "restartAsk"
	MsgRestartWhat         = "restartWhat"
	MsgRestartFileCount    = "restartFileCount"
	MsgProblems            = "problems"
	MsgLastApply           = "lastApply"
	MsgStoppedAt           = "stoppedAt"
	MsgNotCompared         = "notCompared"
	MsgStateFailed         = "stateFailed"
	MsgStateFailedChanged  = "stateFailedChanged"
	MsgStateChanged        = "stateChanged"
	MsgStateInstall        = "stateInstall"
	MsgStateRunning        = "stateRunning"
	MsgPluginState         = "pluginState"
	MsgPluginFolder        = "pluginFolder"
	MsgPluginRuns          = "pluginRuns"
	MsgFailsOn             = "failsOn"
	MsgHostServer          = "hostServer"
	MsgHostPage            = "hostPage"
	MsgHostSession         = "hostSession"
	MsgHostReloaded        = "hostReloaded"
	MsgHostStopped         = "hostStopped"
	MsgHostFailed          = "hostFailed"
	MsgApplyFailedShort    = "applyFailedShort"
	MsgChangesShort        = "changesShort"
	MsgConnected           = "connected"
	MsgConnecting          = "connecting"
	MsgOffline             = "offline"
	MsgAccount             = "account"
	MsgSignedInAs          = "signedInAs"
	MsgMe                  = "me"
	MsgSignOut             = "signOut"
	MsgSignOutFailed       = "signOutFailed"
	MsgSignOutRefused      = "signOutRefused"
	MsgMenu                = "menu"
	MsgNothingToShow       = "nothingToShow"
	MsgNotFound            = "notFound"
	MsgStopped             = "stopped"
	MsgDetails             = "details"
	MsgMeHint              = "meHint"
	MsgPreferences         = "preferences"
	MsgTheme               = "theme"
	MsgSystem              = "system"
	MsgLight               = "light"
	MsgDark                = "dark"
	MsgLanguage            = "language"
	MsgBrowserLanguage     = "browserLanguage"
	MsgUnavailableLanguage = "unavailableLanguage"
	MsgOwner               = "owner"
	MsgSignIns             = "signIns"
	MsgSignInsHint         = "signInsHint"
	MsgThisBrowser         = "thisBrowser"
	MsgABrowser            = "aBrowser"
	MsgEnd                 = "end"
	MsgVia                 = "via"
	MsgSinceLabel          = "sinceLabel"
	MsgLastUsedLabel       = "lastUsedLabel"
	MsgWhen                = "when"
	MsgWhenShort           = "whenShort"
)

// Messages is the chrome's message catalog (English), by key.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(PluginName, surfaces.LocaleCatalog{Locale: "en", Catalog: englishCatalog()})
	if err != nil {
		panic(fmt.Sprintf("chrome: define messages: %v", err))
	}
	return m
}

// Message builds a contracts.MessageData in the pi.chrome namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{Namespace: PluginName, Key: key, Params: params}
}

// pluralOf is the one/many choice of `count === 1 ? one : many`.
func pluralOf(one string, many string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		count, err := numberArg(args, 0)
		if err != nil {
			return "", err
		}
		if count == 1 {
			return one, nil
		}
		return fmt.Sprintf(many, formatNumber(count)), nil
	}
}

// textOf is a message of one text argument, `format` holding one `%s`.
func textOf(format string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("pi.chrome: expected 1 argument, got %d", len(args))
		}
		return fmt.Sprintf(format, textArg(args[0])), nil
	}
}

func englishCatalog() surfaces.Catalog {
	return surfaces.Catalog{
		// The plugin's title (its `pluginTitle`: the Plugins page, the add sheet's rows).
		MsgPlugin:         "Page frame",
		MsgHome:           "Home",
		MsgApps:           "Apps",
		MsgMore:           "More",
		MsgView:           "View",
		MsgSettings:       "Settings",
		MsgSettingsOf:     textOf("Settings of %s"),
		MsgThisTab:        "This tab",
		MsgPluginsChanged: pluralOf("1 plugin changed", "%s plugins changed"),
		MsgApplyFailed:    "Apply failed",
		MsgRestartNeeded:  "Restart needed",
		MsgRestartShort:   "Restart",
		// The Plugins page (`plugins-page.tsx`).
		MsgPlugins:          "Plugins",
		MsgPluginsFailed:    pluralOf("1 plugin failed", "%s plugins failed"),
		MsgRestartWhy:       textOf("Restart needed: %s changed"),
		MsgChangesToApply:   pluralOf("1 change to apply", "%s changes to apply"),
		MsgAllRunning:       "All plugins running",
		MsgApplyChanges:     pluralOf("Apply 1 change", "Apply %s changes"),
		MsgApplying:         "Applying…",
		MsgRestartFiles:     "Base files changed since the server started; a restart applies them:",
		MsgRestart:          "Restart",
		MsgRestarting:       "Restarting…",
		MsgRestartAsk:       "Restart the server?",
		MsgRestartWhat:      "It stops and starts again at once with the changed files. Running sessions pause and go on; open pages reload.",
		MsgRestartFileCount: pluralOf("1 file", "%s files"),
		MsgProblems:         "Plugins not loaded",
		MsgLastApply: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
			seq, err := numberArg(args, 0)
			if err != nil {
				return "", err
			}
			return "Last apply #" + formatNumber(seq), nil
		}),
		MsgStoppedAt:          textOf("Stopped at %s"),
		MsgNotCompared:        "Not every base was compared",
		MsgStateFailed:        "failed",
		MsgStateFailedChanged: "failed · changed since",
		MsgStateChanged:       "changed",
		MsgStateInstall:       "to install",
		MsgStateRunning:       "running",
		MsgPluginState:        "State",
		MsgPluginFolder:       "Folder",
		MsgPluginRuns:         "Runs on",
		MsgFailsOn:            textOf("Fails on %s"),
		MsgHostServer:         "the server",
		MsgHostPage:           "the page",
		MsgHostSession:        "a session",
		MsgHostReloaded:       "reloaded",
		MsgHostStopped:        "stopped",
		MsgHostFailed:         "failed",
		MsgApplyFailedShort:   "Failed",
		MsgChangesShort:       pluralOf("1 change", "%s changes"),
		MsgConnected:          "Connected",
		MsgConnecting:         "Connecting…",
		MsgOffline:            "Offline",
		MsgAccount:            "Account",
		MsgSignedInAs:         textOf("Signed in as %s"),
		MsgMe:                 "Your page",
		MsgSignOut:            "Sign out",
		MsgSignOutFailed:      "Signing out didn't work. Check the connection and try again.",
		MsgSignOutRefused:     "This sign-in can't be ended here: another sign-in provider made it.",
		MsgMenu:               "Menu",
		MsgNothingToShow:      "Nothing to show here yet.",
		MsgNotFound:           "There is nothing at this address.",
		MsgStopped:            "This view stopped with an error.",
		MsgDetails:            "Details",
		MsgMeHint:             "Only you see this page.",
		MsgPreferences:        "Preferences",
		MsgTheme:              "Theme",
		MsgSystem:             "System",
		MsgLight:              "Light",
		MsgDark:               "Dark",
		MsgLanguage:           "Language",
		MsgBrowserLanguage:    "Browser language",
		MsgUnavailableLanguage: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.unavailableLanguage: expected 1 argument, got %d", len(args))
			}
			return textArg(args[0]) + " (not available)", nil
		}),
		MsgOwner:         "Owner",
		MsgSignIns:       "Your sign-ins",
		MsgSignInsHint:   "Every browser and device signed in as you. End one you no longer use.",
		MsgThisBrowser:   "This browser",
		MsgABrowser:      "A browser",
		MsgEnd:           "End",
		MsgVia:           "Signed in with",
		MsgSinceLabel:    "Since",
		MsgLastUsedLabel: "Last used",
		// A sign-in's sheet: its rows' labels and their times.
		MsgWhen:      surfaces.MessageFunc(whenMessage),
		MsgWhenShort: surfaces.MessageFunc(whenShortMessage),
	}
}

// Months as `Intl` writes them short in English.
var shortMonths = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// whenMessage is a sign-in's time with the date medium and the time short
// (upstream `formatTime(time, { dateStyle: "medium", timeStyle: "short" })`).
func whenMessage(lang *surfaces.Language, args ...any) (string, error) {
	at, err := timeArg(args)
	if err != nil {
		return "", err
	}
	clock, err := surfaces.FormatTime(lang, at, &surfaces.TimeOptions{TimeStyle: surfaces.TimeStyleShort})
	if err != nil {
		return "", err
	}
	local := at.Local()
	return fmt.Sprintf("%s %d, %d, %s", shortMonths[local.Month()-1], local.Day(), local.Year(), clock), nil
}

// whenShortMessage is a sign-in row's last use, short enough for a phone's row
// end: the day and the time, no year (`{ month: "short", day: "numeric", hour:
// "numeric", minute: "2-digit" }`).
func whenShortMessage(lang *surfaces.Language, args ...any) (string, error) {
	at, err := timeArg(args)
	if err != nil {
		return "", err
	}
	clock, err := surfaces.FormatTime(lang, at, &surfaces.TimeOptions{TimeStyle: surfaces.TimeStyleShort})
	if err != nil {
		return "", err
	}
	local := at.Local()
	return fmt.Sprintf("%s %d, %s", shortMonths[local.Month()-1], local.Day(), clock), nil
}

func timeArg(args []any) (time.Time, error) {
	ms, err := numberArg(args, 0)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(int64(ms)), nil
}

func numberArg(args []any, index int) (float64, error) {
	if index >= len(args) {
		return 0, fmt.Errorf("pi.chrome: expected %d argument(s), got %d", index+1, len(args))
	}
	switch v := args[index].(type) {
	case int:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case uint:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case float32:
		return float64(v), nil
	case float64:
		return v, nil
	}
	return 0, fmt.Errorf("pi.chrome: argument %d is no number", index)
}

func formatNumber(n float64) string {
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return fmt.Sprintf("%d", int64(n))
	}
	return fmt.Sprintf("%v", n)
}

func textArg(v any) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprint(v)
}
