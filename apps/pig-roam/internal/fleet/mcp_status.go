// SPDX-License-Identifier: MIT

package fleet

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// mcpCheckTimeout ends a check whose servers do not answer.
const mcpCheckTimeout = 45 * time.Second

// MCPReport is what pig says about one MCP server it is configured with.
type MCPReport struct {
	Name   string   `json:"name"`
	Scope  string   `json:"scope"`  // global, project
	Source string   `json:"source"` // the mcp.json that defines it
	State  string   `json:"state"`  // connected, needs-auth, failed, disabled
	Tools  []string `json:"tools"`
	Error  string   `json:"error"`
}

// CheckMCP has pig connect to the MCP servers a chat in dir gets, as it does for a chat, and says how that went. pig
// itself leaves out the servers of a folder that is not trusted.
func CheckMCP(ctx context.Context, dir, agentDir string, binDirs ...string) ([]MCPReport, error) {
	bin := findPigBinary(binDirs...)
	if bin == "" {
		return nil, errors.New("pig is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, mcpCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "mcp", "list", "--json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PIG_CODING_AGENT_DIR="+agentDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	defer configureFleetProcessGroup(cmd, defaultFleetKillGrace)()
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("check MCP servers: %w", ctx.Err())
	}
	// pig exits with 1 when a server fails, and still reports every one.
	var report struct {
		Servers []MCPReport `json:"servers"`
	}
	if jsonErr := json.Unmarshal(out, &report); jsonErr != nil {
		return nil, fmt.Errorf("check MCP servers: %s", cmp.Or(strings.TrimSpace(stderr.String()), fmt.Sprint(errors.Join(err, jsonErr))))
	}
	return report.Servers, nil
}
