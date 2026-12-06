package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/coding"
	piglet "github.com/MichaelKinsy/PiG/coding/piglet"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

func TestPigletSkillLoaderReloadsFileAndInlineSkillsAndWinsCollisions(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cwd := filepath.Join(root, "project")
	agentDir := filepath.Join(root, "agent")
	for _, dir := range []string{home, cwd, agentDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PIG_HOME", agentDir)

	if loader := pigletSkillLoader(nil, cwd, agentDir); loader != nil {
		t.Fatal("pigletSkillLoader(nil) != nil, want nil")
	}
	if loader := pigletSkillLoader(&piglet.Piglet{Name: "no-skills"}, cwd, agentDir); loader != nil {
		t.Fatal("pigletSkillLoader(no skills) != nil, want nil")
	}

	ambientRoot := filepath.Join(root, "ambient")
	wsSkill := makeSkillDir(t, ambientRoot, "ws-only")
	ambientShared := filepath.Join(ambientRoot, "shared")
	if err := os.MkdirAll(ambientShared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ambientShared, "SKILL.md"), []byte("---\nname: shared\ndescription: ambient version\n---\nambient body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pigletRoot := filepath.Join(root, "piglet-skills")
	pigletShared := filepath.Join(pigletRoot, "shared")
	pigletOnly := filepath.Join(pigletRoot, "piglet-only")
	for _, dir := range []string{pigletShared, pigletOnly} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(pigletShared, "SKILL.md"), []byte("---\nname: shared\ndescription: piglet version\n---\npiglet body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pigletOnlyFile := filepath.Join(pigletOnly, "SKILL.md")
	if err := os.WriteFile(pigletOnlyFile, []byte("---\nname: piglet-only\ndescription: v1\n---\nbody v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	manifestPath := filepath.Join(root, "demo.piglet.yaml")
	if err := os.WriteFile(manifestPath, []byte(`name: demo
skills:
  - name: shared
    origins: [local:./piglet-skills/shared]
  - name: piglet-only
    origins: [local:./piglet-skills/piglet-only]
  - name: inline-skill
    description: inline desc
    content: "# inline body"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := piglet.Parse(manifestPath)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	loader := pigletSkillLoader(p, cwd, agentDir)
	if loader == nil {
		t.Fatal("pigletSkillLoader returned nil for Piglet with skills")
	}

	// Empty ambient paths still reload all Piglet file-origin and inline skills.
	defs, diags, err := loader(nil)
	if err != nil {
		t.Fatalf("loader(nil) error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("loader(nil) diagnostics = %+v, want none", diags)
	}
	names := make([]string, len(defs))
	for i, d := range defs {
		names[i] = d.Name
	}
	if !slices.Equal(names, []string{"shared", "piglet-only", "inline-skill"}) {
		t.Fatalf("loader(nil) names = %v, want [shared piglet-only inline-skill]", names)
	}
	if defs[2].FilePath != p.SourcePath() {
		t.Fatalf("inline skill FilePath = %q, want %q", defs[2].FilePath, p.SourcePath())
	}

	// Edit file-origin skill on disk and reload with ambient + colliding + missing extension paths.
	if err := os.WriteFile(pigletOnlyFile, []byte("---\nname: piglet-only\ndescription: v2\n---\nbody v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingExtPath := filepath.Join(root, "does-not-exist")
	defs, diags, err = loader([]string{"", wsSkill, ambientShared, missingExtPath})
	if err != nil {
		t.Fatalf("loader(ambient+missing) error: %v", err)
	}
	names = make([]string, len(defs))
	byName := make(map[string]*codingagent.SkillDef, len(defs))
	for i, d := range defs {
		names[i] = d.Name
		byName[d.Name] = d
	}
	if !slices.Equal(names, []string{"ws-only", "shared", "piglet-only", "inline-skill"}) {
		t.Fatalf("names = %v, want [ws-only shared piglet-only inline-skill]", names)
	}
	if byName["shared"].Description != "piglet version" {
		t.Fatalf("shared description = %q, want %q (Piglet wins on name conflict)", byName["shared"].Description, "piglet version")
	}
	if byName["piglet-only"].Description != "v2" {
		t.Fatalf("piglet-only description = %q, want %q (edited on disk)", byName["piglet-only"].Description, "v2")
	}
	// Missing extension path produces a warning diagnostic; no spurious collision diagnostic for shared.
	var sawMissing, sawCollision bool
	for _, d := range diags {
		if strings.Contains(d.Message, "does not exist") {
			sawMissing = true
		}
		if d.Type == "collision" {
			sawCollision = true
		}
	}
	if !sawMissing || sawCollision {
		t.Fatalf("diagnostics = %+v, want missing-path warning and no collision", diags)
	}

	// Removing a Piglet file-origin skill surfaces an error rather than silently dropping it.
	if err := os.RemoveAll(pigletOnly); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loader(nil); err == nil {
		t.Fatal("loader succeeded after Piglet skill directory was removed, want error")
	}
}

func TestInteractiveReplacementWiresPigletSkillLoaderAndCollectedSkillPaths(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cwd := filepath.Join(root, "project")
	agentDir := filepath.Join(root, "agent")
	wsSkill := filepath.Join(cwd, ".agents", "skills", "ws-skill")
	pigletSkill := filepath.Join(root, "piglet-skills", "p-skill")
	for _, dir := range []string{home, agentDir, wsSkill, pigletSkill} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PIG_HOME", agentDir)
	if err := os.WriteFile(filepath.Join(wsSkill, "SKILL.md"), []byte("---\nname: ws-skill\ndescription: workspace\n---\nws\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pigletSkill, "SKILL.md"), []byte("---\nname: p-skill\ndescription: piglet\n---\np\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &piglet.Piglet{
		Name: "replace-demo",
		Skills: []piglet.SkillEntry{
			{Name: "p-skill", Origins: []string{"local:" + pigletSkill}},
			{Name: "inline", Description: "inline", Content: "# inline"},
		},
	}

	services, err := coding.CreateAgentSessionServices(coding.CreateAgentSessionServicesOptions{CWD: cwd, AgentDir: agentDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(services.Close)
	manager, err := coding.NewInMemorySessionManager(cwd)
	if err != nil {
		t.Fatal(err)
	}
	session, err := coding.NewSession(services, coding.SessionOptions{SessionManager: manager, SkipBuiltinTools: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	builder := &cliRuntimeBuilder{agentDir: agentDir, activePiglet: p}
	build := &cliBuild{
		CWD:            cwd,
		Services:       services,
		ProjectTrusted: true,
		SkillInputs:    []string{wsSkill},
		SourceResolver: newStartupExtensionSourceResolver(nil),
	}
	if err := builder.loadPromptResources(build, []string{"read"}, nil); err != nil {
		t.Fatalf("loadPromptResources: %v", err)
	}
	// build.SkillInputs keeps only collected ambient paths (not Piglet paths) so LoadSkills does not double-load Piglet skills.
	if !slices.Equal(build.SkillInputs, []string{wsSkill}) {
		t.Fatalf("build.SkillInputs = %v, want [%s]", build.SkillInputs, wsSkill)
	}

	replacement := builder.interactiveReplacement(build, session, nil)
	if replacement.LoadSkills == nil {
		t.Fatal("interactiveReplacement.LoadSkills = nil, want Piglet skill loader")
	}
	if !slices.Equal(replacement.SkillPaths, []string{wsSkill}) {
		t.Fatalf("interactiveReplacement.SkillPaths = %v, want [%s]", replacement.SkillPaths, wsSkill)
	}
	reloaded, _, err := replacement.LoadSkills(nil)
	if err != nil {
		t.Fatalf("replacement.LoadSkills(nil) = %v", err)
	}
	if len(reloaded) != 2 || reloaded[0].Name != "p-skill" || reloaded[1].Name != "inline" {
		t.Fatalf("replacement.LoadSkills(nil) = %+v, want [p-skill inline]", reloaded)
	}
}
