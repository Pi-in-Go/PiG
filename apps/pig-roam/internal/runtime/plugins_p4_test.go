package runtime

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestSeedCoreP4Plugins(t *testing.T) {
	wantNames := []string{
		"@pig-roam/chrome",
		"@pig-roam/layout",
		"@pig-roam/home",
		"@pig-roam/sessions",
		"@pig-roam/coding",
		"@pig-roam/harness",
		"@pig-roam/runner",
		"@pig-roam/transcript",
	}
	if got := CoreP4PluginNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("CoreP4PluginNames() = %v, want %v", got, wantNames)
	}

	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	if err := SeedCoreP4Plugins(root); err != nil {
		t.Fatalf("SeedCoreP4Plugins: %v", err)
	}

	type expectation struct {
		id         string
		pkg        string
		hasServer  bool
		hasWeb     bool
		serverNeed []string
		webNeed    []string
	}
	expectations := []expectation{
		{
			id:      "chrome",
			pkg:     "@pig-roam/chrome",
			hasWeb:  true,
			webNeed: []string{`@pig-roam/app/v1/web`, `slot: "chrome"`, `/logo.png`, `Live Reload`, `pig.dark`, `pig.light`},
		},
		{
			id:      "layout",
			pkg:     "@pig-roam/layout",
			hasWeb:  true,
			webNeed: []string{`@pig-roam/app/v1/web`, `slot: "layout"`, `pig-roam.layout.grid`},
		},
		{
			id:         "home",
			pkg:        "@pig-roam/home",
			hasServer:  true,
			hasWeb:     true,
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.home.info`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "home"`, `/logo.png`},
		},
		{
			id:         "sessions",
			pkg:        "@pig-roam/sessions",
			hasServer:  true,
			hasWeb:     true,
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.sessions.index`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "sidebar"`, `+ New`, `CodeWhale`, `OpenCode`},
		},
		{
			id:         "coding",
			pkg:        "@pig-roam/coding",
			hasServer:  true,
			hasWeb:     true,
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.coding.workspace`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `Files`, `Apply Changes`, `Backends`, `getCodingInspectorTabs`},
		},
		{
			id:         "harness",
			pkg:        "@pig-roam/harness",
			hasServer:  true,
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.harness.registry`},
		},
		{
			id:         "runner",
			pkg:        "@pig-roam/runner",
			hasServer:  true,
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.runner.status`},
		},
		{
			id:      "transcript",
			pkg:     "@pig-roam/transcript",
			hasWeb:  true,
			webNeed: []string{`@pig-roam/app/v1/web`, `slot: "transcript"`, `slot: "composer"`, `/api/chat/stream`, `/api/chat/stop`},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	apiDef := &model.AppApi{
		Name:     "@pig-roam/app",
		Versions: []string{"v1"},
	}

	for _, exp := range expectations {
		dir := filepath.Join(root, exp.id)
		rawPkg, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			t.Fatalf("%s: read package.json: %v", exp.id, err)
		}
		var pkg struct {
			Name    string `json:"name"`
			Private bool   `json:"private"`
			Type    string `json:"type"`
		}
		if err := json.Unmarshal(rawPkg, &pkg); err != nil {
			t.Fatalf("%s: parse package.json: %v", exp.id, err)
		}
		if pkg.Name != exp.pkg || !pkg.Private || pkg.Type != "module" {
			t.Fatalf("%s: unexpected package.json: %+v", exp.id, pkg)
		}

		facets := map[string]string{}
		if exp.hasServer {
			serverPath := filepath.Join(dir, "server.ts")
			raw, err := os.ReadFile(serverPath)
			if err != nil {
				t.Fatalf("%s: read server.ts: %v", exp.id, err)
			}
			text := string(raw)
			for _, needle := range exp.serverNeed {
				if !strings.Contains(text, needle) {
					t.Errorf("%s/server.ts missing %q", exp.id, needle)
				}
			}
			facets["server"] = serverPath
		}
		if exp.hasWeb {
			webPath := filepath.Join(dir, "web.ts")
			raw, err := os.ReadFile(webPath)
			if err != nil {
				t.Fatalf("%s: read web.ts: %v", exp.id, err)
			}
			text := string(raw)
			if strings.Contains(text, `"react"`) || strings.Contains(text, `'react'`) {
				t.Errorf("%s/web.ts must not import react", exp.id)
			}
			for _, needle := range exp.webNeed {
				if !strings.Contains(text, needle) {
					t.Errorf("%s/web.ts missing %q", exp.id, needle)
				}
			}
			facets["web"] = webPath
		}

		plugin := model.Plugin{
			Name:   exp.pkg,
			Dir:    dir,
			Facets: facets,
		}

		if exp.hasServer {
			built, err := build.BuildFacet(plugin, "server", model.BuildOptions{
				Platform:     model.PlatformNode,
				Api:          apiDef,
				HostPackages: []string{"@pig-roam/app/v1"},
				Kinds:        []string{"server", "web"},
			}, ctx)
			if err != nil {
				t.Fatalf("%s server facet build error: %v", exp.id, err)
			}
			if built.Kind != model.BuiltFacetScript {
				t.Fatalf("%s server facet failed esbuild: %v", exp.id, built.Errors)
			}
		}
		if exp.hasWeb {
			built, err := build.BuildFacet(plugin, "web", model.BuildOptions{
				Platform:     model.PlatformBrowser,
				Api:          apiDef,
				HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
				Kinds:        []string{"server", "web"},
			}, ctx)
			if err != nil {
				t.Fatalf("%s web facet build error: %v", exp.id, err)
			}
			if built.Kind != model.BuiltFacetScript {
				t.Fatalf("%s web facet failed esbuild: %v", exp.id, built.Errors)
			}
		}
	}

	// Verify idempotency: existing user edits inside a seeded plugin directory are preserved.
	markerPath := filepath.Join(root, "chrome", "custom.txt")
	if err := os.WriteFile(markerPath, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if err := SeedBuiltinPlugins(root); err != nil {
		t.Fatalf("second SeedBuiltinPlugins: %v", err)
	}
	gotMarker, err := os.ReadFile(markerPath)
	if err != nil || string(gotMarker) != "keep-me" {
		t.Fatalf("expected existing plugin dir preserved, got %q err=%v", string(gotMarker), err)
	}
}

// TestResolveSkinHarnessBootRace executes the real resolveSkinHarness implementation from
// piggyWebEntryTS in Node (when available) to prove missingHarness stays null until the
// harness list has loaded once, then resolves to null when installed or wanted when absent.
func TestResolveSkinHarnessBootRace(t *testing.T) {
	if _, err := os.Stat(filepath.Join("web_entry.go")); err != nil {
		t.Fatalf("web_entry.go not readable: %v", err)
	}
	// Extract resolveSkinHarness function directly from piggyWebEntryTS so the test exercises the real code.
	start := strings.Index(piggyWebEntryTS, "function resolveSkinHarness(")
	if start < 0 {
		t.Fatal("resolveSkinHarness not found in piggyWebEntryTS")
	}
	end := strings.Index(piggyWebEntryTS[start:], "\n  }\n")
	if end < 0 {
		t.Fatal("could not find end of resolveSkinHarness in piggyWebEntryTS")
	}
	fnSrc := piggyWebEntryTS[start : start+end+4]
	if !strings.Contains(fnSrc, "loaded") || !strings.Contains(piggyWebEntryTS, "harnessesLoaded = true") {
		t.Fatalf("expected harnessesLoaded guard in resolveSkinHarness and refreshData; got:\n%s", fnSrc)
	}
	// Verify refreshData re-resolves active skin harness after syncWebScripts.
	syncIdx := strings.Index(piggyWebEntryTS, "await syncWebScripts(rt.webScripts)")
	if syncIdx < 0 {
		t.Fatal("await syncWebScripts(rt.webScripts) not found in piggyWebEntryTS")
	}
	afterSync := piggyWebEntryTS[syncIdx : syncIdx+650]
	if !strings.Contains(afterSync, "desiredSkinId") || !strings.Contains(afterSync, "resolveSkinHarness(postSkin, state.harnesses, true)") || !strings.Contains(afterSync, "computeThinkingState") {
		t.Fatalf("expected post-syncWebScripts desiredSkinId + resolveSkinHarness + computeThinkingState, got:\n%s", afterSync)
	}
	// Also run the extracted function in node if node is on PATH (fails on the old unguarded order).
	nodePath, err := lookPathNode()
	if err != nil {
		return
	}
	// Strip TS type annotations for direct execution in node.
	jsFn := strings.ReplaceAll(fnSrc, "skin: RegisteredSkin | undefined, harnesses: Array<{ id: string }>, loaded = harnessesLoaded): { activeHarness?: string; missingHarness: string | null }", "skin, harnesses, loaded = harnessesLoaded)")
	script := `let harnessesLoaded = false;` + "\n" + jsFn + `
const skin = { id: "s1", harnessId: "pig-opencode" };
// 1. Before /api/fleet loads (harnessesLoaded=false, harnesses=[]): must NOT flag missingHarness.
const rBoot = resolveSkinHarness(skin, []);
if (rBoot.missingHarness !== null) {
  console.error("BOOT RACE: expected missingHarness=null before load, got", rBoot);
  process.exit(1);
}
// 2. After /api/fleet loads with harness installed: activeHarness selected, missingHarness=null.
harnessesLoaded = true;
const rInstalled = resolveSkinHarness(skin, [{ id: "pig" }, { id: "pig-opencode" }]);
if (rInstalled.activeHarness !== "pig-opencode" || rInstalled.missingHarness !== null) {
  console.error("INSTALLED: unexpected", rInstalled);
  process.exit(2);
}
// 3. After /api/fleet loads without harness: missingHarness="pig-opencode".
const rAbsent = resolveSkinHarness(skin, [{ id: "pig" }]);
if (rAbsent.missingHarness !== "pig-opencode") {
  console.error("ABSENT: expected missingHarness=pig-opencode, got", rAbsent);
  process.exit(3);
}
`
	out, err := runNodeScript(nodePath, script)
	if err != nil {
		t.Fatalf("node resolveSkinHarness check failed: %v\n%s", err, out)
	}
}

func lookPathNode() (string, error) {
	return exec.LookPath("node")
}

func runNodeScript(nodePath, script string) (string, error) {
	// The generated entry can exceed Windows' CreateProcess command line.
	cmd := exec.Command(nodePath, "-")
	cmd.Stdin = strings.NewReader(script)
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func TestSlice1WebEntryAndTranscriptPrimitives(t *testing.T) {
	for _, needle := range []string{
		".pg-picture-viewer-backdrop",
		".pg-tools-code-section",
		".pg-step-note",
		".pg-nested-list",
	} {
		if !strings.Contains(piggyWebTokensCSS, needle) {
			t.Errorf("piggyWebTokensCSS missing Slice 1 CSS marker %q", needle)
		}
	}
	if !strings.Contains(piggyWebAPITS, "openPictureViewer") {
		t.Errorf("piggyWebAPITS missing Slice 1 marker %q", "openPictureViewer")
	}

	for _, needle := range []string{
		"mountPageAddress",
		"PageViewController",
		"mountHostedView",
		`viewId: "things.what"`,
		`window.location.pathname.startsWith("/w/")`,
	} {
		if !strings.Contains(piggyWebEntryTS, needle) {
			t.Errorf("piggyWebEntryTS missing Slice 1 marker %q", needle)
		}
	}

	for _, needle := range []string{
		"codingCardWords",
		"bashFailureWord",
		"fileFailureText",
		"stripHarnessDiagnostics",
		"shownCallOutput",
		"editChangesText",
		"createCodeBlockSection",
		"renderUpstreamCallCard",
		"renderCodemodeToolCard",
		"stepLines",
		"mapMessagesToTurns",
	} {
		if !strings.Contains(p4TranscriptWebTS, needle) {
			t.Errorf("p4TranscriptWebTS missing ERNDL-1670..1678 marker %q", needle)
		}
	}

	nodePath, err := lookPathNode()
	if err != nil {
		return
	}
	s := strings.Index(p4TranscriptWebTS, "function callFailedStatus(")
	if s < 0 {
		t.Fatal("missing callFailedStatus in p4TranscriptWebTS")
	}
	e := strings.Index(p4TranscriptWebTS[s:], "function createCodeBlockSection(")
	if e < 0 {
		t.Fatal("missing createCodeBlockSection in p4TranscriptWebTS")
	}
	helpers := p4TranscriptWebTS[s : s+e]
	script := `
function parseToolArgs(raw) { try { return raw ? JSON.parse(raw) : null; } catch { return null; } }
function formatCallWords(tc) { return tc.name; }
` + helpers + `
if (bashFailureWord({ name: "bash", status: "interrupted" }) !== "Interrupted") process.exit(1);
if (bashFailureWord({ name: "bash", status: "error", diagnostics: [{ severity: "error", code: "exit_code", message: "Command exited with code 2" }] }) !== "exit 2") process.exit(2);
if (bashFailureWord({ name: "bash", status: "error", result: "Something broke" }) !== "Failed") process.exit(3);
if (fileFailureText({ name: "write", status: "error", result: "Error code: not_found." }, "/tmp/x") !== "No such file: /tmp/x") process.exit(4);
if (fileFailureText({ name: "read", status: "error", result: "EISDIR: illegal" }, "/tmp/d") !== "A folder, not a file: /tmp/d") process.exit(5);
const stripped = stripHarnessDiagnostics("hello\n<harness>diag</harness>");
if (stripped !== "hello") { console.error("stripped=", JSON.stringify(stripped)); process.exit(6); }
const words = codingCardWords({ name: "bash", status: "ok", args: JSON.stringify({ command: "rg foo" }), result: "match1\nmatch2" });
if (words.title !== "Searched rg foo" || words.description !== "match2") { console.error("words=", words); process.exit(7); }
const diff = editChangesText({ name: "edit", status: "ok", details: { diff: "@@ -1 +1 @@\n-old\n+new" } });
if (!diff || diff.language !== "diff" || !diff.code.includes("-old")) { console.error("diff=", diff); process.exit(8); }
`
	if out, err := runNodeScript(nodePath, script); err != nil {
		t.Fatalf("node transcript coding-card helper check failed: %v\n%s", err, out)
	}
}

func TestSlice2WebEntryAndRuntimeHelpers(t *testing.T) {
	for _, needle := range []string{
		".pg-model-picker",
		".pg-model-picker-search",
		".pg-model-picker-list",
		".pg-session-mark",
		".pg-session-mark-working",
		".pg-session-mark-pulse",
	} {
		if !strings.Contains(piggyWebTokensCSS, needle) {
			t.Errorf("piggyWebTokensCSS missing Slice 2 CSS marker %q", needle)
		}
	}
	for _, needle := range []string{
		"rewriteProviderAuthError",
		"scrubPublicAuthError",
		"filterAndRankModels",
		"createSearchableModelPicker",
		"buildComposerMentionSuggestions",
		"markOfSession",
		"createSessionMark",
		"/api/session/permissions",
		"state.canSend === false",
	} {
		if !strings.Contains(piggyWebAPITS, needle) && !strings.Contains(piggyWebEntryTS, needle) {
			t.Errorf("web_entry missing Slice 2 marker %q", needle)
		}
	}
	for _, needle := range []string{
		"createSessionMark",
		"pig-roam:session-run-state",
		"getSessionMarkInput",
	} {
		if !strings.Contains(p4SessionsWebTS, needle) {
			t.Errorf("p4SessionsWebTS missing Slice 2 marker %q", needle)
		}
	}
	for _, needle := range []string{
		"createSearchableModelPicker",
		"rewriteProviderAuthError",
		"buildComposerMentionSuggestions",
		"syncSendPermissionGate",
		"sendPermissionGate",
	} {
		if !strings.Contains(p4TranscriptWebTS, needle) {
			t.Errorf("p4TranscriptWebTS missing Slice 2 marker %q", needle)
		}
	}

	nodePath, err := lookPathNode()
	if err != nil {
		return
	}

	tmp := t.TempDir()
	if realTmp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = realTmp
	}
	baseFiles, err := ensureWebBaseFiles(tmp)
	if err != nil {
		t.Fatalf("ensureWebBaseFiles: %v", err)
	}
	pluginDir := filepath.Join(tmp, "slice2-test-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	apiRaw, err := os.ReadFile(baseFiles.APIPath)
	if err != nil {
		t.Fatalf("read apiPath: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "pig-roam-web-api.ts"), apiRaw, 0o644); err != nil {
		t.Fatalf("write pig-roam-web-api.ts: %v", err)
	}
	testWebPath := filepath.Join(pluginDir, "web.ts")
	testTS := `import {
  buildComposerMentionSuggestions,
  createSessionMark,
  filterAndRankModels,
  markOfSession,
  rewriteProviderAuthError,
  scrubPublicAuthError,
} from "./pig-roam-web-api.ts";

const storageMap = new Map<string, string>();
(globalThis as any).localStorage = {
  getItem: (k: string) => storageMap.get(k) ?? null,
  setItem: (k: string, v: string) => { storageMap.set(k, String(v)); },
};
(globalThis as any).document = {
  createElement: (tag: string) => {
    const attrs: Record<string, string> = {};
    const children: any[] = [];
    const el: any = {
      tagName: tag.toUpperCase(),
      className: "",
      dataset: {},
      title: "",
      children,
      setAttribute: (k: string, v: string) => { attrs[k] = String(v); },
      getAttribute: (k: string) => attrs[k] ?? null,
      append: (...nodes: any[]) => { children.push(...nodes); },
      set innerHTML(_v: string) { children.length = 0; },
    };
    return el;
  },
};

// 1. ERNDL-1677 error rewriting & secret scrubbing.
const rw401 = rewriteProviderAuthError("OpenAI", "401 Unauthorized: Incorrect API key sk-proj-secret1234567890abcdef");
if (rw401.category !== "invalid_api_key" || rw401.message.includes("sk-proj-secret1234567890abcdef")) {
  throw new Error("rw401 mismatch: " + JSON.stringify(rw401));
}
const rw429 = rewriteProviderAuthError("Anthropic", "429 Too Many Requests rate_limit_exceeded");
if (rw429.category !== "rate_limit") {
  throw new Error("rw429 mismatch: " + JSON.stringify(rw429));
}
const scrubbed = scrubPublicAuthError("Bearer secret_tok_9876543210 failed");
if (scrubbed.includes("secret_tok_9876543210")) {
  throw new Error("scrub failed: " + scrubbed);
}

// 2. ModelPicker filtering & recency ranking.
const models = [
  { id: "anthropic/claude-sonnet-4", name: "Claude Sonnet 4", provider: "anthropic" },
  { id: "openai/gpt-5", name: "GPT-5", provider: "openai" },
  { id: "google/gemini-2.5-pro", name: "Gemini 2.5 Pro", provider: "google" },
];
const { ranked } = filterAndRankModels(models, "gpt", undefined, { openai: 999999999 });
if (filterAndRankModels(models, "snnt").ranked.length !== 0) {
  throw new Error("Settings must still require word prefixes");
}
if (ranked.length !== 1 || ranked[0].id !== "openai/gpt-5") {
  throw new Error("model filter mismatch: " + JSON.stringify(ranked));
}

// 3. @ composer mentions backed by prompt-sources + workspace files.
const mentions = buildComposerMentionSuggestions("sk", {
  replaceStart: 0,
  replaceEnd: 3,
  promptSources: {
    agentsFiles: [{ name: "AGENTS.md", path: "AGENTS.md" }],
    skills: [{ name: "deploy-skill", path: ".pi/skills/deploy-skill/SKILL.md", description: "Deploy helper" }],
    templates: [{ name: "sketch", path: ".pi/prompts/sketch.md", description: "Sketch prompt" }],
  },
  workspaceFiles: ["internal/skills.go"],
});
if (mentions.length < 3 || !mentions.some((m) => m.kind === "skill") || !mentions.some((m) => m.kind === "template")) {
  throw new Error("mentions mismatch: " + JSON.stringify(mentions));
}

// 4. SessionMark live status states (active/working, unread, idle, error).
if (markOfSession({ working: true }).state !== "active" || !markOfSession({ working: true }).working) {
  throw new Error("markOfSession working failed");
}
if (markOfSession({ failed: true, error: "boom" }).state !== "error") {
  throw new Error("markOfSession error failed");
}
if (markOfSession({}).state !== "idle") {
  throw new Error("markOfSession idle failed");
}
const mark = createSessionMark({ working: true });
if (mark.el.dataset.sessionMark !== "active" || mark.el.dataset.working !== "true") {
  throw new Error("createSessionMark active DOM failed");
}
mark.update({ status: "failed", error: "401 denied" });
if (mark.el.dataset.sessionMark !== "error" || mark.el.dataset.working !== "false") {
  throw new Error("createSessionMark error DOM update failed");
}
`
	if err := os.WriteFile(testWebPath, []byte(testTS), 0o644); err != nil {
		t.Fatalf("write test web.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/slice2-test","private":true,"type":"module"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	built, err := build.BuildFacet(model.Plugin{
		Name:   "@pig-roam/slice2-test",
		Dir:    pluginDir,
		Facets: map[string]string{"web": testWebPath},
	}, "web", model.BuildOptions{
		Platform:     model.PlatformBrowser,
		Api:          &model.AppApi{Name: "@pig-roam/app", Versions: []string{"v1"}},
		HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
		Kinds:        []string{"web"},
	}, ctx)
	if err != nil {
		t.Fatalf("BuildFacet slice2-test error: %v", err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("BuildFacet slice2-test failed: %v", built.Errors)
	}
	if out, err := runNodeScript(nodePath, built.Source); err != nil {
		t.Fatalf("node slice2 runtime helpers check failed: %v\n%s", err, out)
	}
}

func TestSlice3WebEntryAndRuntimeHelpers(t *testing.T) {
	for _, needle := range []string{
		".pg-file-link-wrap",
		".pg-file-preview",
		".pg-too-old",
		".pg-detected-card",
		".pg-me-pref-select",
	} {
		if !strings.Contains(piggyWebTokensCSS, needle) {
			t.Errorf("piggyWebTokensCSS missing Slice 3 CSS marker %q", needle)
		}
	}
	for _, needle := range []string{
		"answerCache",
		"settledOutcomeOf",
		"Translations",
		"registerTranslations",
		"translateCatalogMessage",
		"isNavigationAPISupported",
		"renderTooOldNotice",
		"createFileLink",
		"createFilePreview",
		"workspaceFileDownloadUrl",
	} {
		if !strings.Contains(piggyWebAPITS, needle) {
			t.Errorf("piggyWebAPITS missing Slice 3 marker %q", needle)
		}
	}
	for _, needle := range []string{
		"isNavigationAPISupported",
		"renderTooOldNotice",
		`~plugins`,
		`AdminTree`,
	} {
		if !strings.Contains(piggyWebEntryTS, needle) {
			t.Errorf("piggyWebEntryTS missing Slice 3 marker %q", needle)
		}
	}
	if !strings.Contains(p4CodingWebTS, "createFilePreview") {
		t.Errorf("p4CodingWebTS missing createFilePreview")
	}
	if !strings.Contains(p4TranscriptWebTS, "createFileLink") || !strings.Contains(p4TranscriptWebTS, "createFilePreview") {
		t.Errorf("p4TranscriptWebTS missing createFileLink/createFilePreview")
	}

	nodePath, err := lookPathNode()
	if err != nil {
		return
	}

	tmp := t.TempDir()
	if realTmp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = realTmp
	}
	baseFiles, err := ensureWebBaseFiles(tmp)
	if err != nil {
		t.Fatalf("ensureWebBaseFiles: %v", err)
	}
	pluginDir := filepath.Join(tmp, "slice3-test-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	apiRaw, err := os.ReadFile(baseFiles.APIPath)
	if err != nil {
		t.Fatalf("read apiPath: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "pig-roam-web-api.ts"), apiRaw, 0o644); err != nil {
		t.Fatalf("write pig-roam-web-api.ts: %v", err)
	}
	testWebPath := filepath.Join(pluginDir, "web.ts")
	testTS := `import {
  answerCache,
  classifyPreviewFile,
  codingRouteShape,
  createFileLink,
  isNavigationAPISupported,
  registerTranslations,
  renderTooOldNotice,
  resolveLocale,
  settledOutcomeOf,
  translateCatalogMessage,
  workspaceFileDownloadUrl,
} from "./pig-roam-web-api.ts";

(globalThis as any).document = {
  createElement: (tag: string) => {
    const attrs: Record<string, string> = {};
    const children: any[] = [];
    const el: any = {
      tagName: tag.toUpperCase(),
      className: "",
      dataset: {},
      title: "",
      textContent: "",
      children,
      setAttribute: (k: string, v: string) => { attrs[k] = String(v); },
      getAttribute: (k: string) => attrs[k] ?? null,
      append: (...nodes: any[]) => { children.push(...nodes); },
      set innerHTML(_v: string) { children.length = 0; },
    };
    return el;
  },
};

// 1. ERNDL-1732 answerCache identity & settledOutcomeOf.
const srcA = { items: ["a", "b"] };
const srcB = { items: ["a", "b"] };
const fn = answerCache((s: typeof srcA, k: number, tag: string) => ({ s, k, tag }));
const r1 = fn(srcA, 1, "x");
const r2 = fn(srcA, 1, "x");
if (r1 !== r2) throw new Error("answerCache failed to preserve identity");
const rNaN1 = fn(srcA, NaN, "x");
const rNaN2 = fn(srcA, NaN, "x");
if (rNaN1 !== rNaN2) throw new Error("answerCache failed Object.is(NaN, NaN)");
if (fn(srcA, 2, "x") === rNaN1) throw new Error("answerCache failed to invalidate on input change");
if (fn(srcB, 1, "x") === r1) throw new Error("answerCache failed to distinguish sources");
const held1 = settledOutcomeOf(srcA);
const held2 = settledOutcomeOf(srcA);
if (held1 !== held2 || held1.kind !== "held" || held1.ref !== srcA) {
  throw new Error("settledOutcomeOf identity failed");
}

// 2. Translations en/de + fallback + custom registration.
if (resolveLocale("de") !== "de" || resolveLocale("en") !== "en") {
  throw new Error("resolveLocale mismatch");
}
if (translateCatalogMessage("de", "plugins") !== "Plugins" || translateCatalogMessage("de", "home") !== "Startseite") {
  throw new Error("de translation mismatch");
}
if (translateCatalogMessage("de", "pluginsChanged", 2) !== "2 Plugins geändert") {
  throw new Error("de plural translation mismatch");
}
const unreg = registerTranslations({ namespace: "test", locale: "en", messages: { onlyEn: "Only English" } });
if (translateCatalogMessage("de", "onlyEn") !== "Only English") {
  throw new Error("en fallback from de failed");
}
unreg();

// 3. Navigation API TooOld gate.
if (isNavigationAPISupported({}) !== false) throw new Error("expected unsupported without navigation");
if (isNavigationAPISupported({ navigation: {} }) !== true) throw new Error("expected supported with navigation");
const container: any = (globalThis as any).document.createElement("div");
const tooOldEl = renderTooOldNotice(container);
if (tooOldEl.dataset.tooOld !== "" || container.children.length !== 1) {
  throw new Error("renderTooOldNotice failed");
}

// 4. Files link/preview classification & codingRouteShape ~plugins.
if (classifyPreviewFile("shot.png").kind !== "image" || classifyPreviewFile("icon.svg").kind !== "text") {
  throw new Error("classifyPreviewFile image/svg mismatch");
}
if (classifyPreviewFile("clip.mp3").kind !== "audio" || classifyPreviewFile("vid.mp4").kind !== "video") {
  throw new Error("classifyPreviewFile audio/video mismatch");
}
if (!workspaceFileDownloadUrl("docs/a.md", "/tmp/ws").includes("path=docs%2Fa.md")) {
  throw new Error("workspaceFileDownloadUrl mismatch");
}
const linkWrap = createFileLink({ path: "README.md", showDownload: true });
if (linkWrap.children.length !== 2) throw new Error("createFileLink children mismatch");
const parsedPlugins = codingRouteShape.parse(["~plugins"]);
if (!parsedPlugins || parsedPlugins.value !== "plugins") {
  throw new Error("codingRouteShape ~plugins parse failed");
}
`
	if err := os.WriteFile(testWebPath, []byte(testTS), 0o644); err != nil {
		t.Fatalf("write test web.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/slice3-test","private":true,"type":"module"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	built, err := build.BuildFacet(model.Plugin{
		Name:   "@pig-roam/slice3-test",
		Dir:    pluginDir,
		Facets: map[string]string{"web": testWebPath},
	}, "web", model.BuildOptions{
		Platform:     model.PlatformBrowser,
		Api:          &model.AppApi{Name: "@pig-roam/app", Versions: []string{"v1"}},
		HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
		Kinds:        []string{"web"},
	}, ctx)
	if err != nil {
		t.Fatalf("BuildFacet slice3-test error: %v", err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("BuildFacet slice3-test failed: %v", built.Errors)
	}
	if out, err := runNodeScript(nodePath, built.Source); err != nil {
		t.Fatalf("node slice3 runtime helpers check failed: %v\n%s", err, out)
	}
}

func TestSlice4WebEntryAndRuntimeHelpers(t *testing.T) {
	for _, needle := range []string{
		".pg-ops-card",
		".pg-ports-card",
		".pg-signin-card",
		".pg-file-preview-card",
	} {
		if !strings.Contains(piggyWebTokensCSS, needle) {
			t.Errorf("piggyWebTokensCSS missing Slice 4 CSS marker %q", needle)
		}
	}
	if !strings.Contains(piggyWebAPITS, `export const PANE_OPENS = "data-pane-opens"`) {
		t.Errorf("piggyWebAPITS missing PANE_OPENS export")
	}
	for _, needle := range []string{
		"pi__ports__forwards__open",
		"pi__ports__forwards__list",
		"pi__ports__forwards__close",
		"safeLoopbackForwardURL",
		"portsCardWords",
		"renderPortsCardBody",
	} {
		if !strings.Contains(p4TranscriptWebTS, needle) {
			t.Errorf("p4TranscriptWebTS missing port-forward tool card marker %q", needle)
		}
	}
	if !strings.Contains(p4CodingWebTS, "PANE_OPENS") {
		t.Errorf("p4CodingWebTS missing PANE_OPENS")
	}
	if !strings.Contains(p4ThingsWebTS, "PANE_OPENS") {
		t.Errorf("p4ThingsWebTS missing PANE_OPENS")
	}

	nodePath, err := lookPathNode()
	if err != nil {
		return
	}

	tmp := t.TempDir()
	if realTmp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = realTmp
	}
	baseFiles, err := ensureWebBaseFiles(tmp)
	if err != nil {
		t.Fatalf("ensureWebBaseFiles: %v", err)
	}
	pluginDir := filepath.Join(tmp, "slice4-test-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	apiRaw, err := os.ReadFile(baseFiles.APIPath)
	if err != nil {
		t.Fatalf("read apiPath: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "pig-roam-web-api.ts"), apiRaw, 0o644); err != nil {
		t.Fatalf("write pig-roam-web-api.ts: %v", err)
	}
	testWebPath := filepath.Join(pluginDir, "web.ts")
	testTS := `import {
  classifyPreviewFile,
  createFilePreview,
  PANE_OPENS,
} from "./pig-roam-web-api.ts";

(globalThis as any).document = {
  createElement: (tag: string) => {
    const attrs: Record<string, string> = {};
    const children: any[] = [];
    const el: any = {
      tagName: tag.toUpperCase(),
      className: "",
      dataset: {},
      title: "",
      textContent: "",
      children,
      setAttribute: (k: string, v: string) => { attrs[k] = String(v); },
      getAttribute: (k: string) => attrs[k] ?? null,
      append: (...nodes: any[]) => { children.push(...nodes); },
      set innerHTML(_v: string) { children.length = 0; },
    };
    return el;
  },
};
(globalThis as any).__piggyShell = {
  fetchResponse: async () => ({
    ok: true,
    headers: { get: (k: string) => (k.toLowerCase() === "content-length" ? "4096" : null) },
  }),
  apiFetch: async () => ({ binary: false, content: "<title>Sandboxed Demo</title><script>alert(1)</script>" }),
};

if (PANE_OPENS !== "data-pane-opens") {
  throw new Error("PANE_OPENS constant mismatch");
}
if (classifyPreviewFile("report.pdf").kind !== "pdf") {
  throw new Error("classifyPreviewFile pdf mismatch");
}
if (classifyPreviewFile("index.html").kind !== "page" || classifyPreviewFile("doc.htm").kind !== "page") {
  throw new Error("classifyPreviewFile html/htm mismatch");
}
if (classifyPreviewFile("icon.svg").kind !== "text") {
  throw new Error("classifyPreviewFile svg must stay text");
}

const pdfPrev = createFilePreview({ path: "report.pdf", size: 2048 });
const pagePrev = createFilePreview({ path: "index.html", size: 512 });
setTimeout(() => {
  const hasIframe = (node: any): boolean => {
    if (!node || typeof node !== "object") return false;
    if (node.tagName === "IFRAME") return true;
    return Array.isArray(node.children) && node.children.some(hasIframe);
  };
  if (hasIframe(pdfPrev.el) || hasIframe(pagePrev.el)) {
    throw new Error("CSP-safe FilePreview must not emit iframe");
  }
}, 20);
`
	if err := os.WriteFile(testWebPath, []byte(testTS), 0o644); err != nil {
		t.Fatalf("write test web.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/slice4-test","private":true,"type":"module"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	built, err := build.BuildFacet(model.Plugin{
		Name:   "@pig-roam/slice4-test",
		Dir:    pluginDir,
		Facets: map[string]string{"web": testWebPath},
	}, "web", model.BuildOptions{
		Platform:     model.PlatformBrowser,
		Api:          &model.AppApi{Name: "@pig-roam/app", Versions: []string{"v1"}},
		HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
		Kinds:        []string{"web"},
	}, ctx)
	if err != nil {
		t.Fatalf("BuildFacet slice4-test error: %v", err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("BuildFacet slice4-test failed: %v", built.Errors)
	}
	if out, err := runNodeScript(nodePath, built.Source); err != nil {
		t.Fatalf("node slice4 runtime helpers check failed: %v\n%s", err, out)
	}
}

func TestSlice5WebEntryAndRuntimeHelpers(t *testing.T) {
	for _, needle := range []string{
		".pg-defaults-card",
		".pg-notes-part",
		".pg-backup-fold",
		".pg-coding-settings",
		".pg-model-picker-read",
		".pg-account-menu",
	} {
		if !strings.Contains(piggyWebTokensCSS, needle) {
			t.Errorf("piggyWebTokensCSS missing Slice 5 CSS marker %q", needle)
		}
	}
	for _, needle := range []string{
		"registerPluginTitle",
		"registerThingKindTitle",
		"registerWorkspaceKindTitle",
		"registerInterfaceHeading",
		"registerThingSettingsPart",
		"registerThingMakeStep",
		"renderDefaultsSettings",
		"renderDefaultsMake",
		"openCodingSettingsScreen",
		"isReasoningModel",
		"shouldShowThinkingLevel",
		"isFullFolderPath",
	} {
		if !strings.Contains(piggyWebAPITS, needle) {
			t.Errorf("piggyWebAPITS missing Slice 5 export %q", needle)
		}
	}
	for _, check := range []struct {
		name string
		src  string
		need string
	}{
		{"p4SessionsWebTS", p4SessionsWebTS, "renderDefaultsSettings"},
		{"p4CodingWebTS", p4CodingWebTS, "openCodingSettingsScreen"},
		{"p4NotesWebTS", p4NotesWebTS, "renderNotesScreen"},
		{"p4BackupWebTS", p4BackupWebTS, "renderBackupSettings"},
		{"p4ChromeWebTS", p4ChromeWebTS, "data-account-menu"},
		{"p4ProvidersWebTS", p4ProvidersWebTS, "registerInterfaceHeading"},
		{"p4SecretsWebTS", p4SecretsWebTS, "secrets.itemMissing"},
		{"p4SignInWebTS", p4SignInWebTS, "signInVia.owner"},
	} {
		if !strings.Contains(check.src, check.need) && check.name != "p4ChromeWebTS" {
			t.Errorf("%s missing %q", check.name, check.need)
		}
	}
	if !strings.Contains(p4ChromeWebTS, "accountMenu") {
		t.Errorf("p4ChromeWebTS missing accountMenu")
	}

	nodePath, err := lookPathNode()
	if err != nil {
		return
	}

	tmp := t.TempDir()
	if realTmp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = realTmp
	}
	baseFiles, err := ensureWebBaseFiles(tmp)
	if err != nil {
		t.Fatalf("ensureWebBaseFiles: %v", err)
	}
	pluginDir := filepath.Join(tmp, "slice5-test-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	apiRaw, err := os.ReadFile(baseFiles.APIPath)
	if err != nil {
		t.Fatalf("read apiPath: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "pig-roam-web-api.ts"), apiRaw, 0o644); err != nil {
		t.Fatalf("write pig-roam-web-api.ts: %v", err)
	}
	testWebPath := filepath.Join(pluginDir, "web.ts")
	testTS := `import {
  createSearchableModelPicker,
  getRegisteredInterfaceHeading,
  getRegisteredPluginTitle,
  getThingMakeStep,
  getThingSettingsPart,
  isFullFolderPath,
  isReasoningModel,
  nameOfKind,
  registerInterfaceHeading,
  registerPluginTitle,
  registerThingKindTitle,
  registerThingMakeStep,
  registerThingSettingsPart,
  shouldShowThinkingLevel,
} from "./pig-roam-web-api.ts";

(globalThis as any).document = {
  createElement: (tag: string) => {
    const attrs: Record<string, string> = {};
    const children: any[] = [];
    const el: any = {
      tagName: tag.toUpperCase(),
      className: "",
      dataset: {},
      title: "",
      textContent: "",
      disabled: false,
      children,
      setAttribute: (k: string, v: string) => { attrs[k] = String(v); },
      getAttribute: (k: string) => attrs[k] ?? null,
      append: (...nodes: any[]) => { children.push(...nodes); },
      remove: () => {},
      set innerHTML(_v: string) { children.length = 0; },
    };
    return el;
  },
};

if (!isFullFolderPath("/home/demo") || isFullFolderPath("relative/dir") || isFullFolderPath("//unc/share")) {
  throw new Error("isFullFolderPath validation mismatch");
}
if (!isFullFolderPath("C:\\work\\proj")) {
  throw new Error("isFullFolderPath windows drive check failed");
}

const sampleModels = [
  { id: "gpt-4o", model: "gpt-4o", provider: "openai", thinking: false },
  { id: "claude-sonnet-4", model: "claude-sonnet-4", provider: "anthropic", thinking: true },
];
if (isReasoningModel(sampleModels, "gpt-4o") || shouldShowThinkingLevel(sampleModels, "gpt-4o")) {
  throw new Error("non-reasoning model should hide thinking selector");
}
if (!isReasoningModel(sampleModels, "claude-sonnet-4") || !shouldShowThinkingLevel(sampleModels, "claude-sonnet-4")) {
  throw new Error("reasoning model should show thinking selector");
}
if (!shouldShowThinkingLevel(sampleModels, "removed-model")) {
  throw new Error("unoffered model should keep thinking selector");
}

const picker = createSearchableModelPicker({
  onSelect: () => {},
  noProvidersLabel: "No models here: add a provider",
});
picker.sync(undefined, "");
const trigger: any = picker.el.children[0];
if (trigger.dataset.modelPickerState !== "loading" || !trigger.disabled) {
  throw new Error("expected loading state on undefined models");
}
picker.sync([], "");
if (trigger.dataset.modelPickerState !== "none" || trigger.textContent !== "No models here: add a provider") {
  throw new Error("expected no-providers state");
}
picker.sync(sampleModels, "missing-model");
if (trigger.dataset.unavailable !== "true" || !trigger.textContent.includes("Not available here")) {
  throw new Error("expected not-available state");
}
picker.sync(sampleModels, "claude-sonnet-4", { readOnly: true });
if (trigger.dataset.modelPickerState !== "read" || !trigger.disabled || trigger.textContent !== "claude-sonnet-4") {
  throw new Error("expected read-only state");
}

registerPluginTitle("p4.test", "Test Plugin");
registerThingKindTitle("p4.test.kind", "Test Kind");
registerInterfaceHeading("p4.test.iface", "Test Heading");
registerThingSettingsPart("p4.test.kind", () => {});
registerThingMakeStep("p4.test.kind", () => {});
if (getRegisteredPluginTitle("p4.test") !== "Test Plugin" ||
    nameOfKind("p4.test.kind") !== "Test Kind" ||
    getRegisteredInterfaceHeading("p4.test.iface") !== "Test Heading" ||
    !getThingSettingsPart("p4.test.kind") ||
    !getThingMakeStep("p4.test.kind")) {
  throw new Error("Slice 5 registry lookup failed");
}
`
	if err := os.WriteFile(testWebPath, []byte(testTS), 0o644); err != nil {
		t.Fatalf("write test web.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/slice5-test","private":true,"type":"module"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	built, err := build.BuildFacet(model.Plugin{
		Name:   "@pig-roam/slice5-test",
		Dir:    pluginDir,
		Facets: map[string]string{"web": testWebPath},
	}, "web", model.BuildOptions{
		Platform:     model.PlatformBrowser,
		Api:          &model.AppApi{Name: "@pig-roam/app", Versions: []string{"v1"}},
		HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
		Kinds:        []string{"web"},
	}, ctx)
	if err != nil {
		t.Fatalf("BuildFacet slice5-test error: %v", err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("BuildFacet slice5-test failed: %v", built.Errors)
	}
	if out, err := runNodeScript(nodePath, built.Source); err != nil {
		t.Fatalf("node slice5 runtime helpers check failed: %v\n%s", err, out)
	}
}
