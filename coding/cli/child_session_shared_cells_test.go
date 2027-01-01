//go:build !pig_strip_node_extensions

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// childCellProbe is one child extension instance's session_start record.
type childCellProbe struct {
	PID      int    `json:"pid"`
	Instance string `json:"instance"`
	CWD      string `json:"cwd"`
}

// Child sessions created in one process join the process's cell registry: children share one extension process per cell across working directories, while each child keeps its own extension instance and logical cwd, and a nil registry keeps a fresh process for every child. pig additive (D671).
func TestChildSessionsShareExtensionCellsAcrossCwd(t *testing.T) {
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

	probeLog := filepath.Join(root, "probes.log")
	extSrc := fmt.Sprintf(`import { appendFileSync } from "node:fs";
import { randomBytes } from "node:crypto";
export default function (pi) {
  const instance = randomBytes(8).toString("hex");
  pi.on("session_start", async (_event, ctx) => {
    appendFileSync(%s, JSON.stringify({ pid: process.pid, instance, cwd: ctx.cwd }) + "\n");
  });
}
`, strconv.Quote(probeLog))
	if err := os.WriteFile(filepath.Join(extDir, "probe.js"), []byte(extSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	readProbes := func() []childCellProbe {
		t.Helper()
		raw, err := os.ReadFile(probeLog)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			t.Fatalf("read probe log: %v", err)
		}
		var probes []childCellProbe
		for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
			if line == "" {
				continue
			}
			var probe childCellProbe
			if err := json.Unmarshal([]byte(line), &probe); err != nil {
				t.Fatalf("decode probe line %q: %v", line, err)
			}
			if probe.PID <= 0 || probe.Instance == "" || probe.CWD == "" {
				t.Fatalf("incomplete probe line %q", line)
			}
			probes = append(probes, probe)
		}
		return probes
	}
	waitProbes := func(want int) []childCellProbe {
		t.Helper()
		deadline := time.Now().Add(testbudget.Wait(t))
		for {
			probes := readProbes()
			if len(probes) >= want {
				return probes
			}
			if time.Now().After(deadline) {
				t.Fatalf("probe log has %d entries, want %d", len(probes), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	samePath := func(left, right string) bool {
		t.Helper()
		left, right = filepath.Clean(left), filepath.Clean(right)
		if left == right || (runtime.GOOS == "windows" && strings.EqualFold(left, right)) {
			return true
		}
		leftInfo, leftErr := os.Stat(left)
		rightInfo, rightErr := os.Stat(right)
		return leftErr == nil && rightErr == nil && os.SameFile(leftInfo, rightInfo)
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
		if err := child.BindExtensions(context.Background()); err != nil {
			t.Fatalf("child BindExtensions: %v", err)
		}
		return child
	}

	first := newChild(subprocess.ChildSessionRequest{InMemory: true}, registry)
	if len(first.services.ResourceLoader().GetExtensions().Extensions) == 0 {
		t.Fatalf("child loaded no extensions: %+v", first.services.ResourceLoader().GetExtensions().Errors)
	}
	probes := waitProbes(1)
	if !samePath(probes[0].CWD, cwd) {
		t.Fatalf("first child cwd = %q, want %q", probes[0].CWD, cwd)
	}
	sharedPID := probes[0].PID

	newChild(subprocess.ChildSessionRequest{InMemory: true}, registry)
	probes = waitProbes(2)
	if probes[1].PID != sharedPID {
		t.Fatalf("pids after the second same-cwd child = %d, want shared %d", probes[1].PID, sharedPID)
	}
	if probes[1].Instance == probes[0].Instance {
		t.Fatalf("same-cwd children share extension instance %q, want independent instances", probes[1].Instance)
	}
	if !samePath(probes[1].CWD, cwd) {
		t.Fatalf("second child cwd = %q, want %q", probes[1].CWD, cwd)
	}

	newChild(subprocess.ChildSessionRequest{InMemory: true, Cwd: other}, registry)
	probes = waitProbes(3)
	if probes[2].PID != sharedPID {
		t.Fatalf("pid after a child in another cwd = %d, want shared %d: cwd must not split the cell process", probes[2].PID, sharedPID)
	}
	if probes[2].Instance == probes[0].Instance || probes[2].Instance == probes[1].Instance {
		t.Fatalf("different-cwd child shares extension instance %q, want a fresh instance", probes[2].Instance)
	}
	if !samePath(probes[2].CWD, other) {
		t.Fatalf("different-cwd child ctx.cwd = %q, want %q", probes[2].CWD, other)
	}

	newChild(subprocess.ChildSessionRequest{InMemory: true}, nil)
	probes = waitProbes(4)
	if probes[3].PID == sharedPID {
		t.Fatalf("pid after a child with a nil registry = %d, want its own process beside shared %d", probes[3].PID, sharedPID)
	}
	if probes[3].Instance == probes[0].Instance || probes[3].Instance == probes[1].Instance || probes[3].Instance == probes[2].Instance {
		t.Fatalf("nil-registry child shares extension instance %q, want a fresh instance", probes[3].Instance)
	}
	if !samePath(probes[3].CWD, cwd) {
		t.Fatalf("nil-registry child ctx.cwd = %q, want %q", probes[3].CWD, cwd)
	}
}
