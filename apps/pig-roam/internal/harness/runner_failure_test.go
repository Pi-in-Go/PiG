// SPDX-License-Identifier: MIT

package harness

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

func runScript(t *testing.T, script string, req RunRequest) ([]StreamEvent, error) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the fake agent is a shell script")
	}
	req.BinaryPath, req.HarnessID, req.Prompt = filepath.Join(t.TempDir(), "pig"), "pig", "hello"
	if err := os.WriteFile(req.BinaryPath, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	var events []StreamEvent
	err := NewRunner().Run(context.Background(), req, func(ev StreamEvent) { events = append(events, ev) })
	return events, err
}

func errorsOf(events []StreamEvent) string {
	var out []string
	for _, ev := range events {
		if ev.Type == "error" {
			out = append(out, ev.Error)
		}
	}
	return strings.Join(out, "|")
}

// pig exits 0 when the provider refuses the request: only the last answer says so.
func TestRunReportsAFailedModel(t *testing.T) {
	const failed = `echo '{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"400 bad request"}}'` + "\n"
	const worked = `echo '{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"stop"}}'` + "\n"
	const user = `echo '{"type":"message_end","message":{"role":"user","content":"x"}}'` + "\n"
	for name, tc := range map[string]struct{ script, want string }{
		"failed":             {failed, "400 bad request"},
		"failed, then input": {failed + user, "400 bad request"},
		"a retry worked":     {failed + worked, ""},
		"worked":             {worked, ""},
	} {
		t.Run(name, func(t *testing.T) {
			events, err := runScript(t, tc.script, RunRequest{})
			if got := errorsOf(events); got != tc.want || (err != nil) != (tc.want != "") {
				t.Fatalf("errors %q (%v), want %q", got, err, tc.want)
			}
			if last := events[len(events)-1]; last.Type != "done" || (last.Error != "") != (tc.want != "") {
				t.Fatalf("last event %+v", last)
			}
		})
	}
}

func TestRunGivesTheReasonAnAgentDidNotStart(t *testing.T) {
	events, _ := runScript(t, "echo 'Model not found' >&2\nexit 1\n", RunRequest{})
	if got := errorsOf(events); got != "Model not found (exit status 1)" {
		t.Fatalf("error %q", got)
	}
}

func TestRunLeavesOutToolsThatAreOff(t *testing.T) {
	const args = `printf '{"type":"text_delta","delta":"%s"}\n' "$*"`
	for want, off := range map[string][]string{
		"--no-mcp --exclude-tools write,bash": {"write", "bash", MCPTools},
		"":                                    nil,
	} {
		events, err := runScript(t, args, RunRequest{ToolsOff: off})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, ev := range events {
			got += ev.Text
		}
		if !strings.Contains(got, want) || (want == "" && strings.Contains(got, "tools")) {
			t.Fatalf("arguments %q, want %q", got, want)
		}
	}
}

func TestRunIsolatesUserCLIExtensionsByDefault(t *testing.T) {
	const argsScript = `printf '{"type":"text_delta","delta":"%s"}\n' "$*"`

	t.Run("default omits user CLI extensions via --no-extensions", func(t *testing.T) {
		events, err := runScript(t, argsScript, RunRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, ev := range events {
			got += ev.Text
		}
		if !strings.Contains(got, "--no-extensions") {
			t.Fatalf("default pig harness args %q missing --no-extensions", got)
		}
		if strings.Count(got, "--no-extensions") != 1 {
			t.Fatalf("default pig harness args %q duplicated --no-extensions", got)
		}
	})

	t.Run("explicit opt-in omits --no-extensions", func(t *testing.T) {
		events, err := runScript(t, argsScript, RunRequest{AllowUserCLIExtensions: true})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, ev := range events {
			got += ev.Text
		}
		if strings.Contains(got, "--no-extensions") {
			t.Fatalf("opt-in pig harness args %q unexpectedly contained --no-extensions", got)
		}
	})

	t.Run("does not duplicate --no-extensions already in ExtraArgs", func(t *testing.T) {
		events, err := runScript(t, argsScript, RunRequest{ExtraArgs: []string{"--no-extensions"}})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, ev := range events {
			got += ev.Text
		}
		if strings.Count(got, "--no-extensions") != 1 {
			t.Fatalf("pig harness args %q should contain --no-extensions once", got)
		}
	})

	t.Run("non-PiG harness binary does not receive --no-extensions", func(t *testing.T) {
		if goruntime.GOOS == "windows" {
			t.Skip("the fake agent is a shell script")
		}
		bin := filepath.Join(t.TempDir(), "custom-agent")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+argsScript+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		var got string
		err := NewRunner().Run(context.Background(), RunRequest{
			HarnessID:  "custom-agent",
			BinaryPath: bin,
			Prompt:     "hello",
		}, func(ev StreamEvent) { got += ev.Text })
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "--no-extensions") {
			t.Fatalf("non-PiG harness args %q unexpectedly contained --no-extensions", got)
		}
	})
}

func TestInspectUserCLIExtensions(t *testing.T) {
	agentDir := t.TempDir()
	extDir := filepath.Join(agentDir, "extensions")
	if err := os.MkdirAll(extDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pig-fold.ts", "alpha-ext", ".hidden"} {
		p := filepath.Join(extDir, name)
		if err := os.WriteFile(p, []byte("// ext\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	isolated := InspectUserCLIExtensions(agentDir, false)
	if isolated.AllowUserCLIExtensions || !isolated.Isolated {
		t.Fatalf("default diagnostics = %+v, want isolated=true allow=false", isolated)
	}
	if len(isolated.ActiveExtensions) != 0 {
		t.Fatalf("isolated diagnostics should not report active extensions, got %+v", isolated.ActiveExtensions)
	}

	optedIn := InspectUserCLIExtensions(agentDir, true)
	if !optedIn.AllowUserCLIExtensions || optedIn.Isolated {
		t.Fatalf("opt-in diagnostics = %+v, want isolated=false allow=true", optedIn)
	}
	if optedIn.ExtensionsDir != extDir {
		t.Fatalf("extensionsDir = %q, want %q", optedIn.ExtensionsDir, extDir)
	}
	if len(optedIn.ActiveExtensions) != 2 || optedIn.ActiveExtensions[0] != "alpha-ext" || optedIn.ActiveExtensions[1] != "pig-fold.ts" {
		t.Fatalf("activeExtensions = %+v, want [alpha-ext pig-fold.ts]", optedIn.ActiveExtensions)
	}
}
