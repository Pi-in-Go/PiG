package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxMCPConfigFileBytes = 256 * 1024

// MCPConfigServerEntry describes one discovered MCP server with all env values,
// auth header values, and URL credentials/query params strictly redacted.
type MCPConfigServerEntry struct {
	Name              string   `json:"name"`
	Source            string   `json:"source"`
	Transport         string   `json:"transport"`
	CommandOrUrl      string   `json:"commandOrUrl"`
	EnvKeys           []string `json:"envKeys"`
	ConfiguredHeaders []string `json:"configuredHeaders"`
	Enabled           bool     `json:"enabled"`
}

// MCPConfigProblem records a non-fatal parse or path-confinement issue without exposing file contents.
type MCPConfigProblem struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

func (s *Server) discoverMCPConfig(cwd string) ([]MCPConfigServerEntry, []MCPConfigProblem) {
	type candidate struct {
		source string
		path   string
		jailed bool
		rel    string
	}

	var candidates []candidate
	seenPaths := make(map[string]bool)
	addCandidate := func(label, fullPath string, jailed bool, rel string) {
		clean := filepath.Clean(fullPath)
		if seenPaths[clean] {
			return
		}
		seenPaths[clean] = true
		candidates = append(candidates, candidate{
			source: label,
			path:   clean,
			jailed: jailed,
			rel:    rel,
		})
	}

	var resolvedCWD string
	var wsRoot *os.Root
	if strings.TrimSpace(cwd) != "" {
		if abs, err := filepath.Abs(cwd); err == nil {
			if eval, err := filepath.EvalSymlinks(abs); err == nil {
				if root, err := os.OpenRoot(eval); err == nil {
					resolvedCWD = eval
					wsRoot = root
					defer wsRoot.Close()
				}
			}
		}
		for _, rel := range []string{".pi/mcp.json", "mcp.json", ".pig/mcp.json", ".mcp.json"} {
			addCandidate("workspace:"+rel, filepath.Join(cwd, filepath.FromSlash(rel)), true, rel)
		}
	}

	if ad := s.agentDir(); ad != "" {
		addCandidate("agent:mcp.json", filepath.Join(ad, "mcp.json"), false, "")
	}
	home := strings.TrimSpace(s.cfg.HomeDir)
	if home == "" && s.cfg.IsolatedRoot == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	if home != "" {
		addCandidate("agent:.pig-roam/mcp.json", filepath.Join(home, ".pig-roam", "mcp.json"), false, "")
		addCandidate("agent:.pi/agent/mcp.json", filepath.Join(home, ".pi", "agent", "mcp.json"), false, "")
		addCandidate("agent:.pi/p4/mcp.json", filepath.Join(home, ".pi", "p4", "mcp.json"), false, "")
	}

	servers := []MCPConfigServerEntry{}
	problems := []MCPConfigProblem{}

	for _, c := range candidates {
		var raw []byte
		var err error
		if c.jailed {
			if wsRoot == nil || resolvedCWD == "" {
				continue
			}
			if verifyErr := verifyNoDotGitAfterSymlinks(resolvedCWD, c.rel); verifyErr != nil {
				continue
			}
			target := filepath.Join(resolvedCWD, filepath.FromSlash(c.rel))
			evalTarget, evalErr := filepath.EvalSymlinks(target)
			if evalErr != nil {
				if os.IsNotExist(evalErr) {
					continue
				}
				problems = append(problems, MCPConfigProblem{Source: c.source, Reason: "path is not accessible"})
				continue
			}
			if !pathWithinDir(evalTarget, resolvedCWD) {
				problems = append(problems, MCPConfigProblem{Source: c.source, Reason: "path escapes workspace root"})
				continue
			}
			f, openErr := wsRoot.Open(c.rel)
			if openErr != nil {
				if os.IsNotExist(openErr) {
					continue
				}
				problems = append(problems, MCPConfigProblem{Source: c.source, Reason: "failed to open config"})
				continue
			}
			info, statErr := f.Stat()
			if statErr != nil || info.IsDir() {
				_ = f.Close()
				continue
			}
			raw, err = io.ReadAll(io.LimitReader(f, maxMCPConfigFileBytes))
			_ = f.Close()
		} else {
			f, openErr := os.Open(c.path)
			if openErr != nil {
				if os.IsNotExist(openErr) {
					continue
				}
				problems = append(problems, MCPConfigProblem{Source: c.source, Reason: "failed to open config"})
				continue
			}
			info, statErr := f.Stat()
			if statErr != nil || info.IsDir() {
				_ = f.Close()
				continue
			}
			raw, err = io.ReadAll(io.LimitReader(f, maxMCPConfigFileBytes))
			_ = f.Close()
		}

		if err != nil {
			problems = append(problems, MCPConfigProblem{Source: c.source, Reason: "failed to read config"})
			continue
		}

		parsedServers, parseErr := parseRedactedMCPConfig(c.source, raw)
		if parseErr != "" {
			problems = append(problems, MCPConfigProblem{Source: c.source, Reason: parseErr})
			continue
		}
		servers = append(servers, parsedServers...)
	}

	return servers, problems
}

func parseRedactedMCPConfig(source string, raw []byte) ([]MCPConfigServerEntry, string) {
	clean := strings.TrimPrefix(strings.TrimSpace(string(raw)), "\xef\xbb\xbf")
	if clean == "" {
		return nil, ""
	}
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(clean), &doc); err != nil {
		return nil, "invalid JSON"
	}
	if len(doc.MCPServers) == 0 {
		return nil, ""
	}

	names := make([]string, 0, len(doc.MCPServers))
	for name := range doc.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]MCPConfigServerEntry, 0, len(names))
	for _, name := range names {
		cfg := doc.MCPServers[name]
		if cfg == nil {
			continue
		}

		enabled := true
		if dis, ok := cfg["disabled"].(bool); ok && dis {
			enabled = false
		}
		if en, ok := cfg["enabled"].(bool); ok && !en {
			enabled = false
		}

		cmd, _ := cfg["command"].(string)
		rawURL, _ := cfg["url"].(string)
		transport := "stdio"
		commandOrURL := ""
		if strings.TrimSpace(rawURL) != "" {
			transport = "http"
			if t, ok := cfg["transport"].(string); ok && strings.TrimSpace(t) != "" {
				transport = strings.TrimSpace(t)
			} else if t, ok := cfg["type"].(string); ok && strings.TrimSpace(t) != "" {
				transport = strings.TrimSpace(t)
			}
			commandOrURL = sanitizeMCPURL(rawURL)
		} else {
			if t, ok := cfg["type"].(string); ok && strings.TrimSpace(t) != "" {
				transport = strings.TrimSpace(t)
			}
			if base := filepath.Base(strings.TrimSpace(cmd)); base != "." && base != string(filepath.Separator) && base != "" {
				commandOrURL = base
			}
		}

		envKeys := []string{}
		if envMap, ok := cfg["env"].(map[string]any); ok {
			for k := range envMap {
				envKeys = append(envKeys, k)
			}
			sort.Strings(envKeys)
		}

		configuredHeaders := []string{}
		if hdrMap, ok := cfg["headers"].(map[string]any); ok {
			for k := range hdrMap {
				configuredHeaders = append(configuredHeaders, k)
			}
			sort.Strings(configuredHeaders)
		}

		out = append(out, MCPConfigServerEntry{
			Name:              name,
			Source:            source,
			Transport:         transport,
			CommandOrUrl:      commandOrURL,
			EnvKeys:           envKeys,
			ConfiguredHeaders: configuredHeaders,
			Enabled:           enabled,
		})
	}
	return out, ""
}

// handleMCPConfig serves read-only GET /api/mcp/config (AudienceOwner).
// All env values, auth headers, and URL credentials are strictly redacted.
func (s *Server) handleMCPConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	cwd := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		cwd = strictDir
	}

	b := s.ensureBatchState()
	b.mcpMu.Lock()
	servers, problems := s.discoverMCPConfig(cwd)
	b.mcpMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"servers":  servers,
		"problems": problems,
		"count":    len(servers),
	})
}
