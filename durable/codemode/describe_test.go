// Ports packages/durable/test/codemode-describe.test.ts.

package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	cm "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"github.com/Pi-in-Go/PiG/durable/storage"
)

func describeTool(name, description string, edit ...func(*durable.ToolRegistration)) *durable.ToolRegistration {
	var parameters map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{"path":{"type":"string","description":"File path"}},"required":["path"]}`), &parameters); err != nil {
		panic(err)
	}
	registration := &durable.ToolRegistration{Execute: func(context.Context, any, durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
		return durable.ToolExecutionResult{}, nil
	}}
	registration.Name, registration.Description, registration.Parameters = name, description, parameters
	for _, apply := range edit {
		apply(registration)
	}
	return registration
}

var github = durable.ToolNamespace{Name: "mcp__github", Description: "GitHub MCP server", Instructions: "Pass repositories as owner/name."}

// describeExtension is Pi's `extension(name, tools, namespace)` of codemode-describe.test.ts: an extension bringing tools, in
// namespace when given.
func describeExtension(name string, tools []*durable.ToolRegistration, namespace ...durable.ToolNamespace) *durable.Extension {
	extension := &durable.Extension{Name: name, Tools: tools}
	if len(namespace) > 0 {
		extension.Namespace = &namespace[0]
	}
	return extension
}

func mustSection(t *testing.T, tools []*durable.ToolRegistration, extensions []*durable.Extension, budget int, offered ...*durable.ToolRegistration) *string {
	t.Helper()
	section, err := Section(tools, extensions, budget, offered...)
	if err != nil {
		t.Fatal(err)
	}
	return section
}

// Ports packages/durable/test/codemode-describe.test.ts "keeps the tool description the same for every conversation" (Pi fac8a1e85).
func TestDescribeKeepsTheToolDescriptionTheSameForEveryConversation(t *testing.T) {
	text := Description(false)
	for _, want := range []string{"`await tools.<name>(args)`", "`return await api(...)`"} {
		if !strings.Contains(text, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	if strings.Contains(text, "searchTools") {
		t.Errorf("description should not mention searchTools:\n%s", text)
	}
	if strings.Contains(text, "`models`") || !strings.Contains(Description(true), "`models`") {
		t.Error("only the description with models mentions `models`")
	}
}

// Ports packages/durable/test/codemode-describe.test.ts (Pi 5e24c6b1f) "puts a tool in its extension's namespace; the first
// extension naming a tool wins"
func TestDescribePutsAToolInItsExtensionsNamespaceTheFirstExtensionNamingAToolWins(t *testing.T) {
	issues, shared := describeTool("list_issues", "List issues."), describeTool("read", "Read a file.")
	namespaces := NamespacesOf([]*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{shared}), describeExtension("github", []*durable.ToolRegistration{issues, shared}, github)})
	if got := namespaces["list_issues"]; got == nil || *got != github {
		t.Errorf("list_issues is in %+v, want %+v", got, github)
	}
	// `read` came first from an extension without a namespace: ungrouped.
	if _, has := namespaces["read"]; has {
		t.Errorf("read is in %+v, want ungrouped", namespaces["read"])
	}
	reversed := NamespacesOf([]*durable.Extension{describeExtension("github", []*durable.ToolRegistration{issues, shared}, github), describeExtension("coding", []*durable.ToolRegistration{shared})})
	if got := reversed["read"]; got == nil || *got != github {
		t.Errorf("read in the reversed order is in %+v, want %+v", got, github)
	}
}

// Ports packages/durable/test/codemode-describe.test.ts "puts a tool in its own namespace over its extension's, and lists the tools' namespaces too" (Pi e69eb3ce0).
func TestDescribePutsAToolInItsOwnNamespaceOverItsExtensionsAndListsTheToolsNamespacesToo(t *testing.T) {
	slack := durable.ToolNamespace{Name: "mcp__slack", Description: "Slack MCP server"}
	issues := describeTool("list_issues", "List issues.", func(tool *durable.ToolRegistration) { tool.Namespace = &github })
	channels := describeTool("list_channels", "List channels.", func(tool *durable.ToolRegistration) { tool.Namespace = &slack })
	other := describeTool("other", "Another tool.")
	extensions := []*durable.Extension{describeExtension("mcp", []*durable.ToolRegistration{issues, channels, other}, durable.ToolNamespace{Name: "mcp", Description: "MCP"})}
	namespaces := NamespacesOf(extensions)
	if got := namespaces["list_issues"]; got == nil || *got != github {
		t.Errorf("list_issues is in %+v, want %+v", got, github)
	}
	if got := namespaces["list_channels"]; got == nil || *got != slack {
		t.Errorf("list_channels is in %+v, want %+v", got, slack)
	}
	if got := namespaces["other"]; got == nil || got.Name != "mcp" {
		t.Errorf("other is in %+v, want mcp", got)
	}
	section := *mustSection(t, []*durable.ToolRegistration{issues, channels, other}, extensions, 0)
	for _, want := range []string{"- mcp__github: GitHub MCP server", "- mcp__slack: Slack MCP server"} {
		if !strings.Contains(section, want) {
			t.Errorf("section lacks %q:\n%s", want, section)
		}
	}
}

// Ports packages/durable/test/codemode-describe.test.ts "lists each namespace in one line, then the names of the other tools" (Pi fac8a1e85).
func TestDescribeListsEachNamespaceInOneLineThenTheNamesOfTheOtherTools(t *testing.T) {
	read, issues := describeTool("read", "Read a file."), describeTool("list_issues", "List issues.")
	section := *mustSection(t, []*durable.ToolRegistration{read, issues}, []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read}), describeExtension("github", []*durable.ToolRegistration{issues}, github)}, 0)
	want := "Tools scripts can call: read\nNamespaces of tools scripts can call; a namespace is not a tool, api(\"<namespace>\") shows its tools:\n- mcp__github: GitHub MCP server"
	if section != want {
		t.Errorf("section =\n%s\nwant:\n%s", section, want)
	}
}

// Ports codemode-describe.test.ts "with a budget, lists ungrouped tools first, then each namespace's line, then its declarations" (Pi fac8a1e85).
func TestDescribeWithABudgetListsUngroupedToolsFirstThenEachNamespacesLineThenItsDeclarations(t *testing.T) {
	read, issues := describeTool("read", "Read a file."), describeTool("list_issues", "List issues.")
	section := *mustSection(t, []*durable.ToolRegistration{read, issues}, []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read}), describeExtension("github", []*durable.ToolRegistration{issues}, github)}, 3000)
	for _, want := range []string{"### `read`\nRead a file.", "read(args: {", "- mcp__github: GitHub MCP server", "Promise<string>"} {
		if !strings.Contains(section, want) {
			t.Errorf("section lacks %q:\n%s", want, section)
		}
	}
	// Instructions only through api() and describeNamespace().
	if strings.Contains(section, "owner/name") {
		t.Errorf("section has the instructions:\n%s", section)
	}
	if strings.Contains(section, "Tools scripts can call:") {
		t.Errorf("section has ungrouped name list when all fit:\n%s", section)
	}
	readAt, heading, listed := strings.Index(section, "### `read`"), strings.Index(section, "- mcp__github"), strings.Index(section, "### `list_issues`")
	if readAt < 0 || readAt >= heading || heading >= listed {
		t.Errorf("order read %d, heading %d, listed %d", readAt, heading, listed)
	}
}

// Ports codemode-describe.test.ts "starts with what offered tools resolve to in scripts, saying nothing of those that resolve to text" (Pi 3b308631d).
func TestDescribeStartsWithWhatOfferedToolsResolveToInScripts(t *testing.T) {
	read := describeTool("read", "Read a file.")
	bash := describeTool("bash", "Run a command.", func(tool *durable.ToolRegistration) {
		tool.StructuredOutputSchema = map[string]any{
			"type": "object",
			"properties": map[string]any{
				"output":   map[string]any{"type": "string"},
				"exitCode": map[string]any{"type": "number"},
			},
			"required": []string{"output", "exitCode"},
		}
	})
	extensions := []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read, bash})}
	got := mustSection(t, nil, extensions, 0, read, bash)
	want := "In scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ exitCode, output }`."
	// StructuredOutputSchema is a Go map (sorted keys on marshal), so check both key orders or exact sorted order.
	if got == nil || (*got != want && *got != "In scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ output, exitCode }`.") {
		t.Errorf("section = %v, want %q", got, want)
	}
	if got := mustSection(t, nil, extensions, 0, read); got != nil {
		t.Errorf("text-only offered = %q, want nil", *got)
	}
}

// Ports codemode-describe.test.ts "lists a namespace without tools, and nothing without tools and namespaces"
func TestDescribeListsANamespaceWithoutToolsAndNothingWithoutToolsAndNamespaces(t *testing.T) {
	section := *mustSection(t, nil, []*durable.Extension{describeExtension("github", nil, github)}, 0)
	if !strings.Contains(section, "- mcp__github: GitHub MCP server") {
		t.Errorf("section:\n%s", section)
	}
	if got := mustSection(t, nil, []*durable.Extension{describeExtension("coding", nil)}, 3000); got != nil {
		t.Errorf("without tools and namespaces: %q, want none", *got)
	}
}

// Ports codemode-describe.test.ts "keeps the section identical before and after a namespace's (deferred) tools appear"
func TestDescribeKeepsTheSectionIdenticalBeforeAndAfterANamespacesDeferredToolsAppear(t *testing.T) {
	read := describeTool("read", "Read a file.")
	before := mustSection(t, []*durable.ToolRegistration{read}, []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read}), describeExtension("github", nil, github)}, 0)
	// The server connected: its tools are installed, deferred, and callable by scripts.
	issues := describeTool("list_issues", "List issues.", func(tool *durable.ToolRegistration) { tool.Deferred = true })
	extensions := []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read}), describeExtension("github", []*durable.ToolRegistration{issues}, github)}
	// The section's caller passes the non-deferred callable tools (deferred ones are found with api()).
	after := mustSection(t, []*durable.ToolRegistration{read}, extensions, 0)
	if before == nil || after == nil || *before != *after {
		t.Errorf("before:\n%v\nafter:\n%v", before, after)
	}
}

// Ports codemode-describe.test.ts "lists what fits the budget, every namespace before any is complete, with no counts in headings"
func TestDescribeListsWhatFitsTheBudgetEveryNamespaceBeforeAnyIsCompleteWithNoCountsInHeadings(t *testing.T) {
	var many []*durable.ToolRegistration
	for i := range 30 {
		many = append(many, describeTool(fmt.Sprintf("tool%d", i), strings.Repeat("x", 200)))
	}
	read := describeTool("read", "Read a file.")
	extensions := []*durable.Extension{describeExtension("coding", []*durable.ToolRegistration{read}), describeExtension("github", many, github)}
	section := *mustSection(t, append([]*durable.ToolRegistration{read}, many...), extensions, 400)
	for _, want := range []string{"### `read`", "- mcp__github: GitHub MCP server"} {
		if !strings.Contains(section, want) {
			t.Errorf("section lacks %q:\n%s", want, section)
		}
	}
	if strings.Contains(section, "tool29") || strings.Contains(section, "not listed)") {
		t.Errorf("section:\n%s", section)
	}
}

// Ports packages/durable/test/codemode-describe.test.ts "renders the section from the conversation's extensions and callable tools into the system prompt" (Pi fac8a1e85 + 3b308631d).
func TestDescribeRendersTheSectionFromTheConversationsExtensionsAndCallableToolsIntoTheSystemPrompt(t *testing.T) {
	setup := chatSetup()
	sandbox, err := cm.NewSandbox(cm.SandboxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sandbox.Close() })
	if err := setup.registry.Install(CreateExtension(ToolOptions{Sandbox: sandbox})); err != nil {
		t.Fatal(err)
	}
	bash := describeTool("bash", "Run a command.", func(tool *durable.ToolRegistration) {
		tool.StructuredOutputSchema = map[string]any{
			"type": "object",
			"properties": map[string]any{
				"output":   map[string]any{"type": "string"},
				"exitCode": map[string]any{"type": "number"},
			},
			"required": []string{"output", "exitCode"},
		}
	})
	if err := setup.registry.Install(&durable.Extension{Name: "tools", Tools: []*durable.ToolRegistration{
		harness.DefineTool(*describeTool("read", "Read a file.")),
		harness.DefineTool(*bash),
		harness.DefineTool(*describeTool("grep", "Search files.", func(tool *durable.ToolRegistration) { tool.Callers = []durable.ToolCaller{durable.CallerTools} })),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := setup.registry.Install(&durable.Extension{Name: "mcp:github", Namespace: &github, Tools: []*durable.ToolRegistration{
		harness.DefineTool(*describeTool("list_issues", "List issues.", func(tool *durable.ToolRegistration) { tool.Callers = []durable.ToolCaller{durable.CallerTools} })),
		harness.DefineTool(*describeTool("get_issue", "Get an issue.", func(tool *durable.ToolRegistration) { tool.Deferred = true })),
	}}); err != nil {
		t.Fatal(err)
	}
	setup.faux.SetResponses([]ai.FauxResponseStep{done()})
	opened, root := setup.open(t, storage.NewMemoryStorage())
	mustSubmitDone(t, root)
	var system ai.SystemMessage
	for _, entry := range allEntries(t, root) {
		if entry.Kind == "pi.system" {
			system = entry.Model[0].(ai.SystemMessage)
			break
		}
	}
	var section string
	for _, candidate := range system.Sections {
		if candidate.Name == "codemode" && candidate.Value != nil {
			section = *candidate.Value
		}
	}
	wantSorted := "<codemode>\nIn scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ exitCode, output }`.\nTools scripts can call: grep\nNamespaces of tools scripts can call; a namespace is not a tool, api(\"<namespace>\") shows its tools:\n- mcp__github: GitHub MCP server\n</codemode>"
	wantAuthored := "<codemode>\nIn scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ output, exitCode }`.\nTools scripts can call: grep\nNamespaces of tools scripts can call; a namespace is not a tool, api(\"<namespace>\") shows its tools:\n- mcp__github: GitHub MCP server\n</codemode>"
	if section != wantSorted && section != wantAuthored {
		t.Errorf("section =\n%s\nwant:\n%s", section, wantSorted)
	}
	// The tool declaration carries the script grammar; pi-ai applies it only for models that support it.
	var declared *ai.ToolSchema
	for i := range system.ToolsAdded {
		if system.ToolsAdded[i].Name == "codemode" {
			declared = &system.ToolsAdded[i]
		}
	}
	if declared == nil || declared.ConstrainedSampling == nil || declared.ConstrainedSampling.Type != ai.ConstrainedSamplingGrammar || declared.ConstrainedSampling.Variants["openai_lark"] != cm.CodemodeSourceGrammar {
		t.Errorf("codemode declaration %+v", declared)
	}
	mustClose(t, opened)
}

// describe.ts declarationOf hands renderToolSample tool.parameters as authored, and the declaration's @default tag is
// JSON.stringify of the default: Node renders a decoded schema whose default is {"zeta":1,"alpha":2} as
// `// @default {"zeta":1,"alpha":2}` (pi-codemode 1.2.0 renderToolSample), not with sorted members.
func TestDescribeRendersADefaultWithItsAuthoredMemberOrder(t *testing.T) {
	tool := describeTool("find", "Find.")
	if err := json.Unmarshal([]byte(`{"name":"find","description":"Find.","parameters":{"type":"object","properties":{"where":{"type":"object","default":{"zeta":1,"alpha":2}}}}}`), &tool.ToolSchema); err != nil {
		t.Fatal(err)
	}
	sample, err := sampleOf(tool)
	if err != nil {
		t.Fatal(err)
	}
	if want := `// @default {"zeta":1,"alpha":2}`; !strings.Contains(sample, want) {
		t.Errorf("sample lacks %s:\n%s", want, sample)
	}
}

// Pi fac8a1e85: DEFAULT_CODEMODE_INLINE_BUDGET is 0 (namespaces and names only), and a positive inlineBudget in
// options lists tool declarations as far as it fits.
func TestTheExtensionsSectionListsWhatDefaultInlineBudgetFitsUnlessTheOptionsNameABudget(t *testing.T) {
	var many []*durable.ToolRegistration
	for i := range 60 {
		many = append(many, describeTool(fmt.Sprintf("tool%d", i), strings.Repeat("x", 400)))
	}
	extensions := []*durable.Extension{describeExtension("github", many, github)}
	render := func(options ToolOptions) string {
		t.Helper()
		section, err := CreateExtension(options).Sections[0].Render(t.Context(), durable.PromptInput{Agent: durable.Agent{Callable: many, Extensions: extensions}})
		if err != nil || section == nil {
			t.Fatalf("section %v, error %v", section, err)
		}
		return *section
	}
	byDefault := render(ToolOptions{})
	if want := *mustSection(t, many, extensions, DefaultInlineBudget); byDefault != want {
		t.Errorf("the section without a budget is not the section of DefaultInlineBudget:\n%s\nwant:\n%s", byDefault, want)
	}
	if strings.Contains(byDefault, "### `tool0`") {
		t.Fatalf("DefaultInlineBudget (0) should not inline declarations:\n%s", byDefault)
	}
	budget := 1000
	if withBudget := render(ToolOptions{InlineBudget: &budget}); withBudget == byDefault || withBudget != *mustSection(t, many, extensions, budget) || !strings.Contains(withBudget, "### `tool0`") {
		t.Errorf("the section with budget 1000 should inline declarations:\n%s", withBudget)
	}
}

// Ports packages/durable/src/codemode/describe.ts (discoveryCatalog) and example 21 (Pi 2f824e0f4).
func TestDiscoveryCatalogPrimesSubagents(t *testing.T) {
	primesTool := describeTool("primes_first", "The first `count` prime numbers.")
	internal := describeTool(InternalPrefix+"classify", "Internal.")
	primesExt := describeExtension("primes", []*durable.ToolRegistration{primesTool}, durable.ToolNamespace{Name: "primes", Description: "Prime numbers."})
	catalog, err := DiscoveryCatalog(durable.Agent{
		Callable:   []*durable.ToolRegistration{primesTool, internal},
		Extensions: []*durable.Extension{primesExt},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := cm.Discover(catalog, cm.DiscoveryGlobalAPI, json.RawMessage(`["primes"]`))
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "// primes\n// The first `count` prime numbers.\ntools.primes_first(") {
		t.Errorf("api(primes) = %q", got)
	}
	if strings.Contains(got, InternalPrefix) {
		t.Errorf("catalog leaked internal tool: %q", got)
	}
}
