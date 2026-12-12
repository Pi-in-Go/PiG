// Ports packages/codemode/src/discovery.ts.

package codemode

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/internal/jsstring/localecompare"
	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
)

// DiscoveryTool is a tool in a DiscoveryCatalog: its declaration and the name of its namespace.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryTool).
type DiscoveryTool struct {
	Name         string
	Description  string
	InputSchema  CodemodeJsonSchema
	OutputSchema CodemodeJsonSchema
	Namespace    string
}

// DiscoveryNamespace is a namespace in a DiscoveryCatalog. Aliases are other names scripts may look it up by.
// Pending: its tools may still arrive (an MCP server connecting), so a script may call them before they are listed
// ([ExecuteOptions.PendingNamespaces]); while the catalog has none of them, it is listed as connecting.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryNamespace).
type DiscoveryNamespace struct {
	Name         string
	Description  string
	Instructions string
	Aliases      []string
	Pending      bool
}

// DiscoveryCatalog is what the discovery globals answer from: the tools a script can call and the namespaces they
// belong to.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryCatalog).
type DiscoveryCatalog struct {
	Tools      []DiscoveryTool
	Namespaces []DiscoveryNamespace
}

// DiscoveryGlobal is one of DiscoveryGlobals.
//
// Ports packages/codemode/src/discovery.ts (DiscoveryGlobal).
type DiscoveryGlobal string

const (
	DiscoveryGlobalAPI               DiscoveryGlobal = "api"
	DiscoveryGlobalSearchTools       DiscoveryGlobal = "searchTools"
	DiscoveryGlobalDescribeTool      DiscoveryGlobal = "describeTool"
	DiscoveryGlobalDescribeNamespace DiscoveryGlobal = "describeNamespace"
)

// DiscoveryGlobals are the discovery globals Discover answers, called with spread arguments.
//
// Ports packages/codemode/src/discovery.ts (DISCOVERY_GLOBALS).
var DiscoveryGlobals = []DiscoveryGlobal{
	DiscoveryGlobalAPI,
	DiscoveryGlobalSearchTools,
	DiscoveryGlobalDescribeTool,
	DiscoveryGlobalDescribeNamespace,
}

const (
	defaultSearchLimit    = 8
	charsPerToken         = 4
	namespaceLinesChars   = 4096
	maxNameMatches        = 5
	apiSearchLimit        = 6
	fullSearchHits        = 2
	namespaceBudget       = 6000
	instructionsChars     = 400
	hitDescriptionChars   = 600
	noteChars             = 120
	outlineDepth          = 2
	maxDiscoveryRefExpand = 32
)

// CodemodeDescription is the code mode tool's description, the same for every conversation: the script environment and
// `api()`. Hosts append their extras (the `models` API, a docs path) and list the tools in the `codemode` prompt
// section (CodemodeSection).
//
// Ports packages/codemode/src/discovery.ts (CODEMODE_DESCRIPTION).
const CodemodeDescription = "Run JavaScript in a sandbox: the input is the raw body of an async function (not JSON, no code fence). Tools are `await tools.<name>(args)`: the tools you are offered, and the tools and namespaces in the `codemode` section. Calls resolve to JSON values, or text for tools without an output type, and reject on failure, unless a tool with an output type resolves with a value reporting it (check its fields). Only what you `return` or `text()` comes back, so filter, join and count inside the script.\n" +
	"Before first use, `return await api(...)` shows APIs: a namespace (signatures, or its tool names when it is large), tools by name (with their whole documentation), or `{ query: \"what you want to do\", namespace? }` to search. Ask for everything you need in one call; \"…\" marks text cut short.\n" +
	"Also: `console.log()`, `image(dataUrlOrImageBlock)`, `exit()`, `store(key, value)`/`load(key)` across calls, an optional first line `// @options: {\"max_output_tokens\": 10000, \"timeout_ms\": 60000}`."

// pendingNote is how a pending namespace without listed tools is marked where it is listed: what a script can do about it.
const pendingNote = "connecting: its tools are not listed yet; a call to one by name waits for it"

// isConnecting reports whether a namespace shows as connecting: it is pending and none of its tools are there yet.
func isConnecting(ns DiscoveryNamespace, toolCount int) bool {
	return ns.Pending && toolCount == 0
}

// NamedNamespaces returns the namespaces a discovery call names, for a host to wait for those still pending before it
// answers: a namespace or a namespace's tool by name (`api("blender")`, `api("blender.render")`,
// `describeTool("mcp__blender__render")`), or the namespace of a search within one. A search across namespaces names
// none: it answers from what is there, listing the connecting namespaces it could not search.
//
// Ports packages/codemode/src/discovery.ts (namedNamespaces).
func NamedNamespaces(catalog DiscoveryCatalog, global DiscoveryGlobal, argsJSON json.RawMessage) []DiscoveryNamespace {
	var args []json.RawMessage
	if len(argsJSON) > 0 {
		_ = json.Unmarshal(argsJSON, &args)
	}
	seen := map[string]bool{}
	var named []DiscoveryNamespace
	byName := func(name string) {
		wanted := looseName(name)
		for _, ns := range catalog.Namespaces {
			if seen[ns.Name] {
				continue
			}
			matched := false
			if alias := looseName(ns.Name); wanted == alias || strings.HasPrefix(wanted, alias+"__") {
				matched = true
			} else {
				for _, a := range ns.Aliases {
					if alias := looseName(a); wanted == alias || strings.HasPrefix(wanted, alias+"__") {
						matched = true
						break
					}
				}
			}
			if matched {
				seen[ns.Name] = true
				named = append(named, ns)
			}
		}
	}
	byRawString := func(raw json.RawMessage) {
		var name *string
		if json.Unmarshal(raw, &name) == nil && name != nil {
			byName(*name)
		}
	}
	byRawObjectNamespace := func(raw json.RawMessage) {
		var obj struct {
			Namespace *string `json:"namespace"`
		}
		if json.Unmarshal(raw, &obj) == nil && obj.Namespace != nil {
			byName(*obj.Namespace)
		}
	}
	byAPIArg := func(raw json.RawMessage) {
		var name *string
		if json.Unmarshal(raw, &name) == nil {
			if name != nil {
				byName(*name)
			}
			return
		}
		byRawObjectNamespace(raw)
	}
	switch global {
	case DiscoveryGlobalAPI:
		for _, arg := range args {
			var list []json.RawMessage
			if json.Unmarshal(arg, &list) == nil && list != nil {
				for _, elem := range list {
					byAPIArg(elem)
				}
				continue
			}
			byAPIArg(arg)
		}
	case DiscoveryGlobalSearchTools:
		if len(args) > 1 {
			byRawObjectNamespace(args[1])
		}
	case DiscoveryGlobalDescribeTool, DiscoveryGlobalDescribeNamespace:
		if len(args) > 0 {
			byRawString(args[0])
		}
	}
	return named
}

// Discover answers a call of discovery global `global` with the script's spread arguments `argsJSON` (a JSON array).
// Returns the JSON-encoded result (nil for JavaScript `undefined`) or an error for invalid arguments.
//
// Ports packages/codemode/src/discovery.ts (discover).
func Discover(catalog DiscoveryCatalog, global DiscoveryGlobal, argsJSON json.RawMessage) (json.RawMessage, error) {
	var args []any
	if len(argsJSON) > 0 {
		if decoded, err := decodeJSON(argsJSON); err == nil {
			if list, ok := decoded.([]any); ok {
				args = list
			}
		}
	}
	switch global {
	case DiscoveryGlobalAPI:
		flat := flattenArgs(args)
		return json.Marshal(answerAPI(catalog, flat))
	case DiscoveryGlobalSearchTools:
		res, err := discoverSearchTools(catalog, args)
		if err != nil {
			return nil, err
		}
		if res == nil {
			res = []searchToolResult{}
		}
		return json.Marshal(res) //portlint:allow nilslicenull res is initialized non-nil above
	case DiscoveryGlobalDescribeTool:
		var arg any
		if len(args) > 0 {
			arg = args[0]
		}
		text, ok, err := discoverDescribeTool(catalog, arg)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		return json.Marshal(text)
	case DiscoveryGlobalDescribeNamespace:
		var arg any
		if len(args) > 0 {
			arg = args[0]
		}
		res, ok, err := discoverDescribeNamespace(catalog, arg)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		return json.Marshal(res)
	default:
		return nil, fmt.Errorf("unknown discovery global %q", global)
	}
}

func flattenArgs(args []any) []any {
	var out []any
	for _, arg := range args {
		if list, ok := arg.([]any); ok {
			out = append(out, list...)
		} else {
			out = append(out, arg)
		}
	}
	return out
}

type sectionEntry struct {
	name string
	text string
	cost int
}

// CodemodeSection returns the `codemode` prompt section: the names of the catalog's tools without a namespace, then the
// catalog's namespaces by name, one line each with its description. Declarations follow as far as `budget` (estimated
// tokens) allows, and always for the tools in `inline`. Returns ("", false) when the catalog has neither tools nor
// namespaces.
//
// Ports packages/codemode/src/discovery.ts (codemodeSection).
func CodemodeSection(catalog DiscoveryCatalog, budget int, inline map[string]bool) (string, bool) {
	if len(catalog.Tools) == 0 && len(catalog.Namespaces) == 0 {
		return "", false
	}
	namespaces := slices.Clone(catalog.Namespaces)
	slices.SortStableFunc(namespaces, func(a, b DiscoveryNamespace) int { //perf:ok small namespace list sorted once per prompt section
		return localecompare.Compare(a.Name, b.Name)
	})
	var ungrouped []sectionEntry
	groups := make(map[string][]sectionEntry, len(namespaces))
	for _, ns := range namespaces {
		groups[ns.Name] = nil
	}
	for _, tool := range catalog.Tools {
		id := ToCodemodeIdentifier(tool.Name)
		heading := "### `" + id + "`"
		if id != tool.Name {
			heading = "### `" + id + "` (`" + tool.Name + "`)"
		}
		sample := RenderToolSample(Tool{
			Name:         tool.Name,
			Description:  tool.Description,
			InputSchema:  tool.InputSchema,
			OutputSchema: tool.OutputSchema,
		}, ToolRenderOptions{})
		text := heading + "\n" + jsstring.Trim(sample)
		cost := (jsstring.Length(text) + charsPerToken - 1) / charsPerToken //portlint:allow numbers integer ceiling division matches Math.ceil(len / 4)
		entry := sectionEntry{name: tool.Name, text: text, cost: cost}
		if tool.Namespace != "" {
			if _, exists := groups[tool.Namespace]; exists {
				groups[tool.Namespace] = append(groups[tool.Namespace], entry)
				continue
			}
		}
		ungrouped = append(ungrouped, entry)
	}
	budgeted := make([][]sectionEntry, 0, 1+len(namespaces))
	filterNonInline := func(entries []sectionEntry) []sectionEntry {
		var out []sectionEntry
		for _, e := range entries {
			if !inline[e.name] {
				out = append(out, e)
			}
		}
		return out
	}
	budgeted = append(budgeted, filterNonInline(ungrouped))
	for _, ns := range namespaces {
		budgeted = append(budgeted, filterNonInline(groups[ns.Name]))
	}
	shown := selectDiscoveryDeclarations(budgeted, budget)
	for name, ok := range inline {
		if ok {
			shown[name] = true
		}
	}

	declarations := func(entries []sectionEntry) []string {
		var out []string
		for _, e := range entries {
			if shown[e.name] {
				out = append(out, "\n"+e.text+"\n")
			}
		}
		return out
	}
	lines := declarations(ungrouped)
	var unlisted []string
	for _, e := range ungrouped {
		if !shown[e.name] {
			unlisted = append(unlisted, ToCodemodeIdentifier(e.name))
		}
	}
	if len(unlisted) > 0 {
		lines = append(lines, "Tools scripts can call: "+strings.Join(unlisted, ", "))
	}
	if len(namespaces) > 0 {
		lines = append(lines, `Namespaces of tools scripts can call; a namespace is not a tool, api("<namespace>") shows its tools:`)
	}
	heads := make([]string, len(namespaces))
	namesChars := 0
	for i, ns := range namespaces {
		head := ns.Name
		if isConnecting(ns, len(groups[ns.Name])) {
			head = ns.Name + " (" + pendingNote + ")"
		}
		heads[i] = head
		namesChars += jsstring.Length(head) + 3
	}
	denom := max(len(namespaces), 1)
	perLine := int(math.Floor(float64(namespaceLinesChars-namesChars)/float64(denom))) - 2 //portlint:allow numbers finite bounded positive denom
	for i, ns := range namespaces {
		whole := collapseWhitespace(jsstring.Trim(ns.Description))
		var summary string
		wholeLen := jsstring.Length(whole)
		switch {
		case wholeLen <= perLine:
			summary = whole
		case perLine > 1:
			summary = trimEndSpace(utf16Slice(whole, 0, perLine-1)) + "…"
		default:
			summary = ""
		}
		line := "- " + heads[i]
		if summary != "" {
			line += ": " + summary
		}
		lines = append(lines, line)
		lines = append(lines, declarations(groups[ns.Name])...)
	}
	return strings.Join(lines, "\n"), true
}

// OfferedToolsLine returns what the tools the model is offered resolve to in scripts, in one line, for hosts whose tool
// declarations do not say it: “In scripts, the tools you are offered resolve to text, except: `tools.bash()` to `{ output, exit_code }`.“
// Tools that resolve to their text are left out; tools whose results look the same share one entry. Returns ("", false)
// when every tool resolves to text.
//
// Ports packages/codemode/src/discovery.ts (offeredToolsLine).
func OfferedToolsLine(tools []DiscoveryTool) (string, bool) {
	var shapes []string
	callsByShape := map[string][]string{}
	for _, tool := range tools {
		shape, ok := DescribeToolOutput(tool.Name, tool.OutputSchema)
		if !ok {
			continue
		}
		if _, exists := callsByShape[shape]; !exists {
			shapes = append(shapes, shape)
		}
		callsByShape[shape] = append(callsByShape[shape], "`tools."+ToCodemodeIdentifier(tool.Name)+"()`")
	}
	if len(shapes) == 0 {
		return "", false
	}
	entries := make([]string, len(shapes))
	for i, shape := range shapes {
		entries[i] = strings.Join(callsByShape[shape], ", ") + " to " + shape
	}
	return "In scripts, the tools you are offered resolve to text, except: " + strings.Join(entries, "; ") + ".", true
}

func selectDiscoveryDeclarations(groups [][]sectionEntry, budget int) map[string]bool {
	queues := make([][]sectionEntry, 0, len(groups))
	for _, entries := range groups {
		if len(entries) == 0 {
			continue
		}
		q := slices.Clone(entries)
		slices.SortStableFunc(q, func(a, b sectionEntry) int { //perf:ok small per-namespace tool list sorted once per prompt section
			return a.cost - b.cost
		})
		queues = append(queues, q)
	}
	shown := map[string]bool{}
	remaining := budget
	active := queues
	for len(active) > 0 {
		nextActive := active[:0]
		for _, q := range active {
			next := q[0]
			if next.cost > remaining {
				continue
			}
			remaining -= next.cost
			shown[next.name] = true
			q = q[1:]
			if len(q) > 0 {
				nextActive = append(nextActive, q)
			}
		}
		active = nextActive
	}
	return shown
}

type searchToolResult struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func discoverSearchTools(catalog DiscoveryCatalog, args []any) ([]searchToolResult, error) {
	if len(args) == 0 {
		return nil, errors.New("searchTools() expects a query string")
	}
	query, ok := args[0].(string)
	if !ok {
		return nil, errors.New("searchTools() expects a query string")
	}
	limit := defaultSearchLimit
	var namespace string
	if len(args) > 1 && args[1] != nil {
		if opts, isObj := args[1].(*object); isObj && opts != nil {
			if rawLimit, has := opts.get("limit"); has && rawLimit != nil {
				n, isNum := numberOf(rawLimit)
				if !isNum || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || n <= 0 {
					return nil, errors.New("searchTools() limit must be a positive integer")
				}
				//portlint:allow numbers positive integer decoded from JSON; SearchCatalog slices up to len(tools)
				limit = int(min(n, float64(math.MaxInt32)))
			}
			if rawNS, has := opts.get("namespace"); has && rawNS != nil {
				ns, isStr := rawNS.(string)
				if !isStr {
					return nil, errors.New("searchTools() namespace must be a string")
				}
				namespace = ns
			}
		}
	}
	var within []DiscoveryNamespace
	if namespace != "" {
		within = findNamespaces(catalog, namespace)
	}
	var found []DiscoveryTool
	if namespace != "" {
		found = SearchCatalog(catalog, query, limit, within)
	} else {
		found = SearchCatalog(catalog, query, limit, nil)
	}
	out := make([]searchToolResult, len(found))
	for i, tool := range found {
		out[i] = searchToolResult{
			Name: ToCodemodeIdentifier(tool.Name),
			Description: RenderToolSample(Tool{
				Name:         tool.Name,
				Description:  tool.Description,
				InputSchema:  tool.InputSchema,
				OutputSchema: tool.OutputSchema,
			}, ToolRenderOptions{}),
		}
	}
	return out, nil
}

func discoverDescribeTool(catalog DiscoveryCatalog, arg any) (string, bool, error) {
	name, ok := arg.(string)
	if !ok {
		return "", false, errors.New("describeTool() expects a tool name")
	}
	for _, tool := range catalog.Tools {
		if tool.Name == name || ToCodemodeIdentifier(tool.Name) == name {
			return RenderToolSample(Tool{
				Name:         tool.Name,
				Description:  tool.Description,
				InputSchema:  tool.InputSchema,
				OutputSchema: tool.OutputSchema,
			}, ToolRenderOptions{}), true, nil
		}
	}
	return "", false, nil
}

type describedNamespace struct {
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
	Tools        []string `json:"tools"`
}

func discoverDescribeNamespace(catalog DiscoveryCatalog, arg any) (describedNamespace, bool, error) {
	name, ok := arg.(string)
	if !ok {
		return describedNamespace{}, false, errors.New("describeNamespace() expects a namespace name")
	}
	id := ToCodemodeIdentifier(name)
	for _, candidate := range catalog.Namespaces {
		if matchesDescribeNamespace(candidate, name, id) {
			nsTools := toolsOfNamespace(catalog, candidate.Name)
			ids := make([]string, len(nsTools))
			for i, t := range nsTools {
				ids[i] = ToCodemodeIdentifier(t.Name)
			}
			return describedNamespace{
				Name:         candidate.Name,
				Description:  candidate.Description,
				Instructions: candidate.Instructions,
				Tools:        ids,
			}, true, nil
		}
	}
	return describedNamespace{}, false, nil
}

func matchesDescribeNamespace(ns DiscoveryNamespace, name, id string) bool {
	if ns.Name == name || ToCodemodeIdentifier(ns.Name) == id {
		return true
	}
	for _, alias := range ns.Aliases {
		if alias == name || ToCodemodeIdentifier(alias) == id {
			return true
		}
	}
	return false
}

// SearchCatalog returns the `limit` best matches for `query` among the catalog's tools, best first (BM25 over names,
// descriptions, parameters and namespace text), among the tools of `within` when non-nil. Within one namespace its text
// is left out: every candidate shares it, so its words would match every tool instead of telling them apart.
//
// Ports packages/codemode/src/discovery.ts (searchCatalog).
func SearchCatalog(catalog DiscoveryCatalog, query string, limit int, within []DiscoveryNamespace) []DiscoveryTool {
	namespaces := make(map[string]DiscoveryNamespace, len(catalog.Namespaces))
	for _, ns := range catalog.Namespaces {
		namespaces[ns.Name] = ns
	}
	var pool []DiscoveryTool
	if within == nil {
		pool = catalog.Tools
	} else {
		for _, tool := range catalog.Tools {
			for _, ns := range within {
				if ns.Name == tool.Namespace {
					pool = append(pool, tool)
					break
				}
			}
		}
	}
	documents := make([]SearchDocument, len(pool))
	for i, tool := range pool {
		doc := SearchDocument{
			Name: tool.Name,
			Text: ToolSearchText(tool.Description, tool.InputSchema),
		}
		if within == nil && tool.Namespace != "" {
			if ns, ok := namespaces[tool.Namespace]; ok {
				doc.NamespaceText = strings.Join([]string{ns.Name, ns.Description, ns.Instructions}, " ")
			}
		}
		documents[i] = doc
	}
	ranked := RankDocuments(query, documents, limit)
	out := make([]DiscoveryTool, 0, len(ranked))
	for _, name := range ranked {
		for _, tool := range pool {
			if tool.Name == name {
				out = append(out, tool)
				break
			}
		}
	}
	return out
}

func toolsOfNamespace(catalog DiscoveryCatalog, namespaceName string) []DiscoveryTool {
	var out []DiscoveryTool
	for _, tool := range catalog.Tools {
		if tool.Namespace == namespaceName {
			out = append(out, tool)
		}
	}
	return out
}

var dotSlashRe = lazyregexp.New(`[./]`)

// looseName is a name as models write it: lowercase, `.` and `/` as `__`, other characters invalid in identifiers as
// `_`, without a leading `mcp__`.
func looseName(name string) string {
	replaced := dotSlashRe.ReplaceAllString(jsstring.Trim(name), "__")
	lowered := jsstring.ToLower(ToCodemodeIdentifier(replaced))
	return strings.TrimPrefix(lowered, "mcp__")
}

func findNamespaces(catalog DiscoveryCatalog, name string) []DiscoveryNamespace {
	wanted := looseName(name)
	out := []DiscoveryNamespace{}
	for _, ns := range catalog.Namespaces {
		if looseName(ns.Name) == wanted {
			out = append(out, ns)
			continue
		}
		for _, alias := range ns.Aliases {
			if looseName(alias) == wanted {
				out = append(out, ns)
				break
			}
		}
	}
	return out
}

func findTools(catalog DiscoveryCatalog, name string) []DiscoveryTool {
	wanted := looseName(name)
	var named []DiscoveryTool
	for _, tool := range catalog.Tools {
		if looseName(tool.Name) == wanted {
			named = append(named, tool)
		}
	}
	if len(named) > 0 {
		return named
	}
	var prefixed []DiscoveryTool
	for _, tool := range catalog.Tools {
		if tool.Namespace != "" && wanted == looseName(tool.Namespace)+"__"+looseName(tool.Name) {
			prefixed = append(prefixed, tool)
		}
	}
	if len(prefixed) > 0 {
		return prefixed
	}
	var suffix []DiscoveryTool
	for _, tool := range catalog.Tools {
		if strings.HasSuffix(looseName(tool.Name), "__"+wanted) {
			suffix = append(suffix, tool)
			if len(suffix) == maxNameMatches {
				break
			}
		}
	}
	return suffix
}

type apiDetail int

const (
	detailSummary apiDetail = iota
	detailHit
	detailFull
)

func answerAPI(catalog DiscoveryCatalog, args []any) string {
	answer := newAPIAnswer(catalog)
	for _, arg := range args {
		if obj, isObj := arg.(*object); isObj && obj != nil {
			query := ""
			if q, ok := obj.vals["query"].(string); ok {
				query = jsstring.Trim(q)
			}
			var ns *string
			if s, ok := obj.vals["namespace"].(string); ok {
				ns = &s
			}
			limit := apiSearchLimit
			if rawLimit, has := obj.get("limit"); has {
				if n, isNum := numberOf(rawLimit); isNum && n > 0 {
					//portlint:allow numbers positive number from JSON; ceil bounded to MaxInt32
					limit = int(min(math.Ceil(n), float64(math.MaxInt32)))
				}
			}
			switch {
			case query != "":
				answer.search(query, ns, limit)
			case ns != nil:
				answer.namespace(*ns)
			default:
				answer.line("// api() takes tool and namespace names, { query, namespace?, limit? } and { namespace }")
			}
			continue
		}
		name := stringifyJSArg(arg)
		namespaces := findNamespaces(catalog, name)
		if len(namespaces) > 0 {
			for _, ns := range namespaces {
				answer.namespaceView(ns)
			}
			continue
		}
		tools := findTools(catalog, name)
		if len(tools) > 0 {
			answer.tools(tools)
		} else {
			answer.line(`// no namespace or tool named "` + name + `"; searching instead`)
			answer.search(name, nil, apiSearchLimit)
		}
	}
	return answer.text()
}

func stringifyJSArg(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

type apiAnswer struct {
	catalog DiscoveryCatalog
	blocks  []string
	headers map[string]bool
	types   *apiTypeWriter
}

func newAPIAnswer(catalog DiscoveryCatalog) *apiAnswer {
	return &apiAnswer{
		catalog: catalog,
		headers: map[string]bool{},
		types:   newAPITypeWriter(),
	}
}

func (a *apiAnswer) line(text string) {
	a.blocks = append(a.blocks, text)
}

func (a *apiAnswer) namespace(name string) {
	namespaces := findNamespaces(a.catalog, name)
	if len(namespaces) == 0 {
		a.line(`// no namespace named "` + name + `"`)
	}
	for _, ns := range namespaces {
		a.namespaceView(ns)
	}
}

func (a *apiAnswer) namespaceView(ns DiscoveryNamespace) {
	if a.fitting(ns, detailFull) || a.fitting(ns, detailSummary) {
		return
	}
	tools := toolsOfNamespace(a.catalog, ns.Name)
	header := a.header(ns.Name)
	prefix := ns.Name + "__"
	names := make([]string, len(tools))
	allPrefixed := true
	for i, tool := range tools {
		if strings.HasPrefix(tool.Name, prefix) {
			names[i] = tool.Name[len(prefix):]
		} else {
			names[i] = tool.Name
			allPrefixed = false
		}
	}
	called := ""
	if allPrefixed {
		called = ", called as tools." + ToCodemodeIdentifier(prefix) + "<name>(args)"
	}
	var examples []string
	for i := 0; i < len(names) && i < 2; i++ {
		examples = append(examples, jsStringify(names[i]))
	}
	var parts []string
	if header != "" {
		parts = append(parts, header)
	}
	parts = append(parts,
		fmt.Sprintf("// %d tools%s. Signatures, several names at once: api(%s); search: api({ query: \"what you want to do\", namespace: %q }).",
			len(tools), called, strings.Join(examples, ", "), ns.Name),
		strings.Join(names, ", "),
	)
	a.blocks = append(a.blocks, strings.Join(parts, "\n"))
}

func (a *apiAnswer) fitting(ns DiscoveryNamespace, detail apiDetail) bool {
	types := a.types.fork()
	shown := a.headers[ns.Name]
	tools := toolsOfNamespace(a.catalog, ns.Name)
	parts := make([]string, 0, len(tools)+1)
	if h := a.header(ns.Name); h != "" {
		parts = append(parts, h)
	}
	for _, tool := range tools {
		parts = append(parts, renderAPISignature(tool, detail, types))
	}
	text := strings.Join(parts, "\n")
	if jsstring.Length(text) > namespaceBudget {
		if !shown {
			delete(a.headers, ns.Name)
		}
		return false
	}
	a.types.adopt(types)
	a.blocks = append(a.blocks, text)
	return true
}

func (a *apiAnswer) tools(tools []DiscoveryTool) {
	rendered := make([]string, len(tools))
	for i, tool := range tools {
		var parts []string
		if h := a.header(tool.Namespace); h != "" {
			parts = append(parts, h)
		}
		parts = append(parts, renderAPISignature(tool, detailFull, a.types))
		rendered[i] = strings.Join(parts, "\n")
	}
	a.blocks = append(a.blocks, strings.Join(rendered, "\n"))
}

func (a *apiAnswer) search(query string, namespace *string, limit int) {
	var within []DiscoveryNamespace
	if namespace != nil {
		within = findNamespaces(a.catalog, *namespace)
	}
	if len(within) > 0 {
		probe := newAPIAnswer(a.catalog)
		allFit := true
		for _, candidate := range within {
			if !probe.fitting(candidate, detailFull) {
				allFit = false
				break
			}
		}
		if allFit {
			for _, candidate := range within {
				a.fitting(candidate, detailFull)
			}
			return
		}
	}
	where := ""
	if namespace != nil {
		where = " in " + *namespace
	}
	var found []DiscoveryTool
	if (within == nil || len(within) > 0) && query != "" {
		found = SearchCatalog(a.catalog, query, limit, within)
	}
	if len(found) == 0 {
		if within != nil && len(within) == 0 {
			a.line(`// no namespace named "` + *namespace + `"`)
		} else {
			a.line(`// nothing matches "` + query + `"` + where)
			a.unsearched(within)
		}
		return
	}
	lines := []string{`// best matches for "` + query + `"` + where}
	for i, tool := range found {
		if i < fullSearchHits {
			if h := a.header(tool.Namespace); h != "" {
				lines = append(lines, h)
			}
			lines = append(lines, renderAPISignature(tool, detailHit, a.types))
		} else {
			lines = append(lines, renderBrief(tool))
		}
	}
	if len(found) > fullSearchHits {
		lines = append(lines, `// full signatures: api("<name>")`)
	}
	a.blocks = append(a.blocks, strings.Join(lines, "\n"))
	a.unsearched(within)
}

// unsearched notes the connecting namespaces a search could not search, among within or all.
func (a *apiAnswer) unsearched(within []DiscoveryNamespace) {
	candidates := within
	if candidates == nil {
		candidates = a.catalog.Namespaces
	}
	var names []string
	for _, ns := range candidates {
		if isConnecting(ns, len(toolsOfNamespace(a.catalog, ns.Name))) {
			names = append(names, ns.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	a.line("// not searched, still connecting: " + strings.Join(names, ", ") + "; look again in a later script, or call a tool by name")
}

func (a *apiAnswer) header(name string) string {
	if name == "" || a.headers[name] {
		return ""
	}
	a.headers[name] = true
	var found *DiscoveryNamespace
	for i := range a.catalog.Namespaces {
		if a.catalog.Namespaces[i].Name == name {
			found = &a.catalog.Namespaces[i]
			break
		}
	}
	title := "// " + name
	if found != nil && isConnecting(*found, len(toolsOfNamespace(a.catalog, found.Name))) {
		title = "// " + name + " (" + pendingNote + ")"
	}
	var instructions string
	if found != nil {
		instructions = found.Instructions
	}
	text := jsstring.Trim(collapseWhitespace(instructions))
	if text == "" {
		return title
	}
	if jsstring.Length(text) > instructionsChars {
		return fmt.Sprintf("%s (instructions: describeNamespace(%q))", title, name)
	}
	return title + "\n// " + escapeComment(text)
}

func (a *apiAnswer) text() string {
	decls := a.types.declarations()
	all := make([]string, 0, len(decls)+len(a.blocks))
	all = append(all, decls...)
	all = append(all, a.blocks...)
	return strings.Join(all, "\n\n")
}

func renderAPISignature(tool DiscoveryTool, detail apiDetail, types *apiTypeWriter) string {
	description := jsstring.Trim(tool.Description)
	first := firstSentence(description)
	whole := detail == detailFull || (detail == detailHit && jsstring.Length(description) <= hitDescriptionChars)
	var rawLines []string
	if whole {
		rawLines = splitLines(description)
	} else {
		line := first
		if len(first) < len(description) {
			line = first + " …"
		}
		rawLines = []string{line}
	}
	typeDetail := "summary"
	if detail == detailFull {
		typeDetail = "full"
	}
	input := "unknown"
	if schema, ok := schemaOf(tool.InputSchema); ok {
		input = types.render(schema, typeDetail, "input")
	}
	output := "unknown"
	if schema, ok := schemaOf(tool.OutputSchema); ok {
		output = types.render(schema, typeDetail, "output")
	}
	var out []string
	for _, line := range rawLines {
		if jsstring.Trim(line) != "" {
			out = append(out, "// "+escapeComment(line))
		}
	}
	out = append(out, "tools."+ToCodemodeIdentifier(tool.Name)+"(args: "+input+"): Promise<"+output+">;")
	return strings.Join(out, "\n")
}

func renderBrief(tool DiscoveryTool) string {
	var params []string
	if decoded, ok := schemaOf(tool.InputSchema); ok {
		if schema, isObj := decoded.(*object); isObj && schema != nil {
			required := map[string]bool{}
			if list, ok := schema.vals["required"].([]any); ok {
				for _, r := range list {
					if s, ok := r.(string); ok {
						required[s] = true
					}
				}
			}
			if props, ok := schema.vals["properties"].(*object); ok && props != nil {
				for _, name := range props.keys {
					if required[name] {
						params = append(params, name)
					} else {
						params = append(params, name+"?")
					}
				}
			}
		}
	}
	return ToCodemodeIdentifier(tool.Name) + "(" + strings.Join(params, ", ") + ") — " + firstSentence(jsstring.Trim(tool.Description))
}

// firstSentence matches `/^(?:[^.\n]|\.(?=\S))*\.?/` and trims: up to the first period followed by whitespace/EOF,
// or the first line. "e.g." does not end it.
func firstSentence(text string) string {
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			return jsstring.Trim(text[:i])
		}
		if text[i] == '.' {
			if i+1 == len(text) || isWhitespaceByte(text[i+1]) {
				return jsstring.Trim(text[:i+1])
			}
		}
	}
	return jsstring.Trim(text)
}

func isWhitespaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func escapeComment(text string) string {
	return strings.ReplaceAll(text, "*/", `*\/`)
}

type namedTypeEntry struct {
	name   string
	schema string
	notes  string
	text   string
}

type apiTypeWriter struct {
	named map[string]namedTypeEntry
	order []string
}

func newAPITypeWriter() *apiTypeWriter {
	return &apiTypeWriter{named: map[string]namedTypeEntry{}}
}

func (w *apiTypeWriter) fork() *apiTypeWriter {
	copyNamed := make(map[string]namedTypeEntry, len(w.named))
	maps.Copy(copyNamed, w.named)
	return &apiTypeWriter{
		named: copyNamed,
		order: slices.Clone(w.order),
	}
}

func (w *apiTypeWriter) adopt(other *apiTypeWriter) {
	w.named = other.named
	w.order = other.order
}

func (w *apiTypeWriter) declarations() []string {
	out := make([]string, len(w.order))
	for i, name := range w.order {
		out[i] = "type " + name + " = " + w.named[name].text + ";"
	}
	return out
}

type apiRenderContext struct {
	root       any
	resolving  map[string]bool
	expansions int
	notes      string // "whole" | "short" | "none"
	depthLimit int    // < 0 means unlimited
}

func (w *apiTypeWriter) render(schema any, detail, role string) string {
	notes := "none"
	if role == "input" {
		if detail == "full" {
			notes = "whole"
		} else {
			notes = "short"
		}
	} else if detail == "full" {
		notes = "whole"
	}
	depthLimit := -1
	if role == "output" && detail == "summary" {
		depthLimit = outlineDepth
	}
	ctx := &apiRenderContext{
		root:       schema,
		resolving:  map[string]bool{},
		notes:      notes,
		depthLimit: depthLimit,
	}
	return w.renderType(schema, 0, ctx)
}

func (w *apiTypeWriter) renderType(schema any, depth int, ctx *apiRenderContext) string {
	if schema == nil || schema == true {
		return "unknown"
	}
	if schema == false {
		return "never"
	}
	obj, ok := schema.(*object)
	if !ok || obj == nil {
		return "unknown"
	}
	if ref, ok := obj.vals["$ref"].(string); ok {
		return w.renderRef(ref, depth, ctx)
	}
	if c, hasConst := obj.get("const"); hasConst {
		return jsStringify(c)
	}
	if enumList, ok := obj.vals["enum"].([]any); ok {
		parts := make([]string, len(enumList))
		for i, v := range enumList {
			parts[i] = jsStringify(v)
		}
		return joinUnion(parts)
	}
	var variants []any
	if list, ok := obj.vals["anyOf"].([]any); ok {
		variants = list
	} else if list, ok := obj.vals["oneOf"].([]any); ok {
		variants = list
	}
	if variants != nil {
		parts := make([]string, len(variants))
		for i, v := range variants {
			parts[i] = w.renderType(v, depth, ctx)
		}
		return joinUnion(parts)
	}
	if allOf, ok := obj.vals["allOf"].([]any); ok {
		var parts []string
		for _, part := range allOf {
			rendered := w.renderType(part, depth, ctx)
			if rendered != "unknown" {
				if strings.Contains(rendered, " | ") {
					rendered = "(" + rendered + ")"
				}
				parts = append(parts, rendered)
			}
		}
		if len(parts) == 0 {
			return "unknown"
		}
		return strings.Join(parts, " & ")
	}
	typ, hasType := obj.get("type")
	if typeList, isArr := typ.([]any); isArr {
		parts := make([]string, len(typeList))
		for i, entry := range typeList {
			parts[i] = w.renderType(cloneObjectWith(obj, "type", entry), depth, ctx)
		}
		return joinUnion(parts)
	}
	if hasType {
		if typStr, ok := typ.(string); ok {
			switch typStr {
			case "string":
				return "string"
			case "number", "integer":
				return "number"
			case "boolean":
				return "boolean"
			case "null":
				return "null"
			case "array":
				items, _ := obj.get("items")
				if _, isArr := items.([]any); isArr {
					items = nil
				}
				item := w.renderType(items, depth, ctx)
				if isCompoundType(item) {
					return "(" + item + ")[]"
				}
				return item + "[]"
			case "object":
				return w.renderObject(obj, depth, ctx)
			default:
				return "unknown"
			}
		}
		return "unknown"
	}
	if _, hasProps := obj.vals["properties"].(*object); hasProps {
		return w.renderObject(obj, depth, ctx)
	}
	if _, hasAddl := obj.get("additionalProperties"); hasAddl {
		return w.renderObject(obj, depth, ctx)
	}
	if _, hasItems := obj.get("items"); hasItems {
		return w.renderType(cloneObjectWith(obj, "type", "array"), depth, ctx)
	}
	return "unknown"
}

func cloneObjectWith(obj *object, key string, val any) *object {
	vals := make(map[string]any, len(obj.vals)+1)
	maps.Copy(vals, obj.vals)
	vals[key] = val
	keys := slices.Clone(obj.keys)
	if _, exists := obj.vals[key]; !exists {
		keys = append(keys, key)
	}
	return &object{keys: keys, vals: vals}
}

func (w *apiTypeWriter) renderRef(ref string, depth int, ctx *apiRenderContext) string {
	if ctx.resolving[ref] || ctx.expansions >= maxDiscoveryRefExpand {
		return "unknown"
	}
	target, ok := ResolveSchemaRef(ref, ctx.root)
	if !ok {
		return "unknown"
	}
	ctx.expansions++
	ctx.resolving[ref] = true
	defer delete(ctx.resolving, ref)
	return w.renderType(target, depth, ctx)
}

func (w *apiTypeWriter) renderObject(obj *object, depth int, ctx *apiRenderContext) string {
	props, hasProps := obj.vals["properties"].(*object)
	if !hasProps || props == nil || len(props.keys) == 0 {
		additional, _ := obj.get("additionalProperties")
		if addObj, isObj := additional.(*object); isObj && addObj != nil {
			return "Record<string, " + w.renderType(addObj, depth+1, ctx) + ">"
		}
		if hasProps && props != nil && additional != true {
			return "{}"
		}
		return "object"
	}
	if ctx.depthLimit >= 0 && depth >= ctx.depthLimit {
		return "{…}"
	}
	title := ""
	if depth > 0 && ctx.depthLimit < 0 {
		if t, ok := obj.vals["title"].(string); ok && isIdentifier(t) {
			title = t
		}
	}
	schemaSig := ""
	var declared namedTypeEntry
	hasDeclared := false
	if title != "" {
		schemaSig = jsStringify(obj)
		declared, hasDeclared = w.named[title]
		if hasDeclared && declared.schema == schemaSig && declared.notes == ctx.notes {
			return title
		}
	}
	required := map[string]bool{}
	if list, ok := obj.vals["required"].([]any); ok {
		for _, r := range list {
			if s, ok := r.(string); ok {
				required[s] = true
			}
		}
	}
	members := make([]string, len(props.keys))
	for i, name := range props.keys {
		key := name
		if !isIdentifier(name) {
			key = jsStringify(name)
		}
		opt := "?"
		if required[name] {
			opt = ""
		}
		prop := props.vals[name]
		members[i] = key + opt + ": " + w.renderType(prop, depth+1, ctx) + renderNote(prop, ctx)
	}
	text := "{ " + strings.Join(members, "; ") + " }"
	if title == "" || hasDeclared {
		return text
	}
	w.named[title] = namedTypeEntry{name: title, schema: schemaSig, notes: ctx.notes, text: text}
	w.order = append(w.order, title)
	return title
}

func renderNote(property any, ctx *apiRenderContext) string {
	if ctx.notes == "none" {
		return ""
	}
	obj, ok := property.(*object)
	if !ok || obj == nil {
		return ""
	}
	desc, ok := obj.vals["description"].(string)
	if !ok {
		return ""
	}
	text := strings.TrimSuffix(jsstring.Trim(collapseWhitespace(desc)), ".")
	if text == "" {
		return ""
	}
	if ctx.notes == "short" && jsstring.Length(text) > noteChars {
		text = trimEndSpace(utf16Slice(text, 0, noteChars-1)) + "…"
	}
	return " /* " + escapeComment(text) + " */"
}

func isCompoundType(typ string) bool {
	depth := 0
	for i := 0; i < len(typ); i++ {
		switch c := typ[i]; {
		case c == '"':
			for i++; i < len(typ) && typ[i] != '"'; i++ {
				if typ[i] == '\\' {
					i++
				}
			}
		case c == '{' || c == '(' || c == '[' || c == '<':
			depth++
		case c == '}' || c == ')' || c == ']' || c == '>':
			depth--
		case depth == 0 && (c == '|' || c == '&'):
			return true
		}
	}
	return false
}

func joinUnion(types []string) string {
	var unique []string
	for _, t := range types {
		if t == "unknown" {
			return "unknown"
		}
		if !slices.Contains(unique, t) {
			unique = append(unique, t)
		}
	}
	if len(unique) == 0 {
		return "never"
	}
	return strings.Join(unique, " | ")
}

var whitespaceRe = lazyregexp.New(`\s+`)

func collapseWhitespace(text string) string {
	return whitespaceRe.ReplaceAllString(text, " ")
}

func trimEndSpace(text string) string {
	return strings.TrimRight(text, " \t\n\r\f\v")
}

func utf16Slice(s string, start, end int) string {
	units := jsstring.ToUTF16(s)
	if start < 0 {
		start = 0
	}
	if end > len(units) {
		end = len(units)
	}
	if start >= end {
		return ""
	}
	return jsstring.FromUTF16(units[start:end])
}
