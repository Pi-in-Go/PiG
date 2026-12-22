package server

import (
	"net/http"
	"os"
	"strings"
)

// DetectedProviderEnv describes whether a standard provider API key environment variable is set.
// Secret values, prefixes, lengths, and hashes are never inspected beyond presence or returned.
type DetectedProviderEnv struct {
	Provider   string `json:"provider"`
	EnvVar     string `json:"envVar"`
	Configured bool   `json:"configured"`
}

var standardProviderEnvVars = []struct {
	provider string
	envVar   string
}{
	{provider: "anthropic", envVar: "ANTHROPIC_API_KEY"},
	{provider: "openai", envVar: "OPENAI_API_KEY"},
	{provider: "gemini", envVar: "GEMINI_API_KEY"},
	{provider: "openrouter", envVar: "OPENROUTER_API_KEY"},
	{provider: "deepseek", envVar: "DEEPSEEK_API_KEY"},
	{provider: "xai", envVar: "XAI_API_KEY"},
	{provider: "groq", envVar: "GROQ_API_KEY"},
	{provider: "mistral", envVar: "MISTRAL_API_KEY"},
}

// DetectProviderEnvPresence returns boolean presence for each standard provider env var.
func DetectProviderEnvPresence() []DetectedProviderEnv {
	out := make([]DetectedProviderEnv, 0, len(standardProviderEnvVars))
	for _, spec := range standardProviderEnvVars {
		configured := strings.TrimSpace(os.Getenv(spec.envVar)) != ""
		out = append(out, DetectedProviderEnv{
			Provider:   spec.provider,
			EnvVar:     spec.envVar,
			Configured: configured,
		})
	}
	return out
}

// handleProvidersDetected serves read-only GET /api/providers/detected (AudienceOwner).
func (s *Server) handleProvidersDetected(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	detected := DetectProviderEnvPresence()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": detected,
	})
}
