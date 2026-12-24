//go:build !pig_strip_node_extensions

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// Exercise the extension's own Node spawn, a host-side pi.exec, and an RPC user shell. The installed pi is this package's native echo helper, so it is distinguishable from PiG even when the real Pi and PiG report the same version.
func TestPiShimExtensionChildren(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the pig binary with a Node extension")
	}
	binary := buildPigBinaryForSignalTest(t)
	installed := piTestBin(t, piTestExecutable(t))
	alias := piTestBin(t, binary)
	fixture := filepath.Join(t.TempDir(), "dispatch.ts")
	const source = `import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { delimiter } from "node:path";
export default function (pi) {
  const record = (text: string) => appendFileSync(process.env.SHIM_REPORT, text + "\n");
  const child = () => execFileSync("pi", ["--version"], { encoding: "utf8" }).trim();
  pi.on("session_start", async () => {
    record(process.env.PATH.split(delimiter)[0]);
    record(child());
    const result = await pi.exec("pi", ["--version"]);
    record(result.code + ":" + result.stdout.trim());
  });
  pi.on("session_shutdown", () => record(child()));
}`
	if err := os.WriteFile(fixture, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, flag, env, want string
	}{
		{"default", "", "", "--version"},
		{"pig", "pig", "pi", UpstreamPackageVersion},
		{"environment", "", "pig", UpstreamPackageVersion},
		{"pi", "pi", "pig", "--version"},
		{"off", "off", "pig", "--version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			report := filepath.Join(home, "children")
			path := installed + string(os.PathListSeparator) + os.Getenv("PATH")
			if tc.flag == "pi" {
				path = alias + string(os.PathListSeparator) + path
			}
			env := append(testenv.ChildHomeEnv(t, home), "PIG_HOME="+home, "PIG_CODING_AGENT_DIR="+filepath.Join(home, "agent"),
				"PIG_TEST_FAUX=1", execEchoHelperEnv+"=1", "PATH="+path, "SHIM_REPORT="+report, "PIG_PI_SHIM="+tc.env, "PIG_PI_SHIM_DIR=")
			args := []string{"--offline", "--no-session", "--no-extensions", "--no-skills", "--model", "test-faux/faux-1", "-e", fixture}
			if tc.flag != "" {
				args = append(args, "--pi-shim="+tc.flag)
			}
			p := startRPCCommandAt(t, t.TempDir(), env, binary, append([]string{"--mode", "rpc"}, args...)...)
			p.send(`{"id":"probe","type":"bash","command":"pi --version"}`)
			p.await("child shell invocation", func(r rpcRecord) bool {
				if r["type"] != "response" || r["id"] != "probe" {
					return false
				}
				data, _ := r["data"].(map[string]any)
				out, _ := data["output"].(string)
				if r["success"] != true || strings.TrimSpace(out) != tc.want {
					t.Errorf("shell: %v, want %q", r, tc.want)
				}
				return true
			})
			p.closeAndWait("after the child shell invocation")
			data, err := os.ReadFile(report)
			if err != nil {
				t.Fatalf("extension report: %v\n%s", err, p.stderr.String())
			}
			dir, calls, _ := strings.Cut(string(data), "\n")
			if calls != tc.want+"\n0:"+tc.want+"\n"+tc.want+"\n" {
				t.Fatalf("extension invocations: %q, want %q at startup, exec and shutdown\n%s", calls, tc.want, p.stderr.String())
			}
			if tc.want == UpstreamPackageVersion {
				if !filepath.IsAbs(dir) || dir == installed {
					t.Fatalf("no private PATH entry: %q", dir)
				}
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("shim directory survived RPC exit: %s (%v)", dir, err)
				}
			} else if dir != installed {
				t.Fatalf("first PATH entry = %q, want %q", dir, installed)
			}
		})
	}
}
