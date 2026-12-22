package codingagent

import (
	"path/filepath"
	"strings"
	"testing"
)

func clearConfigRootEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "PIG_HOME", "PIG_CODING_AGENT_DIR", "PI_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(key, "")
	}
}

func TestNewSessionManagerWithAgentDirWithoutHome(t *testing.T) {
	clearConfigRootEnv(t)

	cwd := filepath.Join(t.TempDir(), "work")
	agentDir := filepath.Join(t.TempDir(), "agent")

	sm := NewSessionManagerWithAgentDir(cwd, "", agentDir)
	wantPrefix := filepath.Join(agentDir, "sessions") + string(filepath.Separator)
	if !strings.HasPrefix(sm.sessionDir, wantPrefix) {
		t.Fatalf("sessionDir = %q, want prefix %q", sm.sessionDir, wantPrefix)
	}
	if sm.customSessionDir != "" {
		t.Fatalf("customSessionDir = %q, want empty", sm.customSessionDir)
	}

	customDir := filepath.Join(t.TempDir(), "custom")
	smCustom := NewSessionManagerWithAgentDir(cwd, customDir, agentDir)
	if smCustom.sessionDir != customDir {
		t.Fatalf("custom sessionDir = %q, want %q", smCustom.sessionDir, customDir)
	}
	if smCustom.customSessionDir == "" {
		t.Fatalf("customSessionDir = empty, want non-empty for custom dir")
	}
}
