package server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProvidersDetectedNeverLeaksSecrets(t *testing.T) {
	const (
		anthropicSecret = "sk-ant-never-leak-token-alpha-9911"
		openaiSecret    = "sk-proj-never-leak-token-beta-4422"
		geminiSecret    = "AIzaSyNeverLeakTokenGamma7733"
	)
	for _, env := range []string{
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY",
		"DEEPSEEK_API_KEY", "XAI_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY",
	} {
		t.Setenv(env, "")
	}
	t.Setenv("ANTHROPIC_API_KEY", anthropicSecret)
	t.Setenv("OPENAI_API_KEY", openaiSecret)
	t.Setenv("GEMINI_API_KEY", geminiSecret)
	t.Setenv("GROQ_API_KEY", "   ") // whitespace-only must report configured: false

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// Capture standard logger output during request handling to verify nothing logs secret values.
	var logBuf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevOut)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/detected", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers/detected = %d, body=%s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	rawLogs := logBuf.String()
	for _, forbidden := range []string{
		anthropicSecret, openaiSecret, geminiSecret,
		"sk-ant", "sk-proj", "AIzaSy", "9911", "4422", "7733", "never-leak",
	} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("response leaked secret substring %q: %s", forbidden, rawBody)
		}
		if strings.Contains(rawLogs, forbidden) {
			t.Fatalf("logs leaked secret substring %q: %s", forbidden, rawLogs)
		}
	}

	var parsed struct {
		Providers []map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(parsed.Providers) != 8 {
		t.Fatalf("expected 8 providers, got %d (%s)", len(parsed.Providers), rawBody)
	}
	byEnv := make(map[string]bool)
	for _, item := range parsed.Providers {
		if len(item) != 3 {
			t.Fatalf("expected strictly {provider, envVar, configured}, got keys %+v", item)
		}
		envVar, _ := item["envVar"].(string)
		cfg, ok := item["configured"].(bool)
		if !ok {
			t.Fatalf("configured must be boolean, got %+v", item)
		}
		byEnv[envVar] = cfg
	}
	for _, env := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY"} {
		if !byEnv[env] {
			t.Fatalf("expected %s configured=true, got %+v", env, byEnv)
		}
	}
	for _, env := range []string{"OPENROUTER_API_KEY", "DEEPSEEK_API_KEY", "XAI_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY"} {
		if byEnv[env] {
			t.Fatalf("expected %s configured=false, got %+v", env, byEnv)
		}
	}

	// Non-GET refused (405), foreign Origin refused (403), and remote unauthenticated refused (401 AudienceOwner).
	recPost := httptest.NewRecorder()
	reqPost := newLoopbackRequest(http.MethodPost, "/api/providers/detected", nil)
	reqPost.Header.Set("Origin", "http://127.0.0.1:8799")
	h.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/providers/detected = %d, want 405", recPost.Code)
	}

	recForeign := httptest.NewRecorder()
	reqForeign := newLoopbackRequest(http.MethodGet, "/api/providers/detected", nil)
	reqForeign.Header.Set("Origin", "https://evil.example")
	h.ServeHTTP(recForeign, reqForeign)
	if recForeign.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin GET /api/providers/detected = %d, want 403", recForeign.Code)
	}

	recRemote := httptest.NewRecorder()
	reqRemote := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/providers/detected", nil)
	reqRemote.RemoteAddr = "198.51.100.10:50000"
	h.ServeHTTP(recRemote, reqRemote)
	if recRemote.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/providers/detected = %d, want 401", recRemote.Code)
	}
}
