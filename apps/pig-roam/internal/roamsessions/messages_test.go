package roamsessions

import (
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Ports apps/p4/plugins/sessions/test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	allKeys := []string{
		"plugin",
		"agentTitle",
		"defaultsTitle",
		"defaultsHidden",
		"sessionTitle",
		"fixedLine",
		"tickRead",
		"tickSend",
		"tickStop",
		"tickConfigure",
		"tickArchive",
		"tickEdit",
		"mainNotArchived",
		"subagentNotMain",
		"toolsAgentsOnly",
		"spawnAgentsOnly",
		"agentNameTaken",
		"noConversation",
		"tooManyMentions",
		"modelNotOffered",
		"modelNotOfferedHere",
		"notFullPath",
		"workEnded",
		"noRecent",
		"noModelYet",
		"noModelMember",
		"signIn",
		"loginTitle",
		"waySignIn",
		"waySignInWhy",
		"save",
		"noModel",
		"defaultsNote",
		"folderRow",
		"whereItWorks",
		"thisDevice",
		"machineFolder",
		"machineHeading",
		"folderOnMachine",
		"machineOffline",
		"machineGone",
		"home",
		"connecting",
		"browse",
		"back",
		"whereItRuns",
		"fromNextRun",
		"cardMoving",
		"cardMoved",
		"cardEditing",
		"cardEdited",
		"cardEditedTimes",
		"modelAndWhere",
		"shared",
		"markFailed",
		"markFailedWhy",
		"markUnread",
		"markWorking",
		"choiceLocation",
		"choiceModel",
		"choiceDefaults",
		"followFolder",
		"mayNotConfigure",
		"modelAndFolder",
		"modelAndFolderLine",
	}

	paramArgs := map[string][]any{
		"agentNameTaken":  {"researcher"},
		"tooManyMentions": {20},
		"machineFolder":   {"slayer", "~/code"},
		"folderOnMachine": {"slayer"},
		"cardEditedTimes": {3},
		"modelAndWhere":   {"Claude", "~/code"},
		"markFailedWhy":   {"rate limit"},
		"followFolder":    {"slayer", "/srv/app"},
	}

	t.Run("every key has an English text and parameterized keys format", func(t *testing.T) {
		for _, key := range allKeys {
			args := paramArgs[key]
			msg := Message(key, args...)
			if msg.Namespace != PluginName {
				t.Fatalf("Message(%q).Namespace = %q, want %q", key, msg.Namespace, PluginName)
			}
			got, err := Messages.T(key, args...)
			if err != nil {
				t.Fatalf("T(%q): %v", key, err)
			}
			if strings.TrimSpace(got) == "" {
				t.Errorf("T(%q) returned empty text", key)
			}
			rendered := Messages.Render(msg)
			if rendered != got {
				t.Errorf("Render(%q) = %q, want %q", key, rendered, got)
			}
		}

		// Verify exact formatting of every parameterized message.
		checks := []struct {
			key  string
			args []any
			want string
		}{
			{"agentNameTaken", []any{"worker-1"}, "A subagent named worker-1 exists already."},
			{"tooManyMentions", []any{12}, "A message can mention at most 12 people and things."},
			{"machineFolder", []any{"slayer", "~/code/pi"}, "slayer · ~/code/pi"},
			{"folderOnMachine", []any{"slayer"}, "Folder on slayer"},
			{"cardEditedTimes", []any{4}, "Changed the session 4 times"},
			{"modelAndWhere", []any{"Sonnet", "slayer · ~/code"}, "Sonnet · slayer · ~/code"},
			{"markFailedWhy", []any{"timeout"}, "Failed: timeout"},
			{"followFolder", []any{"slayer", "/srv/app"}, "Work in the new place's folder (slayer:/srv/app)"},
		}
		for _, tc := range checks {
			got, err := Messages.T(tc.key, tc.args...)
			if err != nil {
				t.Fatalf("T(%q): %v", tc.key, err)
			}
			if got != tc.want {
				t.Errorf("T(%q) = %q, want %q", tc.key, got, tc.want)
			}
		}
	})

	t.Run("a second catalog renders in place of English", func(t *testing.T) {
		alt := surfaces.Translation{
			Namespace: PluginName,
			Locale:    "de",
			Messages: surfaces.Catalog{
				"plugin": "Sitzungen",
				"markFailedWhy": surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					return "Fehlgeschlagen: " + args[0].(string), nil
				}),
			},
		}
		idx := &surfaces.TranslationIndex{
			Catalogs: map[string]map[string]registries.TableItem[surfaces.Translation]{
				PluginName: {
					"de": {Plugin: "test-de", Value: alt},
				},
			},
			Locales: []string{"de"},
		}
		de, err := surfaces.CreateLanguage("de", idx, func(surfaces.MessagesReport) {})
		if err != nil {
			t.Fatalf("CreateLanguage(de): %v", err)
		}
		tr := Messages.In(de)
		got, err := tr.T("plugin")
		if err != nil {
			t.Fatalf("In(de).T(plugin): %v", err)
		}
		if got != "Sitzungen" {
			t.Errorf("In(de).T(plugin) = %q, want %q", got, "Sitzungen")
		}
		gotWhy, err := tr.T("markFailedWhy", "boom")
		if err != nil {
			t.Fatalf("In(de).T(markFailedWhy): %v", err)
		}
		if gotWhy != "Fehlgeschlagen: boom" {
			t.Errorf("In(de).T(markFailedWhy) = %q, want %q", gotWhy, "Fehlgeschlagen: boom")
		}
		// Keys missing from translation fall back to English.
		fallback, err := tr.T("save")
		if err != nil {
			t.Fatalf("In(de).T(save): %v", err)
		}
		if fallback != "Save" {
			t.Errorf("In(de).T(save) = %q, want %q", fallback, "Save")
		}
	})

	t.Run("catalog key count matches upstream messages.ts", func(t *testing.T) {
		var keys []string
		for _, tr := range Messages.Translations {
			if tr.Locale == "en" {
				for k := range tr.Messages {
					keys = append(keys, k)
				}
			}
		}
		slices.Sort(keys)
		want := slices.Clone(allKeys)
		slices.Sort(want)
		if !slices.Equal(keys, want) {
			t.Fatalf("catalog keys mismatch:\ngot  (%d): %v\nwant (%d): %v", len(keys), keys, len(want), want)
		}
	})
}
