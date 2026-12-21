package loginimport

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

// ReadShell reads the named variables from the login shell, returning only those set.
// Upstream: apps/p4/plugins/login-import/sources.ts:18.
type ReadShell func(ctx context.Context, names []string) (map[string]string, error)

// SourcesConfig overrides process environment and home directory resolution for
// isolated synthetic tests. When nil/empty, real os.Environ and os.UserHomeDir are used.
type SourcesConfig struct {
	ProcessEnv map[string]string
	HomeDir    string
}

// ReadLogins discovers API key credentials for providerTypes on the server's machine:
// first from the login shell via readShell, then from the server's process env,
// and finally from pi's auth.json (`$PI_CODING_AGENT_DIR` or `~/.pi/agent`).
// Upstream: apps/p4/plugins/login-import/sources.ts:24-39.
func ReadLogins(
	ctx context.Context,
	providerTypes []providers.ProviderTypeID,
	readShell ReadShell,
	cfgs ...SourcesConfig,
) []Candidate {
	var cfg SourcesConfig
	if len(cfgs) > 0 {
		cfg = cfgs[0]
	}
	procEnv := cfg.ProcessEnv
	if procEnv == nil {
		procEnv = currentProcessEnv()
	}
	homeDir := cfg.HomeDir
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}

	variables := make(map[providers.ProviderTypeID][]string, len(providerTypes))
	var allNames []string
	seenNames := make(map[string]struct{})
	for _, pt := range providerTypes {
		vars := APIKeyVariables(string(pt))
		variables[pt] = vars
		for _, v := range vars {
			if _, ok := seenNames[v]; !ok {
				seenNames[v] = struct{}{}
				allNames = append(allNames, v)
			}
		}
	}

	shellVals := readShellSafe(ctx, allNames, readShell)

	var found []Candidate
	for _, values := range []map[string]string{shellVals, procEnv} {
		for _, pt := range providerTypes {
			names := variables[pt]
			for _, name := range names {
				key, ok := values[name]
				if ok && key != "" {
					found = append(found, Candidate{
						ProviderType: pt,
						Source:       FoundSource{Kind: FoundSourceEnv, Variable: name},
						Secret:       key,
						Credential:   apiKeyCredential(key),
					})
					break
				}
			}
		}
	}

	authPath := filepath.Join(resolveAgentDir(procEnv, homeDir), "auth.json")
	found = append(found, readPiLogins(authPath, providerTypes)...)
	return found
}

func readShellSafe(ctx context.Context, names []string, readShell ReadShell) map[string]string {
	if readShell == nil || len(names) == 0 {
		return map[string]string{}
	}
	vals, err := readShell(ctx, names)
	if err != nil || vals == nil {
		return map[string]string{}
	}
	return vals
}

func currentProcessEnv() map[string]string {
	out := make(map[string]string)
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[k] = v
		}
	}
	return out
}

// resolveAgentDir resolves pi's agent directory: `$PI_CODING_AGENT_DIR` when non-empty
// (expanding a leading `~`), else `<home>/.pi/agent`.
// Upstream: apps/p4/plugins/login-import/sources.ts:57-62.
func resolveAgentDir(env map[string]string, homeDir string) string {
	set := env["PI_CODING_AGENT_DIR"]
	if set == "" {
		return filepath.Join(homeDir, ".pi", "agent")
	}
	if set == "~" {
		return homeDir
	}
	if strings.HasPrefix(set, "~/") || strings.HasPrefix(set, "~"+string(filepath.Separator)) {
		return filepath.Join(homeDir, set[2:])
	}
	return set
}

// readPiLogins reads API keys from pi's auth.json for known providerTypes,
// skipping OAuth subscriptions and entries that only reference env vars.
// Upstream: apps/p4/plugins/login-import/sources.ts:69-89.
func readPiLogins(authPath string, providerTypes []providers.ProviderTypeID) []Candidate {
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return nil
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
		return nil
	}

	known := make(map[string]providers.ProviderTypeID, len(providerTypes))
	for _, pt := range providerTypes {
		known[string(pt)] = pt
	}

	var found []Candidate
	// Iterate in providerTypes order for deterministic ordering, then any remaining keys.
	for _, pt := range providerTypes {
		entryRaw, ok := parsed[string(pt)]
		if !ok {
			continue
		}
		var entry struct {
			Type string `json:"type"`
			Key  string `json:"key"`
		}
		if err := json.Unmarshal(entryRaw, &entry); err != nil {
			continue
		}
		if entry.Type != "api_key" || entry.Key == "" {
			continue
		}
		found = append(found, Candidate{
			ProviderType: pt,
			Source:       FoundSource{Kind: FoundSourcePi},
			Secret:       entry.Key,
			Credential:   apiKeyCredential(entry.Key),
		})
	}
	return found
}

func apiKeyCredential(key string) *delta.JsonObject {
	return delta.JsonObjectOf("type", "api_key", "key", key)
}
