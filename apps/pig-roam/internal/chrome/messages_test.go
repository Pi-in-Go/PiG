package chrome

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Mirrors apps/p4/plugins/chrome/test/messages.test.ts (`checkCatalog`).
func TestMessagesCatalog(t *testing.T) {
	if len(Messages.Translations) == 0 {
		t.Fatal("expected at least one catalog")
	}
	own := Messages.Translations[0].Messages
	second := surfaces.Catalog{}
	for key, val := range own {
		var args []any
		if _, isFunc := val.(surfaces.MessageFunc); isFunc {
			args = []any{1}
			second[key] = surfaces.MessageFunc(func(_ *surfaces.Language, _ ...any) (string, error) {
				return "xx " + key, nil
			})
		} else {
			second[key] = "xx " + key
		}
		text, err := Messages.T(key, args...)
		if err != nil {
			t.Fatalf("Messages.T(%q): %v", key, err)
		}
		if len(text) == 0 || text == key {
			t.Fatalf("Messages.T(%q) = %q, want non-empty text != key", key, text)
		}
	}

	both, err := surfaces.DefineMessages(
		Messages.Namespace,
		surfaces.LocaleCatalog{Locale: "de", Catalog: second},
		surfaces.LocaleCatalog{Locale: "en", Catalog: own},
	)
	if err != nil {
		t.Fatalf("DefineMessages(de, en): %v", err)
	}
	for key, val := range own {
		var args []any
		if _, isFunc := val.(surfaces.MessageFunc); isFunc {
			args = []any{1}
		}
		text, err := both.T(key, args...)
		if err != nil {
			t.Fatalf("both.T(%q): %v", key, err)
		}
		if want := "xx " + key; text != want {
			t.Fatalf("both.T(%q) = %q, want %q", key, text, want)
		}
	}
}

func TestMessagesFormatting(t *testing.T) {
	cases := []struct {
		key  string
		args []any
		want string
	}{
		{MsgSettingsOf, []any{"Alpha"}, "Settings of Alpha"},
		{MsgPluginsChanged, []any{1}, "1 plugin changed"},
		{MsgPluginsChanged, []any{3}, "3 plugins changed"},
		{MsgPluginsFailed, []any{1}, "1 plugin failed"},
		{MsgPluginsFailed, []any{2}, "2 plugins failed"},
		{MsgRestartWhy, []any{"server.ts"}, "Restart needed: server.ts changed"},
		{MsgChangesToApply, []any{1}, "1 change to apply"},
		{MsgChangesToApply, []any{4}, "4 changes to apply"},
		{MsgApplyChanges, []any{1}, "Apply 1 change"},
		{MsgApplyChanges, []any{5}, "Apply 5 changes"},
		{MsgRestartFileCount, []any{1}, "1 file"},
		{MsgRestartFileCount, []any{2}, "2 files"},
		{MsgLastApply, []any{7}, "Last apply #7"},
		{MsgStoppedAt, []any{"build"}, "Stopped at build"},
		{MsgFailsOn, []any{"the server"}, "Fails on the server"},
		{MsgChangesShort, []any{1}, "1 change"},
		{MsgChangesShort, []any{3}, "3 changes"},
		{MsgSignedInAs, []any{"Anna"}, "Signed in as Anna"},
		{MsgUnavailableLanguage, []any{"fr"}, "fr (not available)"},
	}
	for _, tc := range cases {
		got, err := Messages.T(tc.key, tc.args...)
		if err != nil {
			t.Fatalf("Messages.T(%q, %v): %v", tc.key, tc.args, err)
		}
		if got != tc.want {
			t.Fatalf("Messages.T(%q, %v) = %q, want %q", tc.key, tc.args, got, tc.want)
		}
	}

	// Verify timestamp formatters (`when` and `whenShort`) produce non-empty formatted dates.
	epochMs := int64(1700000000000)
	whenText, err := Messages.T(MsgWhen, epochMs)
	if err != nil {
		t.Fatalf("Messages.T(when): %v", err)
	}
	if !strings.Contains(whenText, "2023") {
		t.Fatalf("whenText = %q, want year 2023", whenText)
	}
	shortText, err := Messages.T(MsgWhenShort, epochMs)
	if err != nil {
		t.Fatalf("Messages.T(whenShort): %v", err)
	}
	if strings.Contains(shortText, "2023") || len(shortText) == 0 {
		t.Fatalf("shortText = %q, want short date without year", shortText)
	}
}
