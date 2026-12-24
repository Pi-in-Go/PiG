// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

// The states of an MCP server. Upstream's status.ts has connecting, connected, signIn and failed; its servers run beside
// the page. Here the agent connects when it works, so a server's state is what the last check found.
const (
	mcpDisabled  = "disabled"
	mcpNotLoaded = "notLoaded" // the agent never connects to it
	mcpUnchecked = "unchecked"
	mcpConnected = "connected"
	mcpSignIn    = "signIn"
	mcpFailed    = "failed"
)

const (
	mcpCheckFor       = time.Minute // a look at the page again within it starts no servers
	mcpNotTrusted     = "This folder is not trusted, so the agent does not load it. To trust it, run pig there and enter /trust."
	mcpOtherFile      = "The agent does not read this file. In a project it reads .pig/mcp.json."
	mcpReplacedByName = "The project's server of the same name replaces it."
)

// mcpCheck is what pig found of the servers of one folder.
type mcpCheck struct {
	running sync.Mutex // held while pig checks
	mu      sync.Mutex
	at      time.Time
	of      string // the files it is about
	reports []fleet.MCPReport
}

func (c *mcpCheck) last() (time.Time, string, []fleet.MCPReport) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at, c.of, c.reports
}

type mcpChecks struct {
	mu     sync.Mutex
	byRoot map[string]*mcpCheck
}

func (c *mcpChecks) of(cwd string) *mcpCheck {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byRoot == nil {
		c.byRoot = map[string]*mcpCheck{}
	}
	if c.byRoot[cwd] == nil {
		c.byRoot[cwd] = &mcpCheck{}
	}
	return c.byRoot[cwd]
}

// mcpFiles is all that decides which servers the agent gets in cwd, to tell when a check is out of date.
func (s *Server) mcpFiles(cwd string) string {
	var all strings.Builder
	for _, src := range s.mcpConfigSources(cwd) {
		raw, _ := os.ReadFile(src.path)
		all.WriteString(src.path + "\n" + string(raw) + "\n")
	}
	if projectTrusted(s.agentDir(), cwd) {
		all.WriteString("trusted")
	}
	return all.String()
}

// checkMCP has pig connect to the servers of cwd, unless it just did.
func (s *Server) checkMCP(ctx context.Context, cwd string, force bool) error {
	asked := time.Now()
	check := s.mcpChecks.of(cwd)
	check.running.Lock()
	defer check.running.Unlock()
	files := s.mcpFiles(cwd)
	if at, of, _ := check.last(); of == files && (at.After(asked) || !force && time.Since(at) < mcpCheckFor) {
		return nil
	}
	reports, err := fleet.CheckMCP(ctx, cwd, s.agentDir(), s.cfg.BinDirs...)
	check.mu.Lock()
	defer check.mu.Unlock()
	if err != nil {
		check.at, check.of, check.reports = time.Time{}, "", nil
		return err
	}
	check.at, check.of, check.reports = time.Now(), files, reports
	return nil
}

// stateMCP fills in what is known of each server's state.
func (s *Server) stateMCP(cwd string, servers []MCPServerInfo) {
	at, of, reports := s.mcpChecks.of(cwd).last()
	if at.IsZero() || of != s.mcpFiles(cwd) {
		reports = nil
	}
	trusted := projectTrusted(s.agentDir(), cwd)
	for i := range servers {
		server := &servers[i]
		server.Status, server.Tools = mcpUnchecked, []string{}
		same := func(r fleet.MCPReport) bool { return r.Name == server.Name }
		found := slices.IndexFunc(reports, func(r fleet.MCPReport) bool {
			return same(r) && filepath.Clean(r.Source) == filepath.Clean(server.Source)
		})
		switch {
		case !server.Enabled:
			server.Status = mcpDisabled
		case server.Scope == "project" && server.Source != filepath.Join(cwd, ".pig", "mcp.json"):
			server.Status, server.Problem = mcpNotLoaded, mcpOtherFile
		case server.Scope == "project" && !trusted:
			server.Status, server.Problem = mcpNotLoaded, mcpNotTrusted
		case found >= 0:
			report := reports[found]
			switch report.State {
			case "connected":
				server.Status, server.Connected = mcpConnected, true
				server.Tools = append(server.Tools, report.Tools...)
			case "needs-auth":
				server.Status = mcpSignIn
			case "disabled": // by the project's file
				server.Status = mcpDisabled
			default:
				server.Status = mcpFailed
			}
			server.Problem = redactMCP(report.Error, server.Source, server.Name)
		case slices.ContainsFunc(reports, same):
			server.Status, server.Problem = mcpNotLoaded, mcpReplacedByName
		}
	}
}

// redactMCP takes the values the file keeps secret, which a server's message may repeat, out of it.
func redactMCP(message, path, name string) string {
	if message == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var file struct {
		MCPServers map[string]struct {
			URL     string         `json:"url"`
			Env     map[string]any `json:"env"`
			Headers map[string]any `json:"headers"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return ""
	}
	server := file.MCPServers[name]
	var secrets []string
	for _, values := range []map[string]any{server.Env, server.Headers} {
		for _, value := range values {
			if text, ok := value.(string); ok {
				secrets = append(secrets, os.ExpandEnv(text), text)
				if _, token, ok := strings.Cut(text, " "); ok { // "Bearer …"
					secrets = append(secrets, os.ExpandEnv(token), token)
				}
			}
		}
	}
	if u, err := url.Parse(strings.TrimSpace(server.URL)); err == nil {
		if password, ok := u.User.Password(); ok {
			secrets = append(secrets, password)
		}
		for _, values := range u.Query() {
			for _, value := range values {
				secrets = append(secrets, value, url.QueryEscape(value))
			}
		}
	}
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, secret := range secrets {
		if len(secret) > 3 { // "1" or "on" is no secret, and is in every other message
			message = strings.ReplaceAll(message, secret, "[redacted]")
		}
	}
	return message
}

// handleMCPCheck serves POST /api/mcp/servers/check. It starts the servers for a moment, as a chat does, so nothing but
// a person looking at them asks for it.
func (s *Server) handleMCPCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		CWD   string `json:"cwd"`
		Force bool   `json:"force"` // even if it was just done
	}
	if !decodeOptional(w, r, 16*1024, &req) {
		return
	}
	cwd := s.currentCWD()
	if req.CWD != "" {
		strict, ok := s.resolveStrictRequestCWD(req.CWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		cwd = strict
	}
	problem := ""
	// With no server the agent would connect to there is nothing to start.
	if slices.ContainsFunc(s.listMCPServers(cwd), func(m MCPServerInfo) bool { return m.Status != mcpDisabled && m.Status != mcpNotLoaded }) {
		if err := s.checkMCP(r.Context(), cwd, req.Force); err != nil {
			problem = err.Error()
			s.recordLog("error", "mcp", problem)
		}
	}
	servers := s.listMCPServers(cwd)
	writeJSON(w, http.StatusOK, map[string]any{"servers": servers, "count": len(servers), "error": problem})
}
