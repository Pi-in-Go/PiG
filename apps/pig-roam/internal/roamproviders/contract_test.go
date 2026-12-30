package roamproviders

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Ports apps/p4/plugins/providers/test/contract.test.ts:
// 43 built-in kinds pi.providers.<id> v2 implementing pi.providers.model-provider v1,
// adding plain `source`, made by people, none named like the interface.
func TestBuiltInKindsContract(t *testing.T) {
	if len(BuiltInModelProviders) != len(providers.BuiltInProviders) {
		t.Fatalf("len(BuiltInModelProviders) = %d, want %d", len(BuiltInModelProviders), len(providers.BuiltInProviders))
	}
	if len(BuiltInModelProviders) != 43 {
		t.Fatalf("expected 43 built-in kinds, got %d", len(BuiltInModelProviders))
	}
	for i, kind := range BuiltInModelProviders {
		wantName := "pi.providers." + providers.BuiltInProviders[i].ProviderType
		if kind.Name != wantName {
			t.Fatalf("kind[%d].Name = %q, want %q", i, kind.Name, wantName)
		}
		if kind.Name == ModelProviderV1.Name {
			t.Fatalf("kind %q collides with interface name", kind.Name)
		}
		if kind.Info.Interface == nil || kind.Info.Interface.Name != ModelProviderV1.Name {
			t.Fatalf("kind %q does not implement %s", kind.Name, ModelProviderV1.Name)
		}
		if kind.Contract.Version != 2 {
			t.Fatalf("kind %q contract version = %d, want 2", kind.Name, kind.Contract.Version)
		}
		if kind.Info.Makers != things.MakersPeople {
			t.Fatalf("kind %q makers = %q, want people", kind.Name, kind.Info.Makers)
		}
		if kind.Info.For["read"] != things.TickForPeople ||
			kind.Info.For["use"] != things.TickForAgents ||
			kind.Info.For["manage"] != things.TickForPeople {
			t.Fatalf("kind %q tick audiences = %+v", kind.Name, kind.Info.For)
		}
		if ModelProviderTickRungs["read"] != "viewer" ||
			ModelProviderTickRungs["use"] != "viewer" ||
			ModelProviderTickRungs["manage"] != "admin" ||
			ModelProviderMakeMinRung != "editor" {
			t.Fatalf("unexpected tick/make rungs: %+v make=%s", ModelProviderTickRungs, ModelProviderMakeMinRung)
		}
		lastVer := kind.Info.Versions[len(kind.Info.Versions)-1]
		if _, hasInfo := lastVer.State["info"]; !hasInfo {
			t.Fatalf("kind %q missing info state", kind.Name)
		}
		if _, hasSource := lastVer.State["source"]; !hasSource {
			t.Fatalf("kind %q v2 missing source state", kind.Name)
		}
		if _, hasAuth := lastVer.Methods["authorize"]; !hasAuth {
			t.Fatalf("kind %q missing authorize method", kind.Name)
		}
		if _, hasSignInAgain := lastVer.Methods["signInAgain"]; !hasSignInAgain {
			t.Fatalf("kind %q missing signInAgain method", kind.Name)
		}
	}
}

func TestSessionModelsAndModelProviderModelsContracts(t *testing.T) {
	if SessionModels.Name != "pi.providers.session-models" || SessionModels.Version != 3 {
		t.Fatalf("SessionModels = %s v%v, want pi.providers.session-models v3", SessionModels.Name, SessionModels.Version)
	}
	if ModelProviderModels.Name != "pi.providers.model-provider-models" || ModelProviderModels.Version != 1 {
		t.Fatalf("ModelProviderModels = %s v%v", ModelProviderModels.Name, ModelProviderModels.Version)
	}
	followed, err := contracts.FollowedNames(ModelProviderModels)
	if err != nil || !slices.Equal(followed, []string{"models"}) {
		t.Fatalf("FollowedNames(ModelProviderModels) = (%v, %v), want [models]", followed, err)
	}
	if NotOfferedCode != "pi.providers.not-offered" {
		t.Fatalf("NotOfferedCode = %q, want pi.providers.not-offered", NotOfferedCode)
	}
	if ModelProviderStore.Name != "pi.providers.model-providers" || ModelProviderStore.Version != 6 {
		t.Fatalf("ModelProviderStore = %s v%v, want v6", ModelProviderStore.Name, ModelProviderStore.Version)
	}
	if SessionModelSet.Name != "pi.providers.session-model-set" || SessionModelSet.Version != 2 {
		t.Fatalf("SessionModelSet = %s v%v, want v2", SessionModelSet.Name, SessionModelSet.Version)
	}
	if EnvLogins.Name != "pi.providers.env-logins" {
		t.Fatalf("EnvLogins.Name = %q", EnvLogins.Name)
	}
}

func TestMessagesCatalog(t *testing.T) {
	if Messages.Namespace != PluginName {
		t.Fatalf("Messages.Namespace = %q, want %q", Messages.Namespace, PluginName)
	}
	simpleKeys := []string{
		"plugin", "modelProviders", "modelProvider", "tickRead", "tickUse", "tickManage",
		"provider", "status", "signedIn", "methodSubscription", "methodApiKey",
		"signInAgain", "finishSignIn", "models", "noModels", "model", "modelSkeleton",
		"chooseModel", "noModel", "noModelRow", "search", "noneFound", "notAvailable",
		"noProviders", "noModelsHere", "addProvider", "thinkingLevel", "thinking",
		"modelsTitle", "modelMention", "thinkingTitle", "thinkingMention",
		"noAttempt", "notInSession", "notPresent", "notOffered", "signInFirst", "providersLine",
	}
	for _, key := range simpleKeys {
		txt, err := Messages.T(key)
		if err != nil || txt == "" || txt == key {
			t.Fatalf("Messages.T(%q) = (%q, %v)", key, txt, err)
		}
	}
	if got, err := Messages.T("signedInHow", "API key"); err != nil || got != "Signed in · API key" {
		t.Fatalf("signedInHow = (%q, %v)", got, err)
	}
	if got, err := Messages.T("fromVariable", "ANTHROPIC_API_KEY"); err != nil || got != "From environment variable ANTHROPIC_API_KEY" {
		t.Fatalf("fromVariable = (%q, %v)", got, err)
	}
	if got, err := Messages.T("fromVariableNotFollowed", "ANTHROPIC_API_KEY"); err != nil || got != "From environment variable ANTHROPIC_API_KEY · changes aren't picked up until PiG Roam restarts" {
		t.Fatalf("fromVariableNotFollowed = (%q, %v)", got, err)
	}
	if got, err := Messages.T("pickedModel", "Claude", "Anthropic"); err != nil || got != "Model: Claude (Anthropic)" {
		t.Fatalf("pickedModel = (%q, %v)", got, err)
	}
	if got, err := Messages.T("pickedLevel", "high"); err != nil || got != "Thinking level: high" {
		t.Fatalf("pickedLevel = (%q, %v)", got, err)
	}
	// Verify second locale catalog renders in place of English.
	de, err := surfaces.DefineMessages(PluginName,
		surfaces.LocaleCatalog{Locale: "en", Catalog: surfaces.Catalog{"chooseModel": "Choose a model"}},
		surfaces.LocaleCatalog{Locale: "de", Catalog: surfaces.Catalog{"chooseModel": "Modell wählen"}},
	)
	if err != nil {
		t.Fatalf("DefineMessages de: %v", err)
	}
	idx, err := surfaces.ComposeTranslations(
		registries.RegistryTable[[]surfaces.Translation]{
			{Plugin: PluginName, Value: de.Translations},
		},
		registries.ComposeContext{},
	)
	if err != nil {
		t.Fatalf("ComposeTranslations: %v", err)
	}
	lang, err := surfaces.CreateLanguage("de", idx, nil)
	if err != nil {
		t.Fatalf("CreateLanguage de: %v", err)
	}
	if got, err := de.In(lang).T("chooseModel"); err != nil || got != "Modell wählen" {
		t.Fatalf("de chooseModel = (%q, %v)", got, err)
	}
}
