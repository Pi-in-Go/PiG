package chrome

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/preferences"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func TestSwitcher(t *testing.T) {
	homeApp := RegisteredApp{App: "pi.home.app", Title: contracts.MessageData{Namespace: "pi.home", Key: "app"}, Listed: true}
	codingApp := RegisteredApp{App: "pi.coding.app", Title: contracts.MessageData{Namespace: "pi.coding", Key: "app"}, Listed: true}
	hiddenApp := RegisteredApp{App: "pi.secret.app", Title: contracts.MessageData{Namespace: "pi.secret", Key: "app"}, Listed: false}
	apps := NewRegisteredApps(homeApp, hiddenApp, codingApp)

	render := func(msg contracts.MessageData) string {
		switch msg.Namespace {
		case "pi.home":
			return "Home"
		case "pi.coding":
			return "Coding"
		default:
			return msg.Key
		}
	}

	t.Run("at a workspace target, lists listed apps in plugin order with current path", func(t *testing.T) {
		page := PageShown{
			Kind:   PageApp,
			App:    &codingApp,
			Target: &Target{Kind: TargetWorkspace, Workspace: "c"},
			Path:   []PathRow{{Workspace: "pi"}, {Workspace: "a"}, {Workspace: "c"}},
		}
		sw := BuildSwitcher(page, apps, nil, render)
		if sw.Current != "Coding" {
			t.Fatalf("Current = %q, want Coding", sw.Current)
		}
		if len(sw.Entries) != 2 {
			t.Fatalf("len(Entries) = %d, want 2 (unlisted excluded)", len(sw.Entries))
		}
		if sw.Entries[0].App.App != "pi.home.app" || sw.Entries[0].Path != "/w/pi/a/c?app=pi.home.app" {
			t.Fatalf("Entries[0] = %+v", sw.Entries[0])
		}
		if sw.Entries[1].App.App != "pi.coding.app" || sw.Entries[1].Path != "/w/pi/a/c?app=pi.coding.app" {
			t.Fatalf("Entries[1] = %+v", sw.Entries[1])
		}
	})

	t.Run("at home (nothing), trigger is Home and entries point to /?app=", func(t *testing.T) {
		sw := BuildSwitcher(PageShown{Kind: PageNothing}, apps, nil, render)
		if sw.Current != "Home" {
			t.Fatalf("Current = %q, want Home", sw.Current)
		}
		if len(sw.Entries) != 2 || sw.Entries[0].Path != "/?app=pi.home.app" {
			t.Fatalf("Entries = %+v", sw.Entries)
		}
	})

	t.Run("on non-app pages or uninstalled app, trigger falls back to Apps", func(t *testing.T) {
		for _, kind := range []PageKind{PageMe, PageDenied, PageLoading, PageUnknown, PageTarget} {
			sw := BuildSwitcher(PageShown{Kind: kind}, apps, nil, render)
			if sw.Current != "Apps" {
				t.Fatalf("kind=%s Current = %q, want Apps", kind, sw.Current)
			}
		}
		goneApp := RegisteredApp{App: "pi.uninstalled.app", Title: contracts.MessageData{Namespace: "pi.gone", Key: "app"}, Listed: true}
		sw := BuildSwitcher(PageShown{Kind: PageApp, App: &goneApp}, apps, nil, render)
		if sw.Current != "Apps" {
			t.Fatalf("uninstalled app Current = %q, want Apps", sw.Current)
		}
	})

	t.Run("TargetPath and HomePath encode segments while keeping colons", func(t *testing.T) {
		if got := HomePath([]string{"tab:1", "a b"}, Face{Kind: FaceApp, App: "pi.home.app"}); got != "/-/tab:1/a%20b?app=pi.home.app" {
			t.Fatalf("HomePath = %q", got)
		}
		if got := TargetPath([]string{"pi"}, Target{Kind: TargetThing, Thing: "doc:1"}, Face{Kind: FaceView, View: "pi.notes.view"}, []string{"s1"}); got != "/w/pi/t/doc:1/-/s1?view=pi.notes.view" {
			t.Fatalf("TargetPath(thing) = %q", got)
		}
		if got := TargetPath([]string{"pi"}, Target{Kind: TargetPerson, Person: "p1"}, Face{Kind: FaceNone}, nil); got != "/w/pi/p/p1" {
			t.Fatalf("TargetPath(person) = %q", got)
		}
		if got := TargetPath([]string{"pi"}, Target{Kind: TargetGroup, Group: "g1"}, Face{Kind: FaceSettings}, nil); got != "/w/pi/g/g1/settings" {
			t.Fatalf("TargetPath(group) = %q", got)
		}
	})
}

func TestSigningOut(t *testing.T) {
	ctx := context.Background()
	if err := SigningOut(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("SigningOut success = %v", err)
	}

	assertSignOutErr := func(err error, wantKey string) {
		t.Helper()
		pe, ok := err.(*data.PluginError)
		if !ok {
			t.Fatalf("err = %T (%v), want *data.PluginError", err, err)
		}
		if pe.Code != SignOutErrorCode {
			t.Fatalf("pe.Code = %q, want %q", pe.Code, SignOutErrorCode)
		}
		if pe.Message != "chrome: "+wantKey {
			t.Fatalf("pe.Message = %q, want %q", pe.Message, "chrome: "+wantKey)
		}
		details, ok := pe.Details.(*delta.JsonObject)
		if !ok || details == nil {
			t.Fatalf("pe.Details = %#v, want JsonObject", pe.Details)
		}
		msgObj, ok := details.Value("message").(*delta.JsonObject)
		if !ok || msgObj.Value("namespace") != PluginName || msgObj.Value("key") != wantKey {
			t.Fatalf("message detail = %#v, want namespace=%s key=%s", msgObj, PluginName, wantKey)
		}
	}

	errRefused := SigningOut(ctx, func(context.Context) error {
		return data.Forbidden("other sign-in provider")
	})
	assertSignOutErr(errRefused, MsgSignOutRefused)

	errFailed := SigningOut(ctx, func(context.Context) error {
		return errors.New("network down")
	})
	assertSignOutErr(errFailed, MsgSignOutFailed)
}

func TestContractWebAndPreferences(t *testing.T) {
	if AppSwitcherComponent.ID != "pi.chrome.app-switcher" ||
		AppTilesComponent.ID != "pi.chrome.app-tiles" ||
		TopBarSlotComponent.ID != "pi.chrome.top-bar-slot" ||
		ChromeMenuComponent.ID != "pi.chrome.chrome-menu" ||
		AccountComponent.ID != "pi.chrome.account" ||
		PersonInitialComponent.ID != "pi.chrome.person-initial" ||
		PluginsPageComponent.ID != "pi.chrome.plugins-page" ||
		ChromeChoiceContextID != "pi.chrome.chrome-choice" {
		t.Fatal("unexpected component or context ID")
	}

	var observed []*bool
	cc := NewChromeChoice(func(v *bool) { observed = append(observed, v) })
	if cc.Visible() != nil {
		t.Fatal("initial Visible should be nil")
	}
	cleanup := cc.UseChrome(true)
	if v := cc.Visible(); v == nil || !*v {
		t.Fatalf("Visible = %v, want true", v)
	}
	f := false
	cc.Set(&f)
	if v := cc.Visible(); v == nil || *v {
		t.Fatalf("Visible = %v, want false", v)
	}
	cleanup()
	if cc.Visible() != nil {
		t.Fatal("after unmount cleanup, Visible should be nil")
	}
	if len(observed) != 3 || observed[0] == nil || !*observed[0] || observed[1] == nil || *observed[1] || observed[2] != nil {
		t.Fatalf("observed transitions = %#v", observed)
	}

	// ShownPage / OwnBar FrameContext sanity.
	fc := FrameContext{
		ShownPage: &PageShown{Kind: PageNothing},
		OwnBar:    &OwnBarState{Chip: ChipState{Kind: ChipChanged, Count: 2}},
	}
	if fc.ShownPage.Kind != PageNothing || !reflect.DeepEqual(fc.OwnBar.Chip, ChipState{Kind: ChipChanged, Count: 2}) {
		t.Fatalf("FrameContext = %+v", fc)
	}

	// Theme & Language preference schemas.
	if Theme.Name != "pi.chrome.theme" || Theme.Default != ThemeSystem {
		t.Fatalf("Theme = %+v", Theme)
	}
	if got := preferences.ReadPreferenceValue(Theme, preferences.PreferenceValue{Version: 1, Value: "dark"}); got != ThemeDark {
		t.Fatalf("ReadPreferenceValue(Theme, dark) = %q", got)
	}
	if got := preferences.ReadPreferenceValue(Theme, preferences.PreferenceValue{Version: 1, Value: "neon"}); got != ThemeSystem {
		t.Fatalf("invalid theme should fall back to system, got %q", got)
	}
	if Language.Name != "pi.chrome.language" || Language.Default != nil {
		t.Fatalf("Language = %+v", Language)
	}
	if got, ok := ReadLanguage(preferences.PreferenceValue{Version: 1, Value: "de-AT"}); !ok || got != "de-AT" {
		t.Fatalf("ReadLanguage(de-AT) = %q, %v", got, ok)
	}
	if got, ok := ReadLanguage(preferences.PreferenceValue{Version: 1, Value: "bad_tag!"}); ok || got != "" {
		t.Fatalf("invalid language tag should fall back to unset, got %q (%v)", got, ok)
	}
}
