package layout

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Mirrors apps/p4/plugins/layout/test/messages.test.ts (`checkCatalog`).
func TestMessagesCatalog(t *testing.T) {
	if len(Messages.Translations) == 0 {
		t.Fatalf("%s: expected at least one catalog", Messages.Namespace)
	}
	own := Messages.Translations[0].Messages
	if len(own) == 0 {
		t.Fatalf("%s: expected non-empty catalog", Messages.Namespace)
	}

	argsFor := func(val surfaces.MessageValue) []any {
		if _, isFunc := val.(surfaces.MessageFunc); isFunc {
			return []any{1}
		}
		return nil
	}

	second := surfaces.Catalog{}
	for key, val := range own {
		text, err := Messages.T(key, argsFor(val)...)
		if err != nil {
			t.Fatalf("%s.%s: unexpected error: %v", Messages.Namespace, key, err)
		}
		if text == "" || text == key {
			t.Fatalf("%s.%s: expected non-empty text distinct from key, got %q", Messages.Namespace, key, text)
		}
		k := key
		if _, isFunc := val.(surfaces.MessageFunc); isFunc {
			second[k] = surfaces.MessageFunc(func(_ *surfaces.Language, _ ...any) (string, error) {
				return "xx " + k, nil
			})
		} else {
			second[k] = "xx " + k
		}
	}

	both, err := surfaces.DefineMessages(
		Messages.Namespace,
		surfaces.LocaleCatalog{Locale: "de", Catalog: second},
		surfaces.LocaleCatalog{Locale: "en", Catalog: own},
	)
	if err != nil {
		t.Fatalf("define dual catalog: %v", err)
	}
	for key, val := range own {
		got, err := both.T(key, argsFor(val)...)
		if err != nil {
			t.Fatalf("dual %s.%s: %v", Messages.Namespace, key, err)
		}
		want := "xx " + key
		if got != want {
			t.Fatalf("dual %s.%s = %q, want %q", Messages.Namespace, key, got, want)
		}
	}
}

func TestMessagesValuesAndErrors(t *testing.T) {
	if Messages.Namespace != "pi.layout" {
		t.Fatalf("namespace = %q, want pi.layout", Messages.Namespace)
	}
	staticCases := map[string]string{
		MsgPlugin:      "Pane layout",
		MsgResize:      "Resize",
		MsgCloseTab:    "Close",
		MsgCloseOthers: "Close others",
		MsgCloseRight:  "Close to the right",
		MsgCloseAll:    "Close all",
		MsgUnseen:      "New",
		MsgTabs:        "Tabs",
		MsgGroupMenu:   "Tab actions",
	}
	for key, want := range staticCases {
		got, err := Messages.T(key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	gotClose, err := Messages.T(MsgClose, "Notes")
	if err != nil || gotClose != "Close Notes" {
		t.Fatalf("close = (%q, %v), want (\"Close Notes\", nil)", gotClose, err)
	}
	gotHidden, err := Messages.T(MsgHiddenTabs, 3)
	if err != nil || gotHidden != "3 more tabs" {
		t.Fatalf("hiddenTabs = (%q, %v), want (\"3 more tabs\", nil)", gotHidden, err)
	}
	if _, err := Messages.T(MsgClose); err == nil {
		t.Fatalf("close without args: expected error")
	}
	if _, err := Messages.T(MsgHiddenTabs); err == nil {
		t.Fatalf("hiddenTabs without args: expected error")
	}
}
