package environments

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func TestMessagesCatalogAndOverride(t *testing.T) {
	enIdx, err := surfaces.ComposeTranslations(
		registries.RegistryTable[[]surfaces.Translation]{
			{Plugin: PluginName, Value: Messages.Translations},
		},
		registries.ComposeContext{},
	)
	if err != nil {
		t.Fatalf("ComposeTranslations(en): %v", err)
	}
	enLang, err := surfaces.CreateLanguage("en", enIdx, nil)
	if err != nil {
		t.Fatalf("CreateLanguage(en): %v", err)
	}

	expected := map[string]string{
		"plugin":       "Machines",
		"tickRead":     "See",
		"tickUse":      "Use",
		"tickWork":     "Work here",
		"machines":     "Machines",
		"thisDevice":   "This device",
		"notHere":      "This machine is not available here.",
		"noUse":        "You may not use this machine here.",
		"noWork":       "Agents may not work on this machine here.",
		"machinesLine": "The machines the sessions here may work on.",
	}

	for key, want := range expected {
		msg := Message(key)
		if msg.Namespace != PluginName || msg.Key != key {
			t.Fatalf("Message(%q) = {%q, %q}, want {%q, %q}", key, msg.Namespace, msg.Key, PluginName, key)
		}
		got := surfaces.RenderMessage(msg, enLang)
		if got != want {
			t.Errorf("RenderMessage(%q, en) = %q, want %q", key, got, want)
		}
	}

	// Second catalog (German translation) renders in place of English.
	deCatalog := make(surfaces.Catalog, len(expected))
	for key := range expected {
		deCatalog[key] = "de:" + key
	}
	idx, err := surfaces.ComposeTranslations(
		registries.RegistryTable[[]surfaces.Translation]{
			{Plugin: PluginName, Value: Messages.Translations},
			{
				Plugin: "pi.translations-de",
				Value: []surfaces.Translation{
					{Namespace: PluginName, Locale: "de", Messages: deCatalog},
				},
			},
		},
		registries.ComposeContext{},
	)
	if err != nil {
		t.Fatalf("ComposeTranslations(de): %v", err)
	}
	deLang, err := surfaces.CreateLanguage("de", idx, nil)
	if err != nil {
		t.Fatalf("CreateLanguage(de): %v", err)
	}
	for key := range expected {
		got := surfaces.RenderMessage(Message(key), deLang)
		want := "de:" + key
		if got != want {
			t.Errorf("RenderMessage(%q, de) = %q, want %q", key, got, want)
		}
	}
}

func TestMessagePanicsOnUnknownKey(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for unknown message key")
		}
	}()
	_ = Message("noSuchKey")
}
