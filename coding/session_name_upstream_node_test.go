//go:build !pig_strip_node_extensions

package coding

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// Pi runs the first listener inside setSessionName, even when another extension registered it (agent-session.ts:4193-4197, runner.ts:1109-1136). Packed extensions share the JS thread but not the socket on which the setter waits.
func TestSessionNameNotificationPackedCommand(t *testing.T) {
	root := t.TempDir()
	trace := filepath.Join(root, "trace")
	var configs []subprocess.ExtConfig
	for _, fixture := range []struct{ name, body string }{
		{"setter", `pi.registerCommand("session-name", { async handler(name) {
  pi.setSessionName(name);
  record("returned:" + pi.getSessionName());
} });`},
		{"observer", `pi.onLoaded(() => {});
pi.on("session_info_changed", event => {
  record("event:" + event.name + ":" + pi.getSessionName());
  if (event.name === "pending") return new Promise(() => {});
  if (event.name === "outer") {
    pi.setSessionName("inner");
    record("resumed:" + pi.getSessionName());
  }
  if (event.name === "failed") {
    pi.appendEntry("observer", { name: event.name });
    throw new Error("observer failed");
  }
});`},
	} {
		path := filepath.Join(root, fixture.name+".mjs")
		source := fmt.Sprintf(`import { appendFileSync } from "node:fs";
export default function(pi) {
  const engine = process.versions.bun ? "bun@" + process.versions.bun : "node@" + process.versions.node;
  const record = line => appendFileSync(%q, engine + ":" + process.pid + " " + line + "\n");
  %s
}`, trace, fixture.body)
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		configs = append(configs, subprocess.ExtConfig{Name: fixture.name, Source: path, Enabled: true})
	}

	host := subprocess.NewHostWithConfigRoot(root, filepath.Join(root, "config"))
	t.Cleanup(func() { host.Shutdown("name test complete") })
	bridge := subprocess.NewUIBridge(nil)
	host.SetUIBridge(bridge)
	loaded, errs := host.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("loaded = %d, errors = %v", len(loaded), errs)
	}
	h := newRecoveryHarness(t, harnessOptions{extensions: loaded})
	h.session.bindLoaderExtensionHost(bridge)
	reports := make(chan extension.ExtensionError, 1)
	h.session.currentRunner().AddErrorListener(func(report *extension.ExtensionError) {
		select {
		case reports <- *report:
		default:
			t.Errorf("unexpected additional error: %+v", report)
		}
	})
	ctx := testbudget.Context(t)
	for _, tc := range []struct{ input, final string }{
		{"first", "first"}, {"pending", "pending"}, {"outer", "inner"}, {"failed", "failed"}, {"last", "last"},
	} {
		if err := h.session.Prompt(ctx, "/session-name "+tc.input); err != nil {
			t.Fatal(err)
		}
		if ctx.Err() != nil || h.session.SessionName() != tc.final {
			t.Fatalf("after /session-name %s: name = %q, want %q, context = %v", tc.input, h.session.SessionName(), tc.final, ctx.Err())
		}
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	worker, _, _ := strings.Cut(string(data), " ")
	t.Logf("packed worker: %s", worker)
	if id := subprocess.TypeScriptRuntimeRequest().ID; (id == "node" || id == "bun") && !strings.HasPrefix(worker, id+"@") {
		t.Fatalf("worker = %q, requested %q", worker, id)
	}
	const want = `event:first:first
returned:first
event:pending:pending
returned:pending
event:outer:outer
event:inner:inner
resumed:inner
returned:inner
event:failed:failed
returned:failed
event:last:last
returned:last
`
	if got := strings.ReplaceAll(string(data), worker+" ", ""); got != want {
		t.Fatalf("packed worker trace = %q, want one process recording %q", data, want)
	}
	select {
	case report := <-reports:
		if report.Event != "session_info_changed" || report.ExtensionPath != loaded[1].Path || !strings.Contains(report.Error, "observer failed") {
			t.Fatalf("listener error = %+v", report)
		}
	case <-ctx.Done():
		t.Fatal("missing listener error")
	}
	if entries := h.entries("custom"); len(entries) != 1 {
		t.Fatalf("listener effect before failure: got %d custom entries, want one", len(entries))
	}
}

// The real Node transport must admit the synchronous handler body before SetSessionName returns, including when an earlier Promise remains pending (Pi agent-session.ts:3563 and runner.ts:995).
func TestSessionNameNotificationNodePrefix(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprintf("packed=%t", packed), func(t *testing.T) {
			root := t.TempDir()
			trace := filepath.Join(root, "trace")
			if err := os.WriteFile(trace, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			var configs []subprocess.ExtConfig
			names := []string{"name-observer"}
			if packed {
				names = append(names, "sibling")
			}
			for _, name := range names {
				path := filepath.Join(root, name+".mjs")
				source := fmt.Sprintf(`import {appendFileSync, writeFileSync} from "node:fs";
export default function(pi) {
  writeFileSync(%q, String(process.pid));
  if (%q === "sibling") return;
  pi.on("session_info_changed", async event => {
    appendFileSync(%q, event.name + "\n");
    if (event.name === "first") await new Promise(() => {});
  });
}`, filepath.Join(root, name+".pid"), name, trace)
				if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
				configs = append(configs, subprocess.ExtConfig{Name: name, Source: path, Enabled: true})
			}
			host := subprocess.NewHost(t.TempDir())
			t.Cleanup(func() { host.Shutdown("name test complete") })
			var loaded []extension.Extension
			if packed {
				var errs []error
				loaded, errs = host.LoadAll(t.Context(), configs)
				if len(errs) != 0 || len(loaded) != len(configs) {
					t.Fatalf("loaded = %d, errors = %v", len(loaded), errs)
				}
			} else {
				ext, err := host.Load(t.Context(), configs[0])
				if err != nil {
					t.Fatal(err)
				}
				loaded = []extension.Extension{*ext}
			}
			if packed {
				firstPID, err := os.ReadFile(filepath.Join(root, "name-observer.pid"))
				if err != nil {
					t.Fatal(err)
				}
				siblingPID, err := os.ReadFile(filepath.Join(root, "sibling.pid"))
				if err != nil || string(firstPID) != string(siblingPID) {
					t.Fatalf("members did not share a process: %q, %q, %v", firstPID, siblingPID, err)
				}
			}
			h := newRecoveryHarness(t, harnessOptions{extension: loaded[0]})
			setNameThroughBridge(t, h.session, "first")
			if err := h.session.SetSessionName("second"); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(trace)
			if err != nil || string(data) != "first\nsecond\n" {
				t.Fatalf("immediate extension trace = %q, %v", data, err)
			}
			if err := h.session.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
