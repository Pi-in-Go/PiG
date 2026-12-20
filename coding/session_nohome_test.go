package coding

import (
	"path/filepath"
	"testing"

	icodingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
)

func TestNewSessionWithExplicitManagerWithoutHome(t *testing.T) {
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "PIG_HOME", "PIG_CODING_AGENT_DIR", "PI_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(key, "")
	}

	root := t.TempDir()
	cwd := filepath.Join(root, "work")
	agentDir := filepath.Join(root, "agent")
	sm := icodingagent.NewSessionManagerWithAgentDir(cwd, "", agentDir)

	svcs, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{
		CWD:      cwd,
		AgentDir: agentDir,
	})
	if err != nil {
		t.Fatalf("CreateAgentSessionServices: %v", err)
	}
	t.Cleanup(svcs.Close)
	inner, err := sm.Create("", "")
	if err != nil {
		t.Fatalf("SessionManager.Create: %v", err)
	}
	sess, err := NewSession(svcs, SessionOptions{
		Model:          fakeModel(),
		SessionManager: inner,
	})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
}
