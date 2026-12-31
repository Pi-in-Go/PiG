//go:build !pig_strip_node_extensions

package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
)

// Child sessions created in one process join the process's cell registry: two children with the same cwd share one extension process, a child with another cwd starts its own, and a nil registry keeps a fresh process for every child. pig additive (D671).
func TestChildSessionsShareExtensionCellsByCwd(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	other := filepath.Join(root, "other")
	agentDir := filepath.Join(root, "agent")
	extDir := filepath.Join(agentDir, "extensions")
	for _, dir := range []string{cwd, other, extDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("PIG_HOME", filepath.Join(root, "home"))
	t.Setenv("PI_HOME", filepath.Join(root, "pi-home"))
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	pidLog := filepath.Join(root, "pids.log")
	extSrc := fmt.Sprintf("import { appendFileSync } from \"node:fs\";\nexport default function () { appendFileSync(%s, String(process.pid) + \"\\n\"); }\n", strconv.Quote(pidLog))
	if err := os.WriteFile(filepath.Join(extDir, "probe.js"), []byte(extSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	readPIDs := func() []int {
		t.Helper()
		raw, err := os.ReadFile(pidLog)
		if err != nil {
			t.Fatalf("read pid log: %v", err)
		}
		var pids []int
		for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
			if line == "" {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || pid <= 0 {
				t.Fatalf("invalid pid line %q (%v)", line, err)
			}
			pids = append(pids, pid)
		}
		return pids
	}

	trusted := true
	parent, err := coding.CreateAgentSessionServices(coding.CreateAgentSessionServicesOptions{
		CWD:            cwd,
		AgentDir:       agentDir,
		ProjectTrusted: &trusted,
	})
	if err != nil {
		t.Fatalf("CreateAgentSessionServices: %v", err)
	}
	t.Cleanup(parent.Close)

	registry := subprocess.NewCellRegistry()
	t.Cleanup(registry.Close)

	newChild := func(request subprocess.ChildSessionRequest, cells *subprocess.CellRegistry) *childSession {
		t.Helper()
		handle, err := newChildSession(context.Background(), parent, request, cells)
		if err != nil {
			t.Fatalf("newChildSession: %v", err)
		}
		child := handle.(*childSession)
		t.Cleanup(child.Close)
		return child
	}

	first := newChild(subprocess.ChildSessionRequest{InMemory: true}, registry)
	if len(first.services.ResourceLoader().GetExtensions().Extensions) == 0 {
		t.Fatalf("child loaded no extensions: %+v", first.services.ResourceLoader().GetExtensions().Errors)
	}
	pids := readPIDs()
	if len(pids) != 1 {
		t.Fatalf("pids after the first child = %v, want one", pids)
	}
	sharedPID := pids[0]

	newChild(subprocess.ChildSessionRequest{InMemory: true}, registry)
	pids = readPIDs()
	if len(pids) != 2 || pids[1] != sharedPID {
		t.Fatalf("pids after the second same-cwd child = %v, want two lines with pid %d", pids, sharedPID)
	}

	newChild(subprocess.ChildSessionRequest{InMemory: true, Cwd: other}, registry)
	pids = readPIDs()
	if len(pids) != 3 || pids[2] == sharedPID {
		t.Fatalf("pids after a child in another cwd = %v, want a new process beside %d", pids, sharedPID)
	}

	newChild(subprocess.ChildSessionRequest{InMemory: true}, nil)
	pids = readPIDs()
	if len(pids) != 4 || pids[3] == sharedPID || pids[3] == pids[2] {
		t.Fatalf("pids after a child with a nil registry = %v, want its own process beside %d and %d", pids, sharedPID, pids[2])
	}
}
