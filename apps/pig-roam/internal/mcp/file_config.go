package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// FileServer is a validated stdio server entry from an `mcp.json` file.
// Upstream: apps/p4/plugins/mcp/file-config.ts:17-35.
type FileServer struct {
	Name        string
	Command     string
	Args        []string
	Env         map[string]string
	Cwd         *string
	Description string
	TimeoutMs   *int
	Protocol    string // "auto" | pigmcp.StatelessProtocolVersion
	Enabled     bool
}

// FileProblem records a refused entry (or whole-file error when Server == "").
// Upstream: apps/p4/plugins/mcp/file-config.ts:38.
type FileProblem struct {
	Server    string
	HasServer bool
	Reason    string
}

// FileConfig is the parsed servers and problems of a machine `mcp.json`.
// Upstream: apps/p4/plugins/mcp/file-config.ts:41.
type FileConfig struct {
	Servers  []FileServer
	Problems []FileProblem
}

// ProjectConfig is the parsed servers, machine overrides, and problems of a project `.pi/mcp.json`.
// Upstream: apps/p4/plugins/mcp/file-config.ts:44.
type ProjectConfig struct {
	Servers  []FileServer
	Enabled  map[string]bool
	Problems []FileProblem
}

// LocationConfig is the resolved enabled servers and combined problems for a location.
// Upstream: apps/p4/plugins/mcp/file-config.ts:47.
type LocationConfig struct {
	Servers  []FileServer
	Problems []FileProblem
}

var (
	variableRefPattern = regexp.MustCompile(`\$\{[^}]*\}`)
	nonAlnumRunPattern = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

const unexpandedVarReason = `PiG Roam expands no variables in mcp.json files; set the variable on the machine and write "NAME": "${NAME}" under env, or write the value`

type refusedFieldRule struct {
	field string
	why   string
}

var refusedFileFields = []refusedFieldRule{
	{"auth", "credentials are for MCP servers added in Settings"},
	{"oauth", "credentials are for MCP servers added in Settings"},
	{"headers", "credentials are for MCP servers added in Settings"},
	{"runOn", "a server of an mcp.json file runs where the agents work"},
	{"shared", "a server of an mcp.json file runs for its session alone"},
}

type orderedEntry struct {
	name string
	raw  json.RawMessage
}

type rawJSONEntry map[string]json.RawMessage

func (e rawJSONEntry) Has(key string) bool {
	_, ok := e[key]
	return ok
}

// ParseMachineFile parses and validates a machine `~/.pig-roam/mcp.json` file.
// Upstream: apps/p4/plugins/mcp/file-config.ts:50-61.
func ParseMachineFile(text string) FileConfig {
	entries, invalidReason := entriesOfFile(text)
	if invalidReason != "" {
		return FileConfig{
			Servers:  []FileServer{},
			Problems: []FileProblem{{Reason: invalidReason}},
		}
	}
	servers := make([]FileServer, 0, len(entries))
	problems := make([]FileProblem, 0)
	for _, entry := range entries {
		srv, reason := fileServerOf(entry.name, entry.raw)
		if reason != "" {
			problems = append(problems, FileProblem{Server: entry.name, HasServer: true, Reason: reason})
		} else if !sharesToolNames(entry.name, servers, &problems) {
			servers = append(servers, srv)
		}
	}
	return FileConfig{Servers: servers, Problems: problems}
}

// ParseProjectFile parses and validates a project `.pi/mcp.json` beside machine's servers.
// Upstream: apps/p4/plugins/mcp/file-config.ts:68-96.
func ParseProjectFile(text string, machine []FileServer) ProjectConfig {
	entries, invalidReason := entriesOfFile(text)
	if invalidReason != "" {
		return ProjectConfig{
			Servers:  []FileServer{},
			Enabled:  make(map[string]bool),
			Problems: []FileProblem{{Reason: invalidReason}},
		}
	}
	defined := make(map[string]bool, len(machine))
	for _, s := range machine {
		defined[s.Name] = true
	}
	servers := make([]FileServer, 0)
	enabled := make(map[string]bool)
	problems := make([]FileProblem, 0)

	for _, entry := range entries {
		refused := func(reason string) {
			problems = append(problems, FileProblem{Server: entry.name, HasServer: true, Reason: reason})
		}
		if fields, isObj := objectMembers(entry.raw); isObj && pigmcp.IsMcpServerOverride(rawJSONEntry(fields)) {
			if !defined[entry.name] {
				refused(`needs "command", or a server of the machine's mcp.json to turn on or off`)
				continue
			}
			extraKey := false
			for key := range fields {
				if key != "enabled" {
					extraKey = true
					break
				}
			}
			if extraKey {
				refused(`an entry without "command" sets only "enabled"`)
				continue
			}
			if rawEnabled, hasEnabled := fields["enabled"]; hasEnabled {
				var b bool
				if err := json.Unmarshal(rawEnabled, &b); err != nil || (string(bytes.TrimSpace(rawEnabled)) != "true" && string(bytes.TrimSpace(rawEnabled)) != "false") {
					refused("enabled must be a boolean")
					continue
				}
				enabled[entry.name] = b
			}
			continue
		}
		if defined[entry.name] {
			refused(fmt.Sprintf(`the machine's mcp.json defines "%s"; the project's can only turn it on or off ("enabled")`, entry.name))
			continue
		}
		srv, reason := fileServerOf(entry.name, entry.raw)
		if reason != "" {
			refused(reason)
			continue
		}
		existing := make([]FileServer, 0, len(machine)+len(servers))
		existing = append(existing, machine...)
		existing = append(existing, servers...)
		if !sharesToolNames(entry.name, existing, &problems) {
			servers = append(servers, srv)
		}
	}
	return ProjectConfig{Servers: servers, Enabled: enabled, Problems: problems}
}

// LocationConfigOf resolves the enabled servers and combined problems for a location.
// Upstream: apps/p4/plugins/mcp/file-config.ts:103-111.
func LocationConfigOf(machine *FileConfig, project *ProjectConfig) LocationConfig {
	servers := make([]FileServer, 0)
	problems := make([]FileProblem, 0)
	if machine != nil {
		for _, srv := range machine.Servers {
			enabled := srv.Enabled
			if project != nil && project.Enabled != nil {
				if override, ok := project.Enabled[srv.Name]; ok {
					enabled = override
				}
			}
			if enabled {
				cp := srv
				cp.Enabled = enabled
				servers = append(servers, cp)
			}
		}
		problems = append(problems, machine.Problems...)
	}
	if project != nil {
		for _, srv := range project.Servers {
			if srv.Enabled {
				servers = append(servers, srv)
			}
		}
		problems = append(problems, project.Problems...)
	}
	return LocationConfig{Servers: servers, Problems: problems}
}

// SameServer reports whether a and b start the same program identically.
// Upstream: apps/p4/plugins/mcp/file-config.ts:114-126.
func SameServer(a, b FileServer) bool {
	if a.Name != b.Name ||
		a.Command != b.Command ||
		a.Protocol != b.Protocol ||
		a.Description != b.Description {
		return false
	}
	if (a.Cwd == nil) != (b.Cwd == nil) {
		return false
	}
	if a.Cwd != nil && *a.Cwd != *b.Cwd {
		return false
	}
	if (a.TimeoutMs == nil) != (b.TimeoutMs == nil) {
		return false
	}
	if a.TimeoutMs != nil && *a.TimeoutMs != *b.TimeoutMs {
		return false
	}
	if !slices.Equal(a.Args, b.Args) {
		return false
	}
	return maps.Equal(a.Env, b.Env)
}

func entriesOfFile(text string) ([]orderedEntry, string) {
	jsonText := strings.TrimPrefix(text, "\uFEFF")
	if strings.TrimSpace(jsonText) == "" {
		return nil, ""
	}
	var rootRaw json.RawMessage
	if err := json.Unmarshal([]byte(jsonText), &rootRaw); err != nil {
		return nil, "not JSON: " + err.Error()
	}
	topFields, ok := objectMembers(rootRaw)
	if !ok {
		return nil, `expected an object with an "mcpServers" object`
	}
	serversRaw, hasServers := topFields["mcpServers"]
	if !hasServers {
		return nil, ""
	}
	entries, ok := orderedObjectEntries(serversRaw)
	if !ok {
		return nil, `expected an object with an "mcpServers" object`
	}
	return entries, ""
}

func fileServerOf(name string, raw json.RawMessage) (FileServer, string) {
	res := pigmcp.ValidateMcpServerConfig(name, raw, pigmcp.McpServerConfigOptions{})
	switch res.Kind {
	case pigmcp.McpServerConfigInvalid:
		return FileServer{}, res.Error
	case pigmcp.McpServerConfigHTTP:
		var httpURL string
		_ = json.Unmarshal(res.Fields["url"], &httpURL)
		return FileServer{}, fmt.Sprintf("HTTP servers aren't loaded from mcp.json yet; add %s as an MCP server in Settings instead", httpURL)
	}
	fields := res.Fields
	for _, rule := range refusedFileFields {
		if rawVal, exists := fields[rule.field]; exists && string(bytes.TrimSpace(rawVal)) != "null" {
			return FileServer{}, fmt.Sprintf(`"%s" is refused: %s`, rule.field, rule.why)
		}
	}

	var command string
	_ = json.Unmarshal(fields["command"], &command)

	var args []string
	if rawArgs, ok := fields["args"]; ok {
		_ = json.Unmarshal(rawArgs, &args)
	}
	if args == nil {
		args = []string{}
	}

	var cwdPtr *string
	if rawCwd, ok := fields["cwd"]; ok {
		var cwdVal string
		if json.Unmarshal(rawCwd, &cwdVal) == nil {
			cwdPtr = &cwdVal
		}
	}

	words := make([]string, 0, 1+len(args)+1)
	words = append(words, command)
	words = append(words, args...)
	if cwdPtr != nil {
		words = append(words, *cwdPtr)
	}
	for _, w := range words {
		if variableRefPattern.MatchString(w) {
			return FileServer{}, fmt.Sprintf(`%s (in "%s")`, unexpandedVarReason, w)
		}
	}

	env := make(map[string]string)
	if rawEnv, ok := fields["env"]; ok {
		var envMap map[string]string
		if json.Unmarshal(rawEnv, &envMap) == nil {
			for k, v := range envMap {
				if v == fmt.Sprintf("${%s}", k) {
					continue
				}
				if variableRefPattern.MatchString(v) {
					return FileServer{}, fmt.Sprintf("%s (env %s)", unexpandedVarReason, k)
				}
				env[k] = v
			}
		}
	}

	var desc string
	if rawDesc, ok := fields["description"]; ok {
		_ = json.Unmarshal(rawDesc, &desc)
	}
	desc = trimWhitespace(desc)

	var timeoutMs *int
	if rawTimeout, ok := fields["timeout"]; ok {
		var t float64
		if json.Unmarshal(rawTimeout, &t) == nil {
			ms := int(math.Round(t * 1000))
			timeoutMs = &ms
		}
	}

	protocol := "auto"
	if rawProto, ok := fields["protocol"]; ok {
		var p string
		if json.Unmarshal(rawProto, &p) == nil && p == pigmcp.StatelessProtocolVersion {
			protocol = pigmcp.StatelessProtocolVersion
		}
	}

	enabled := true
	if rawEnabled, ok := fields["enabled"]; ok {
		var b bool
		if json.Unmarshal(rawEnabled, &b) == nil {
			enabled = b
		}
	}

	return FileServer{
		Name:        name,
		Command:     command,
		Args:        args,
		Env:         env,
		Cwd:         cwdPtr,
		Description: desc,
		TimeoutMs:   timeoutMs,
		Protocol:    protocol,
		Enabled:     enabled,
	}, ""
}

func sharesToolNames(name string, existing []FileServer, problems *[]FileProblem) bool {
	for _, other := range existing {
		if namesAlike(other.Name, name) {
			*problems = append(*problems, FileProblem{
				Server:    name,
				HasServer: true,
				Reason:    fmt.Sprintf(`its tools would be named like those of "%s"`, other.Name),
			})
			return true
		}
	}
	return false
}

func namesAlike(a, b string) bool {
	return nonAlnumRunPattern.ReplaceAllString(a, "_") == nonAlnumRunPattern.ReplaceAllString(b, "_")
}

func objectMembers(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func orderedObjectEntries(raw json.RawMessage) ([]orderedEntry, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, false
	}
	var out []orderedEntry
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		out = append(out, orderedEntry{name: key, raw: val})
	}
	endTok, err := dec.Token()
	if err != nil && err != io.EOF {
		return nil, false
	}
	if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
		return nil, false
	}
	return out, true
}
