package prompt

import (
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// Mirrors apps/p4/plugins/prompt/test/offered.test.ts.
func TestOffered(t *testing.T) {
	entry := func(name string, src Source) Template {
		return Template{Name: name, Path: "/" + string(src) + "/" + name + ".md", Source: src}
	}
	entries := []Template{
		entry("review", SourceProject),
		entry("review", SourceUser),
		entry("commit", SourceUser),
	}

	t.Run("project entry beats user entry when both switches on", func(t *testing.T) {
		got := Offered(entries, Switches{User: true, Project: true})
		wantOffered := []Template{entry("review", SourceProject), entry("commit", SourceUser)}
		wantTaken := []Taken{{Path: "/user/review.md", Source: SourceUser, By: "/project/review.md"}}
		if !reflect.DeepEqual(got.Offered, wantOffered) {
			t.Fatalf("offered = %+v, want %+v", got.Offered, wantOffered)
		}
		if !reflect.DeepEqual(got.Taken, wantTaken) {
			t.Fatalf("taken = %+v, want %+v", got.Taken, wantTaken)
		}
	})

	t.Run("user entry is offered when project switch is off", func(t *testing.T) {
		got := Offered(entries, Switches{User: true, Project: false})
		wantOffered := []Template{entry("review", SourceUser), entry("commit", SourceUser)}
		if !reflect.DeepEqual(got.Offered, wantOffered) || len(got.Taken) != 0 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("leaves out entries of a switch that is off", func(t *testing.T) {
		got := Offered(entries, Switches{User: false, Project: true})
		wantOffered := []Template{entry("review", SourceProject)}
		if !reflect.DeepEqual(got.Offered, wantOffered) || len(got.Taken) != 0 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("leaves out duplicate entry from same folder too", func(t *testing.T) {
		twice := []Template{
			entry("review", SourceProject),
			{Name: "review", Path: "/project/b/review.md", Source: SourceProject},
		}
		got := Offered(twice, Switches{User: true, Project: true})
		wantTaken := []Taken{{Path: "/project/b/review.md", Source: SourceProject, By: "/project/review.md"}}
		if !reflect.DeepEqual(got.Taken, wantTaken) {
			t.Fatalf("taken = %+v, want %+v", got.Taken, wantTaken)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	if len(AllMessageKeys) != 58 {
		t.Fatalf("expected 58 message keys, got %d", len(AllMessageKeys))
	}
	for _, key := range AllMessageKeys {
		text, ok := DefaultCatalog.Render(key, "sample")
		if !ok || text == "" {
			t.Fatalf("message key %q missing or empty", key)
		}
		msg := Message(key)
		if msg.Namespace != PluginName || msg.Key != key {
			t.Fatalf("unexpected Message(%q): %+v", key, msg)
		}
	}
	if got := FormatNameTaken("/a/SKILL.md"); got != "Its name is taken by /a/SKILL.md." {
		t.Fatalf("FormatNameTaken = %q", got)
	}
	if got := FormatArgumentHint("[focus]"); got != "Arguments: [focus]" {
		t.Fatalf("FormatArgumentHint = %q", got)
	}
	// Verify a second catalog renders in place of English.
	deCatalog := MessageCatalog{
		Static:       map[string]string{MsgPlugin: "Eingabeaufforderung"},
		NameTaken:    func(by string) string { return "Belegt durch " + by },
		ArgumentHint: func(hint string) string { return "Argumente: " + hint },
	}
	if got, ok := deCatalog.Render(MsgPlugin); !ok || got != "Eingabeaufforderung" {
		t.Fatalf("second catalog failed: %q %v", got, ok)
	}
}

// Mirrors pure ranking tests in apps/p4/plugins/prompt/test/skill-mention-web.test.ts.
func TestMatchingSkills(t *testing.T) {
	found := FoundSkillsResult{
		Kind: LookedFound,
		Skills: []Skill{
			{Name: "review", Description: "Reviews staged changes for bugs.", Path: "/p/review/SKILL.md", Source: SourceProject},
			{Name: "review", Description: "User code review.", Path: "/u/review/SKILL.md", Source: SourceUser},
			{Name: "commit", Description: "Writes a short commit message.", Path: "/u/commit/SKILL.md", Source: SourceUser},
			{Name: "deploy", Description: "Ships the current build.", Path: "/p/deploy/SKILL.md", Source: SourceProject, DisableModelInvocation: true},
		},
	}

	t.Run("bare query lists all offered skills in order found", func(t *testing.T) {
		items := MatchingSkills(found, Switches{User: true, Project: true}, "")
		names := make([]string, len(items))
		for i, it := range items {
			names[i] = it.Label
		}
		want := []string{"review", "commit", "deploy"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		if items[0].Hint != "Reviews staged changes for bugs." {
			t.Fatalf("expected project review description, got %q", items[0].Hint)
		}
	})

	t.Run("matches by name and by description word", func(t *testing.T) {
		byName := MatchingSkills(found, Switches{User: true, Project: true}, "com")
		if len(byName) == 0 || byName[0].Label != "commit" {
			t.Fatalf("byName = %+v", byName)
		}
		byDesc := MatchingSkills(found, Switches{User: true, Project: true}, "bugs")
		if len(byDesc) != 1 || byDesc[0].Label != "review" {
			t.Fatalf("byDesc = %+v", byDesc)
		}
	})

	t.Run("does not match description by letters merely in order", func(t *testing.T) {
		// "srb" appears in order inside "Ships the current build." / "Reviews staged..." only as scattered letters.
		items := MatchingSkills(found, Switches{User: true, Project: true}, "szq")
		if len(items) != 0 {
			t.Fatalf("expected no matches, got %+v", items)
		}
		// "stcb" is in order in "Reviews staged changes for bugs." (s..t..c..b) but not a substring/word match.
		scattered := MatchingSkills(found, Switches{User: true, Project: true}, "stcb")
		if len(scattered) != 0 {
			t.Fatalf("expected scattered description letters not to match, got %+v", scattered)
		}
	})

	t.Run("respects switches and resolves clash after switches", func(t *testing.T) {
		userOnly := MatchingSkills(found, Switches{User: true, Project: false}, "")
		if len(userOnly) != 2 || userOnly[0].Label != "review" || userOnly[0].Hint != "User code review." || userOnly[1].Label != "commit" {
			t.Fatalf("userOnly = %+v", userOnly)
		}
	})
}

// Mirrors pure ranking tests in apps/p4/plugins/prompt/test/template-completion.test.ts.
func TestMatchingTemplates(t *testing.T) {
	found := FoundTemplatesResult{
		Kind: LookedFound,
		Templates: []Template{
			{Name: "review", Description: "Reviews the diff.", ArgumentHint: "[focus]", Path: "/p/review.md", Source: SourceProject},
			{Name: "review", Description: "User review.", Path: "/u/review.md", Source: SourceUser},
			{Name: "explain", Description: "Explains a file.", Path: "/u/explain.md", Source: SourceUser},
		},
	}

	t.Run("bare query lists offered templates with argument hint and trailing-space insert", func(t *testing.T) {
		items := MatchingTemplates(found, Switches{User: true, Project: true}, "")
		if len(items) != 2 {
			t.Fatalf("len = %d, want 2", len(items))
		}
		if items[0].Label != "review" || items[0].Insert != "/review " || items[0].Hint != "[focus] · Reviews the diff." {
			t.Fatalf("first = %+v", items[0])
		}
		if items[1].Label != "explain" || items[1].Insert != "/explain " || items[1].Hint != "Explains a file." {
			t.Fatalf("second = %+v", items[1])
		}
	})

	t.Run("respects switches and offers user template when project switch is off", func(t *testing.T) {
		userOnly := MatchingTemplates(found, Switches{User: true, Project: false}, "")
		if len(userOnly) != 2 || userOnly[0].Hint != "User review." {
			t.Fatalf("userOnly = %+v", userOnly)
		}
		projOnly := MatchingTemplates(found, Switches{User: false, Project: true}, "")
		if len(projOnly) != 1 || projOnly[0].Label != "review" {
			t.Fatalf("projOnly = %+v", projOnly)
		}
	})
}

func TestListedLocationAndContracts(t *testing.T) {
	if err := ValidateListedMachine("m-1"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if err := ValidateListedMachine(""); err == nil {
		t.Fatal("expected error for empty machine")
	}
	if err := ValidateListedFolder(HomeFolder); err != nil {
		t.Fatalf("unexpected err for home folder: %v", err)
	}
	if err := ValidateListedFolder("/work/app"); err != nil {
		t.Fatalf("unexpected err for absolute folder: %v", err)
	}
	if err := ValidateListedFolder("relative/path"); err == nil {
		t.Fatal("expected error for relative folder")
	}
	loc := harness.Location{Machine: "m1", Folder: "/work"}
	if got := LocationKey(loc); got != "m1\n/work" {
		t.Fatalf("LocationKey = %q", got)
	}
	if InstructionsKind.Name != InstructionsKindName ||
		AgentsFilesKind.Name != AgentsFilesKindName ||
		SkillsKind.Name != SkillsKindName ||
		TemplatesKind.Name != TemplatesKindName {
		t.Fatal("unexpected kind names")
	}
}
