package mcpext

import (
	"context"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

type raceTestHost struct{}

func (raceTestHost) RegisterTool(extension.ToolDefinition)                        {}
func (raceTestHost) RegisterTools([]extension.ToolDefinition)                     {}
func (raceTestHost) GetAllTools() []extension.ToolInfo                            { return nil }
func (raceTestHost) GetActiveTools() []string                                     { return nil }
func (raceTestHost) SetActiveTools([]string)                                      {}
func (raceTestHost) GetMcpServers() []extension.RegisteredMcpServer               { return nil }
func (raceTestHost) RegisterPendingNamespace(extension.ToolNamespace, *extension.PendingNamespaceReady) {
}
func (raceTestHost) GetPendingNamespaces() []extension.PendingNamespace           { return nil }

func TestServerEntryRace(t *testing.T) {
	disabled := false
	ext := New(raceTestHost{}, Options{
		ConfigDirName: ".pig",
		AgentDir:      t.TempDir(),
		LogPath:       t.TempDir() + "/mcp.log",
		UpdateConfig:  func(McpServerEntry, McpServerConfigPatch) error { return nil },
	})
	s := &server{
		entry: McpServerEntry{
			Name:   "race-srv",
			Scope:  "global",
			Source: "test.json",
			Config: extension.McpServerConfig{
				Command:  "true",
				Enabled:  &disabled,
				Exposure: extension.McpExposureDeferred,
			},
		},
	}
	ext.mu.Lock()
	ext.servers = []*server{s}
	ext.mu.Unlock()
	defer ext.SessionShutdown()

	ec := EventContext{Context: context.Background()}
	exposures := []extension.McpExposure{
		extension.McpExposureDeferred,
		extension.McpExposureDirect,
		extension.McpExposureCodemode,
	}

	var wg sync.WaitGroup
	// Writers: mutate s.entry via saveConfig (through SetEnabled / SetExposure).
	wg.Go(func() {
		for i := range 200 {
			ext.SetEnabled(ec, "race-srv", i%2 == 0)
			ext.SetExposure("race-srv", exposures[i%len(exposures)])
		}
	})
	// Readers: exercise FormatStatus, DescribeState, serversMenu, serverMenu, reportProblems.
	wg.Go(func() {
		for range 200 {
			_ = ext.FormatStatus()
			_ = ext.DescribeState("race-srv", true)
			_ = ext.serversMenu()
			_ = ext.serverMenu("race-srv")
			ext.reportProblems(ec, nil)
		}
	})
	wg.Wait()
}
