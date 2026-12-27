package tools

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
)

func TestDeltaToolsCustomLimitsAndSubjects(t *testing.T) {
	t.Run("read respects custom maxLines and maxBytes", func(t *testing.T) {
		executionEnv := createEnv(t)
		writeText(t, executionEnv, "lines.txt", "a\nb\nc\nd\ne\n")
		maxLines := 2
		maxBytes := 2048
		tool := CreateReadTool(&ReadToolOptions{MaxLines: &maxLines, MaxBytes: &maxBytes})
		if !strings.Contains(tool.Description, "2 lines or 2KB") {
			t.Fatalf("description = %q", tool.Description)
		}
		if tool.OutputLimits == nil || tool.OutputLimits.MaxLines == nil || *tool.OutputLimits.MaxLines != 2 || *tool.OutputLimits.MaxBytes != 2048 {
			t.Fatalf("outputLimits = %+v", tool.OutputLimits)
		}
		result := mustRun(t, tool, map[string]any{"path": "lines.txt"}, executionEnv)
		if got := textOutput(result.ToolExecutionResult); got != "a\nb" {
			t.Fatalf("output = %q, want %q", got, "a\nb")
		}
	})

	t.Run("write and edit declare path subject", func(t *testing.T) {
		for _, tool := range []*durable.ToolRegistration{CreateWriteTool(), CreateEditTool()} {
			if tool.Subject == nil {
				t.Fatalf("%s has nil Subject", tool.Name)
			}
			subject, err := tool.Subject(map[string]any{"path": "dir/file.go", "content": "big"}, nil)
			if err != nil {
				t.Fatalf("%s subject error: %v", tool.Name, err)
			}
			if got := subject.Value("path"); got != "dir/file.go" {
				t.Fatalf("%s subject path = %v, want dir/file.go", tool.Name, got)
			}
		}
	})

	t.Run("bash custom limits and timeoutMessage with exited info", func(t *testing.T) {
		maxLines := 10
		maxBytes := 4096
		tool := CreateBashTool(&BashToolOptions{ShellOutputOptions: ShellOutputOptions{MaxLines: &maxLines, MaxBytes: &maxBytes}})
		if !strings.Contains(tool.Description, "last 10 lines or 4KB") {
			t.Fatalf("description = %q", tool.Description)
		}
		timeout := 5.0
		got := timeoutMessage(&timeout, &env.ExecutionExited{ExitCode: 2, AfterMs: 1240})
		want := "Command timed out after 5 seconds. The shell exited with code 2 after 1.2 seconds, but background processes it started kept writing output until the timeout."
		if got != want {
			t.Fatalf("timeoutMessage = %q\nwant %q", got, want)
		}
	})

	t.Run("file URL variants in resolveReadToolPath", func(t *testing.T) {
		executionEnv := createEnv(t)
		writeText(t, executionEnv, "a b.txt", "ok")
		target := filepath.ToSlash(filepath.Join(executionEnv.Cwd(), "a\u00a0b.txt"))
		if !strings.HasPrefix(target, "/") {
			target = "/" + target
		}
		href := "file://" + strings.ReplaceAll(target, "\u00a0", "%C2%A0")
		got, err := ResolveReadToolPath(context.Background(), executionEnv, href)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(executionEnv.Cwd(), "a b.txt"); got.AbsolutePath != want {
			t.Fatalf("resolved = %+v, want %q", got, want)
		}
	})

	t.Run("createCodingTools forwards maxLines and maxBytes to read and bash", func(t *testing.T) {
		maxLines := 50
		maxBytes := 8192
		ext := CreateCodingTools(&ReadToolOptions{MaxLines: &maxLines, MaxBytes: &maxBytes})
		for _, tool := range ext.Tools {
			if tool.Name == "read" || tool.Name == "bash" {
				if tool.OutputLimits == nil || *tool.OutputLimits.MaxLines != 50 || *tool.OutputLimits.MaxBytes != 8192 {
					t.Fatalf("%s outputLimits = %+v", tool.Name, tool.OutputLimits)
				}
			}
		}
	})
}
