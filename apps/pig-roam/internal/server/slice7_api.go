package server

import (
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/chrome"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/coding"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/control"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/home"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/layout"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mcp"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/prompt"
	p4ssh "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/ssh"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/terminals"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

const (
	maxSlice7BodyBytes    = 128 * 1024
	maxTerminalSampleSize = 4096
	maxTerminalKeysCount  = 64
)

var (
	reDangerousSSHConfigLine = regexp.MustCompile(`(?i)^\s*(proxycommand|localcommand|permitlocalcommand|remotecommand|knownhostscommand|match\s+.*\bexec\b)\b`)
	reSensitiveArgFlag       = regexp.MustCompile(`(?i)(token|secret|password|passwd|apikey|api[_-]?key|auth|bearer|credential)`)
)

func redactCommandArgs(args []string) []string {
	out := make([]string, len(args))
	maskNext := false
	for i, arg := range args {
		if maskNext {
			out[i] = "***"
			maskNext = false
			continue
		}
		if eq := strings.IndexByte(arg, '='); eq > 0 {
			key := arg[:eq]
			if reSensitiveArgFlag.MatchString(key) {
				out[i] = key + "=***"
				continue
			}
		}
		if strings.HasPrefix(arg, "-") && reSensitiveArgFlag.MatchString(arg) {
			out[i] = arg
			maskNext = true
			continue
		}
		out[i] = arg
	}
	return out
}

func redactURLCredentials(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if u.User != nil {
		u.User = url.UserPassword("***", "***")
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if reSensitiveArgFlag.MatchString(k) {
				q.Set(k, "***")
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func relativeWorkspacePath(root, full string) string {
	if root == "" || full == "" {
		return full
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.Base(full)
	}
	return filepath.ToSlash(rel)
}

// handleP4MCPStatus serves GET /api/p4/mcp/status (AudienceOwner).
// Parses project `.pi/mcp.json` (and HomeDir `.pig-roam/mcp.json` with read-only `.pi/p4/mcp.json` fallback when HomeDir is set)
// with internal/mcp, redacting all env values and credentials.
func (s *Server) handleP4MCPStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	resolvedRoot, _, _, status, err := resolveWorkspaceSubdir(rootDir, ".")
	if err != nil {
		s.writeError(w, status, err)
		return
	}

	var machineCfg *mcp.FileConfig
	homeSandboxed := strings.TrimSpace(s.cfg.HomeDir) != ""
	if homeSandboxed {
		machinePath := filepath.Join(s.cfg.HomeDir, ".pig-roam", "mcp.json")
		raw, rerr := os.ReadFile(machinePath)
		if rerr != nil {
			// Read-only coexistence fallback with upstream Pi apps/p4 machine config.
			fallbackPath := filepath.Join(s.cfg.HomeDir, ".pi", "p4", "mcp.json")
			raw, rerr = os.ReadFile(fallbackPath)
		}
		if rerr == nil {
			parsed := mcp.ParseMachineFile(string(raw))
			machineCfg = &parsed
		}
	}

	var projectCfg *mcp.ProjectConfig
	if _, _, projectPath, cerr := files.ResolveContainedPath(resolvedRoot, ".pi/mcp.json", files.ContainOptions{
		AllowDotGit:      false,
		AllowNonExistent: false,
	}); cerr == nil {
		if raw, rerr := os.ReadFile(projectPath); rerr == nil {
			var machineServers []mcp.FileServer
			if machineCfg != nil {
				machineServers = machineCfg.Servers
			}
			parsed := mcp.ParseProjectFile(string(raw), machineServers)
			projectCfg = &parsed
		}
	}

	resolved := mcp.LocationConfigOf(machineCfg, projectCfg)
	type safeServer struct {
		Name        string            `json:"name"`
		Command     string            `json:"command"`
		Args        []string          `json:"args"`
		EnvRedacted map[string]string `json:"envRedacted"`
		Description string            `json:"description,omitempty"`
		Protocol    string            `json:"protocol"`
		Enabled     bool              `json:"enabled"`
	}
	servers := make([]safeServer, 0, len(resolved.Servers))
	for _, srv := range resolved.Servers {
		envRedacted := make(map[string]string, len(srv.Env))
		for k := range srv.Env {
			envRedacted[k] = "***"
		}
		servers = append(servers, safeServer{
			Name:        srv.Name,
			Command:     srv.Command,
			Args:        redactCommandArgs(srv.Args),
			EnvRedacted: envRedacted,
			Description: srv.Description,
			Protocol:    srv.Protocol,
			Enabled:     srv.Enabled,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":         mcp.PluginName,
		"clientName":     mcp.PiClientName,
		"oauthStartPath": mcp.OAuthStartPath,
		"homeSandboxed":  homeSandboxed,
		"servers":        servers,
		"serverCount":    len(servers),
		"problems":       resolved.Problems,
	})
}

// handleP4MCPCommandLine serves POST /api/p4/mcp/command-line (AudienceOwner, guardMutation).
// Parses and formats MCP stdio command lines or validates HTTP/stdio transport drafts with credential redaction.
func (s *Server) handleP4MCPCommandLine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Line      string              `json:"line"`
		Transport *mcp.TransportDraft `json:"transport,omitempty"`
	}
	if status, msg := decodeLimitedJSON(r, maxSlice7BodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}

	if req.Transport != nil {
		checked := mcp.CheckedTransport(*req.Transport)
		if checked.Kind != "ready" || checked.Transport == nil {
			writeJSONError(w, http.StatusBadRequest, "invalid transport draft: "+checked.Key)
			return
		}
		redacted := map[string]any{
			"kind": checked.Transport.Kind,
		}
		if checked.Transport.Kind == "http" {
			redacted["url"] = redactURLCredentials(checked.Transport.URL)
		} else {
			redactedArgs := redactCommandArgs(checked.Transport.Args)
			redacted["command"] = checked.Transport.Command
			redacted["args"] = redactedArgs
			redacted["formatted"] = mcp.FormatCommandLine(mcp.CommandWords{
				Command: checked.Transport.Command,
				Args:    redactedArgs,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"plugin":    mcp.PluginName,
			"valid":     true,
			"transport": redacted,
		})
		return
	}

	words, ok := mcp.ParseCommandLine(req.Line)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid command line")
		return
	}
	safeArgs := redactCommandArgs(words.Args)
	formatted := mcp.FormatCommandLine(mcp.CommandWords{
		Command: words.Command,
		Args:    safeArgs,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":    mcp.PluginName,
		"command":   words.Command,
		"args":      safeArgs,
		"formatted": formatted,
	})
}

// handleP4SSHTargets serves GET /api/p4/ssh/targets (AudienceOwner).
// Never reads real ~/.ssh; only inspects synthetic s.cfg.HomeDir/.ssh/config when explicitly sandboxed.
func (s *Server) handleP4SSHTargets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	homeSandboxed := strings.TrimSpace(s.cfg.HomeDir) != ""
	aliases := []string{}
	if homeSandboxed {
		cfgPath := filepath.Join(s.cfg.HomeDir, ".ssh", "config")
		if raw, err := os.ReadFile(cfgPath); err == nil {
			aliases = p4ssh.ParseConfigAliases(string(raw))
		}
	}

	type validatedTarget struct {
		Alias string   `json:"alias"`
		Argv  []string `json:"argv"`
	}
	targets := make([]validatedTarget, 0, len(aliases))
	for _, alias := range aliases {
		if err := p4ssh.ValidateHostName(alias); err != nil {
			continue
		}
		argv, err := p4ssh.SSHArguments(p4ssh.PiEnvTarget{
			Host:           alias,
			KnownHostsFile: "known_hosts",
			HostKeyAlias:   p4ssh.HostKeyAlias(p4ssh.SSHHostID(alias)),
		}, true, "known_hosts")
		if err != nil {
			continue
		}
		targets = append(targets, validatedTarget{
			Alias: alias,
			Argv:  argv,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":           p4ssh.PluginName,
		"hostKind":         p4ssh.HostKindName,
		"mastersSupported": p4ssh.MastersSupported(),
		"homeSandboxed":    homeSandboxed,
		"aliases":          aliases,
		"targets":          targets,
	})
}

// handleP4SSHParseConfig serves POST /api/p4/ssh/parse-config (AudienceOwner, guardMutation).
// Validates SSH config text and optional target fields against option/ProxyCommand injection without reading ~/.ssh.
func (s *Server) handleP4SSHParseConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Config       string `json:"config"`
		Host         string `json:"host,omitempty"`
		User         string `json:"user,omitempty"`
		Port         int    `json:"port,omitempty"`
		IdentityFile string `json:"identityFile,omitempty"`
	}
	if status, msg := decodeLimitedJSON(r, maxSlice7BodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}

	if req.Config != "" {
		for _, line := range strings.Split(strings.ReplaceAll(req.Config, "\r\n", "\n"), "\n") {
			if reDangerousSSHConfigLine.MatchString(line) {
				writeJSONError(w, http.StatusBadRequest, "disallowed SSH directive in config")
				return
			}
		}
	}

	aliases := p4ssh.ParseConfigAliases(req.Config)
	var argv []string
	if strings.TrimSpace(req.Host) != "" || strings.TrimSpace(req.User) != "" || req.Port != 0 || strings.TrimSpace(req.IdentityFile) != "" {
		if err := p4ssh.ValidateHostName(req.Host); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.User != "" {
			if err := p4ssh.ValidateUser(req.User); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if req.Port != 0 {
			if err := p4ssh.ValidatePort(req.Port); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if req.IdentityFile != "" {
			if err := p4ssh.ValidateIdentityFile(req.IdentityFile); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		built, err := p4ssh.SSHArguments(p4ssh.PiEnvTarget{
			Host:           req.Host,
			User:           req.User,
			Port:           req.Port,
			IdentityFile:   req.IdentityFile,
			KnownHostsFile: "known_hosts",
			HostKeyAlias:   p4ssh.HostKeyAlias(p4ssh.SSHHostID(req.Host)),
		}, true, "known_hosts")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		argv = built
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":  p4ssh.PluginName,
		"aliases": aliases,
		"argv":    argv,
	})
}

// handleP4PromptContext serves GET /api/p4/prompt/context (AudienceOwner).
// Discovers AGENTS.md, skills, and prompt templates strictly contained within the workspace root.
func (s *Server) handleP4PromptContext(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	rawDir := strings.TrimSpace(r.URL.Query().Get("dir"))
	resolvedRoot, targetDir, relDir, status, err := resolveWorkspaceSubdir(rootDir, rawDir)
	if err != nil {
		s.writeError(w, status, err)
		return
	}

	rawEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: resolvedRoot})
	contained := prompt.NewContainedEnv(rawEnv, prompt.ContainedEnvOptions{
		AllowedRoots: []string{resolvedRoot},
		Home:         resolvedRoot,
	})

	agentsFiles, err := prompt.FoundAgentsFiles(r.Context(), prompt.AgentsWhere{
		Server:       contained,
		Machine:      contained,
		OwnMachine:   true,
		Folder:       targetDir,
		ServerHome:   resolvedRoot,
		MachineHome:  resolvedRoot,
		AllowedRoots: []string{resolvedRoot},
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	skillsRes, err := prompt.FoundSkills(r.Context(), prompt.Where{
		Env:          contained,
		Home:         resolvedRoot,
		Folder:       targetDir,
		AllowedRoots: []string{resolvedRoot},
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	templatesRes, err := prompt.FoundTemplates(r.Context(), prompt.Where{
		Env:          contained,
		Home:         resolvedRoot,
		Folder:       targetDir,
		AllowedRoots: []string{resolvedRoot},
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}

	safeAgents := make([]map[string]any, 0, len(agentsFiles))
	for _, f := range agentsFiles {
		safeAgents = append(safeAgents, map[string]any{
			"path":   relativeWorkspacePath(resolvedRoot, f.Path),
			"source": f.Source,
		})
	}
	// Everything here is the folder's own. Not trusted, the agent loads none of it.
	trusted := projectTrusted(s.agentDir(), resolvedRoot)
	held := UntrustedPrompts{Skills: []string{}, Templates: []string{}}
	safeSkills := make([]map[string]any, 0, len(skillsRes.Skills))
	for _, sk := range skillsRes.Skills {
		if !trusted {
			held.Skills = append(held.Skills, relativeWorkspacePath(resolvedRoot, sk.Path))
			continue
		}
		safeSkills = append(safeSkills, map[string]any{
			"name":        sk.Name,
			"description": sk.Description,
			"path":        relativeWorkspacePath(resolvedRoot, sk.Path),
			"source":      sk.Source,
		})
	}
	safeTemplates := make([]map[string]any, 0, len(templatesRes.Templates))
	for _, tmpl := range templatesRes.Templates {
		if !trusted {
			held.Templates = append(held.Templates, relativeWorkspacePath(resolvedRoot, tmpl.Path))
			continue
		}
		safeTemplates = append(safeTemplates, map[string]any{
			"name":         tmpl.Name,
			"description":  tmpl.Description,
			"argumentHint": tmpl.ArgumentHint,
			"path":         relativeWorkspacePath(resolvedRoot, tmpl.Path),
			"source":       tmpl.Source,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":        prompt.PluginName,
		"dir":           relDir,
		"headingKey":    prompt.ProjectContextHeadingKey,
		"agentsFiles":   safeAgents,
		"skills":        safeSkills,
		"skippedSkills": len(skillsRes.Skipped),
		"templates":     safeTemplates,
		"untrusted":     held,
	})
}

// handleP4PromptTemplateFill serves POST /api/p4/prompt/template-fill (AudienceOwner, guardMutation).
// Fills either an inline template body or a strictly workspace-contained `.md` template file.
func (s *Server) handleP4PromptTemplateFill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		CWD      string        `json:"cwd,omitempty"`
		Template string        `json:"template,omitempty"`
		Body     string        `json:"body,omitempty"`
		Args     string        `json:"args,omitempty"`
		Spans    []prompt.Span `json:"spans,omitempty"`
	}
	if status, msg := decodeLimitedJSON(r, maxSlice7BodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}

	body := req.Body
	description := ""
	argumentHint := ""
	templateRel := ""

	if strings.TrimSpace(req.Template) != "" {
		rawCWD := strings.TrimSpace(req.CWD)
		rootDir := s.currentCWD()
		if rawCWD != "" {
			strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
			if !ok {
				writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
				return
			}
			rootDir = strictDir
		}
		_, cleaned, evalTarget, err := files.ResolveContainedPath(rootDir, req.Template, files.ContainOptions{
			AllowDotGit:      false,
			AllowNonExistent: false,
		})
		if err != nil {
			writeJSONError(w, fileContainStatus(err), err.Error())
			return
		}
		rawBytes, rerr := os.ReadFile(evalTarget)
		if rerr != nil {
			writeJSONError(w, http.StatusNotFound, "template file unreadable")
			return
		}
		parsed := prompt.ParseTemplateFile(string(rawBytes))
		body = parsed.Body
		description = parsed.Description
		argumentHint = parsed.ArgumentHint
		templateRel = cleaned
	}

	if body == "" && strings.TrimSpace(req.Template) == "" {
		writeJSONError(w, http.StatusBadRequest, "template or body is required")
		return
	}

	filled := prompt.FillTemplate(body, req.Args, req.Spans)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":       prompt.PluginName,
		"template":     templateRel,
		"description":  description,
		"argumentHint": argumentHint,
		"text":         filled.Text,
		"spans":        filled.Spans,
	})
}

func terminalEngine(vt terminals.VtTerminal) string {
	if terminals.UsesWazero(vt) {
		return "libghostty-vt"
	}
	return "pure-go-vt"
}

// handleP4TerminalsState serves GET /api/p4/terminals/state (AudienceOwner).
func (s *Server) handleP4TerminalsState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	cols := 80
	rows := 24
	if rawCols := strings.TrimSpace(q.Get("cols")); rawCols != "" {
		n, err := strconv.Atoi(rawCols)
		if err != nil || n < 10 || n > 300 {
			writeJSONError(w, http.StatusBadRequest, "invalid cols")
			return
		}
		cols = n
	}
	if rawRows := strings.TrimSpace(q.Get("rows")); rawRows != "" {
		n, err := strconv.Atoi(rawRows)
		if err != nil || n < 4 || n > 120 {
			writeJSONError(w, http.StatusBadRequest, "invalid rows")
			return
		}
		rows = n
	}
	scheme := strings.ToLower(strings.TrimSpace(q.Get("scheme")))
	pageColors := terminals.PageColors{Foreground: 0xECEFF4, Background: 0x1E222A}
	if scheme == "light" {
		pageColors = terminals.PageColors{Foreground: 0x1E222A, Background: 0xFAFAFA}
	}
	palette := terminals.NewTerminalPalette(pageColors)

	sample := q.Get("sample")
	if len(sample) > maxTerminalSampleSize {
		writeJSONError(w, http.StatusBadRequest, "sample exceeds limit")
		return
	}
	if sample == "" {
		sample = "pig-roam vt ready"
	}

	vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{
		Cols: cols,
		Rows: rows,
		Colors: &terminals.Colors{
			Foreground: palette.Foreground,
			Background: palette.Background,
			Cursor:     &palette.Cursor,
			Palette:    palette.Ansi,
		},
	})
	defer vt.Free()
	vt.Write([]byte(sample))
	frame := vt.Frame(true)
	text, bar, alternate := strings.TrimSpace(vt.Text()), vt.Scrollbar(), vt.AlternateScreen()
	if vt.Err() != nil {
		writeJSONError(w, http.StatusInternalServerError, "terminal render failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":          terminals.PluginName,
		"engine":          terminalEngine(vt),
		"wasmUsed":        terminals.UsesWazero(vt),
		"frame":           frame,
		"cols":            vt.Cols(),
		"rows":            vt.Rows(),
		"alternateScreen": alternate,
		"text":            text,
		"scrollbar":       bar,
		"dirty":           frame.Dirty,
		"palette": map[string]any{
			"scheme":     palette.Scheme,
			"foreground": palette.Foreground,
			"background": palette.Background,
			"cursor":     palette.Cursor,
			"selection":  palette.Selection,
			"ansiCount":  len(palette.Ansi),
		},
	})
}

// handleP4TerminalsKeys serves POST /api/p4/terminals/keys (AudienceOwner, guardMutation).
func (s *Server) handleP4TerminalsKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Keys  []string `json:"keys,omitempty"`
		Paste string   `json:"paste,omitempty"`
		Cols  int      `json:"cols,omitempty"`
		Rows  int      `json:"rows,omitempty"`
	}
	if status, msg := decodeLimitedJSON(r, maxSlice7BodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	if len(req.Keys) > maxTerminalKeysCount {
		writeJSONError(w, http.StatusBadRequest, "too many keys")
		return
	}
	if len(req.Paste) > maxTerminalSampleSize {
		writeJSONError(w, http.StatusBadRequest, "paste exceeds limit")
		return
	}
	cols := req.Cols
	if cols <= 0 {
		cols = 80
	}
	rows := req.Rows
	if rows <= 0 {
		rows = 24
	}
	if cols > 300 || rows > 120 {
		writeJSONError(w, http.StatusBadRequest, "invalid terminal dimensions")
		return
	}
	vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{Cols: cols, Rows: rows})
	defer vt.Free()

	type encodedKey struct {
		Name    string `json:"name"`
		Matched bool   `json:"matched"`
		Hex     string `json:"hex"`
	}
	encoded := make([]encodedKey, 0, len(req.Keys))
	for _, k := range req.Keys {
		ki := terminals.TmuxKey(k)
		if ki == nil {
			encoded = append(encoded, encodedKey{
				Name:    k,
				Matched: false,
				Hex:     hex.EncodeToString([]byte(k)),
			})
			continue
		}
		seq, ok := vt.EncodeKey(*ki)
		encoded = append(encoded, encodedKey{
			Name:    k,
			Matched: ok,
			Hex:     hex.EncodeToString(seq),
		})
	}
	pasteHex := ""
	if req.Paste != "" {
		pasteHex = hex.EncodeToString(vt.EncodePaste(req.Paste))
	}
	if vt.Err() != nil {
		writeJSONError(w, http.StatusInternalServerError, "terminal encoding failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":   terminals.PluginName,
		"engine":   terminalEngine(vt),
		"wasmUsed": terminals.UsesWazero(vt),
		"keys":     encoded,
		"pasteHex": pasteHex,
	})
}

// handleP4CodingLayout serves GET /api/p4/coding/layout (AudienceOwner).
// Wires both internal/coding and internal/layout pane-tree / area-grid contracts.
func (s *Server) handleP4CodingLayout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	area := coding.FreshArea()
	rawPanes := strings.TrimSpace(r.URL.Query().Get("panes"))
	var paneIDs []layout.PaneID
	if rawPanes != "" {
		for _, p := range strings.Split(rawPanes, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				paneIDs = append(paneIDs, layout.PaneID(trimmed))
			}
		}
	}
	if len(paneIDs) == 0 {
		paneIDs = []layout.PaneID{"transcript", "files"}
	}
	tree := layout.PaneTree(paneIDs)
	writeJSON(w, http.StatusOK, map[string]any{
		"codingPlugin":    coding.PluginName,
		"layoutPlugin":    layout.PluginName,
		"codingApp":       coding.CodingApp,
		"projectKind":     coding.ProjectKind,
		"mainRoute":       coding.FormatCodingRoute(coding.MainRoute),
		"railSwitches":    coding.InitialRailSwitches,
		"areaViews":       len(area.Views),
		"areaTree":        area.Tree,
		"panes":           layout.PanesOf(tree),
		"groupCount":      len(layout.GroupsOf(tree)),
		"minShare":        layout.MinShare,
		"thinkingLevel":   coding.ThinkingLevels,
		"sessionSettings": sessionSettingsParitySpec(),
	})
}

// handleP4ControlTools serves GET /api/p4/control/tools (AudienceOwner).
// Wires internal/control agent tool names, plugin states, and apply answer formatting.
func (s *Server) handleP4ControlTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	keys := control.MessageKeys()
	sort.Strings(keys)

	sampleState := control.ComputePluginState(
		base.PluginPath("pi.control"),
		base.PluginMarks{},
		nil,
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":        control.PluginName,
		"contractName":  control.ControlPluginsName,
		"applyTool":     control.AgentTool(control.PluginName, "apply"),
		"restartTool":   control.AgentTool(control.PluginName, "restart"),
		"messageCount":  len(keys),
		"defaultState":  sampleState,
		"restartedText": control.RestartedText,
	})
}

// handleP4ChromeState serves GET /api/p4/chrome/state (AudienceSignedIn).
// Wires both internal/chrome and internal/home app switcher & chip state.
func (s *Server) handleP4ChromeState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	apps := chrome.NewRegisteredApps(
		chrome.RegisteredApp{
			App:    home.HomeApp,
			Title:  home.Message("plugin"),
			Listed: true,
		},
		chrome.RegisteredApp{
			App:    coding.CodingApp,
			Title:  contracts.MessageData{Namespace: coding.PluginName, Key: "plugin"},
			Listed: true,
		},
	)
	page := chrome.PageShown{
		Kind: chrome.PageApp,
		Face: chrome.Face{Kind: chrome.FaceNone},
	}
	chip := chrome.ChipStateOf(chrome.PluginMarks{}, nil)
	entries := chrome.SwitcherEntries(page, apps)

	writeJSON(w, http.StatusOK, map[string]any{
		"me":              s.meForRequest(r),
		"plugin":          chrome.PluginName,
		"homePlugin":      home.PluginName,
		"homeApp":         home.HomeApp,
		"homePath":        chrome.HomePath(nil, chrome.Face{Kind: chrome.FaceNone}),
		"chipState":       chip,
		"switcherCount":   len(entries),
		"switcherEntries": entries,
	})
}

// handleP4AuthTexts serves GET /api/p4/auth/texts (AudienceSignedIn).
// Wires internal/roamauth public-safe auth text mapping without leaking raw internal details.
func (s *Server) handleP4AuthTexts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	text := q.Get("text")
	provider := strings.TrimSpace(q.Get("provider"))
	if provider == "" {
		provider = "OpenAI"
	}
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))

	resp := map[string]any{
		"plugin":        roamauth.PluginName,
		"provider":      provider,
		"publicText":    roamauth.PublicText(text),
		"questionCount": len(roamauth.Questions),
		"failureCount":  len(roamauth.Failures),
	}
	switch kind {
	case "question":
		if msg, ok := roamauth.QuestionOf(text, provider); ok {
			resp["matched"] = true
			resp["message"] = msg
		} else {
			resp["matched"] = false
		}
	case "failure":
		pasted := roamauth.PastedCode
		if strings.EqualFold(strings.TrimSpace(q.Get("pasted")), "url") || strings.EqualFold(strings.TrimSpace(q.Get("pasted")), "address") {
			pasted = roamauth.PastedAddress
		}
		if failure, ok := roamauth.FailureOf(text, provider, pasted); ok {
			resp["matched"] = true
			resp["message"] = failure.Message
		} else {
			resp["matched"] = false
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleP4TranscriptSummary serves GET /api/p4/transcript/summary (AudienceOwner).
// Wires internal/transcript figures, detail preference validation, and steps route parsing.
func (s *Server) handleP4TranscriptSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	var detailVal any
	if rawDetail := strings.TrimSpace(q.Get("detail")); rawDetail != "" {
		if n, err := strconv.Atoi(rawDetail); err == nil {
			detailVal = n
		}
	}
	detail := transcript.ParseDetail(detailVal)
	figures := transcript.ConversationFiguresOf(nil, nil)

	var parsedRoute *transcript.ParsedStepsRoute
	if rawSteps := strings.TrimSpace(q.Get("steps")); rawSteps != "" {
		segs := strings.Split(strings.Trim(rawSteps, "/"), "/")
		if parsed, ok := transcript.ParseStepsRoute(segs); ok {
			parsedRoute = &parsed
		} else {
			writeJSONError(w, http.StatusBadRequest, "invalid steps route")
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":      transcript.PluginName,
		"detail":      detail,
		"figures":     figures,
		"parsedRoute": parsedRoute,
	})
}
