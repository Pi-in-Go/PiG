package tools

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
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

type callerToolsAPI struct {
	*fakeAPI
}

func (a *callerToolsAPI) Caller() durable.ToolCaller { return durable.CallerTools }

func (a *callerToolsAPI) RetainedOutput() (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	joined := strings.Join(a.output, "")
	if a.window == nil {
		return joined, false
	}
	truncated := len(joined) > a.window.MaxBytes || strings.Count(joined, "\n")+1 > a.window.MaxLines
	return joined, truncated
}

// Ports packages/durable/test/harness-structured-output.test.ts (v1.12.0):
// describe("shell output for programs").
func TestShellOutputForPrograms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses cat")
	}
	const mib = 1024 * 1024

	catProgram := func(t *testing.T, content []byte, tool *durable.ToolRegistration) durable.JsonObject {
		t.Helper()
		executionEnv := createEnv(t)
		if err := os.WriteFile(filepath.Join(executionEnv.Cwd(), "file"), content, 0o600); err != nil {
			t.Fatal(err)
		}
		var win *env.ShellOutputWindow
		if tool.OutputLimits != nil && tool.OutputLimits.MaxBytes != nil && tool.OutputLimits.MaxLines != nil {
			win = &env.ShellOutputWindow{MaxBytes: *tool.OutputLimits.MaxBytes, MaxLines: *tool.OutputLimits.MaxLines}
		}
		api := &callerToolsAPI{fakeAPI: &fakeAPI{env: executionEnv, window: win}}
		res, err := tool.Execute(context.Background(), map[string]any{"command": "cat file"}, api)
		if err != nil {
			t.Fatalf("bash execute: %v", err)
		}
		structured, ok := res.StructuredOutput.(durable.JsonObject)
		if !ok || structured == nil {
			t.Fatalf("structuredOutput = %T %+v, want durable.JsonObject", res.StructuredOutput, res.StructuredOutput)
		}
		if p, ok := structured.Value("fullOutputPath").(string); ok && p != "" {
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(p)) })
		}
		return structured
	}

	t.Run("gives a program the whole output past the model's limits, up to 1 MiB", func(t *testing.T) {
		oneLine := "HEAD" + strings.Repeat("A", mib-4)
		got := catProgram(t, []byte(oneLine), CreateBashTool(nil))
		if got.Value("output") != oneLine || got.Value("truncated") != false || got.Value("exitCode") != 0 && got.Value("exitCode") != float64(0) {
			t.Fatalf("oneLine truncated=%v exitCode=%v (%T) len=%d", got.Value("truncated"), got.Value("exitCode"), got.Value("exitCode"), len(got.Value("output").(string)))
		}
		if p, ok := got.Value("fullOutputPath").(string); !ok || p == "" {
			t.Fatalf("fullOutputPath = %v, want non-empty string", got.Value("fullOutputPath"))
		}
		lines := strings.Repeat("x\n", 3000)
		gotLines := catProgram(t, []byte(lines), CreateBashTool(nil))
		if gotLines.Value("output") != lines || gotLines.Value("truncated") != false {
			t.Fatalf("lines truncated=%v len=%d", gotLines.Value("truncated"), len(gotLines.Value("output").(string)))
		}
	})

	t.Run("gives a program no less than the model's limit when that is higher", func(t *testing.T) {
		maxBytes := 3 * mib
		maxLines := 1
		tool := CreateBashTool(&BashToolOptions{ShellOutputOptions: ShellOutputOptions{MaxBytes: &maxBytes, MaxLines: &maxLines}})
		content := "x\n" + strings.Repeat("A", 2*mib)
		got := catProgram(t, []byte(content), tool)
		if got.Value("output") != content || got.Value("truncated") != false {
			t.Fatalf("higher model limit: truncated=%v len=%d", got.Value("truncated"), len(got.Value("output").(string)))
		}
	})

	t.Run("keeps both ends of longer output, cut between characters, and counts what it left out", func(t *testing.T) {
		content := "a" + strings.Repeat("€", mib/2)
		got := catProgram(t, []byte(content), CreateBashTool(nil))
		if got.Value("truncated") != true {
			t.Fatalf("truncated = %v, want true", got.Value("truncated"))
		}
		out := got.Value("output").(string)
		re := regexp.MustCompile(`^(a€+)\n\n\[\.\.\. (\d+) bytes omitted \.\.\.\]\n\n(€+)$`)
		m := re.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("output did not match head/omitted/tail pattern: head=%q tail=%q", out[:min(40, len(out))], out[max(0, len(out)-40):])
		}
		omitted, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		kept := len(m[1]) + len(m[3])
		uncounted := len(content) - kept - omitted
		if uncounted < 0 || uncounted > 3 {
			t.Fatalf("uncounted = %d, want in [0, 3]", uncounted)
		}
		if kept <= mib-6 || kept > mib {
			t.Fatalf("kept = %d, want in (%d, %d]", kept, mib-6, mib)
		}
	})

	t.Run("keeps both ends of output that is not UTF-8", func(t *testing.T) {
		got := catProgram(t, bytes.Repeat([]byte{0x80}, mib+10), CreateBashTool(nil))
		out := got.Value("output").(string)
		if len(out) <= mib-10 {
			t.Fatalf("len(out) = %d, want > %d", len(out), mib-10)
		}
	})

	t.Run("sanitizes it like the retained output", func(t *testing.T) {
		got := catProgram(t, []byte("\x1b[31mred\x1b[0m\r\n"+strings.Repeat("x\n", 3000)), CreateBashTool(nil))
		out := got.Value("output").(string)
		if !strings.HasPrefix(out, "red\nx\n") {
			t.Fatalf("sanitized prefix = %q, want red\\nx\\n", out[:min(20, len(out))])
		}
	})
}
