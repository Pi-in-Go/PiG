// SPDX-License-Identifier: MIT

package pioracle

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/coding/pigversion"
)

// LiveEnv forces golden-backed oracle tests to execute live against Node/Pi instead of reading checked-in goldens.
// Set PIG_LIVE_PI_ORACLE=1 (or pass -update-pi-oracle to rewrite the checked-in golden files).
const LiveEnv = "PIG_LIVE_PI_ORACLE"

// updateGolden rewrites checked-in Pi oracle golden files from a live Node/Pi run.
var updateGolden = flag.Bool("update-pi-oracle", false, "regenerate checked-in Pi oracle golden fixtures from live Node/Pi")

// Live reports whether oracle tests should execute live against Node/Pi instead of replaying checked-in goldens.
func Live() bool {
	if *updateGolden {
		return true
	}
	v := strings.TrimSpace(os.Getenv(LiveEnv))
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

// Update reports whether checked-in Pi oracle golden files should be rewritten from a live Node/Pi run.
func Update() bool {
	return *updateGolden
}

type goldenEnvelope struct {
	Upstream string          `json:"upstream"`
	Commit   string          `json:"commit"`
	Data     json.RawMessage `json:"data"`
}

// RunGolden replays a checked-in Pi oracle golden fixture (JSON or .json.gz) into output, avoiding Node startup in default test runs.
// When PIG_LIVE_PI_ORACLE=1 or -update-pi-oracle is set, it executes body live against Node/Pi via Run (and when -update-pi-oracle is set, writes the golden file back to disk).
func RunGolden(t testing.TB, goldenPath, body string, input, output any, env ...string) {
	t.Helper()
	if !Live() {
		ReadGolden(t, goldenPath, output)
		return
	}
	Run(t, body, input, output, env...)
	if Update() {
		WriteGolden(t, goldenPath, output)
	}
}

// ReadGolden decodes a checked-in Pi oracle golden fixture (plain JSON or .gz) into output and verifies it matches the pinned Pi version.
func ReadGolden(t testing.TB, goldenPath string, output any) {
	t.Helper()
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("pioracle: read golden %s (run with -update-pi-oracle to generate): %v", goldenPath, err)
	}
	if strings.HasSuffix(goldenPath, ".gz") {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("pioracle: gunzip golden %s: %v", goldenPath, err)
		}
		defer func() { _ = gz.Close() }()
		raw, err = io.ReadAll(gz)
		if err != nil {
			t.Fatalf("pioracle: read gunzipped golden %s: %v", goldenPath, err)
		}
	}
	var env goldenEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("pioracle: decode golden envelope %s: %v", goldenPath, err)
	}
	if env.Upstream != pigversion.UpstreamPackageVersion || env.Commit != pigversion.UpstreamCommit {
		t.Fatalf("pioracle: golden %s is for Pi %s (%s), want %s (%s); run with -update-pi-oracle to regenerate",
			goldenPath, env.Upstream, env.Commit, pigversion.UpstreamPackageVersion, pigversion.UpstreamCommit)
	}
	if err := decodeGolden(env.Data, output); err != nil {
		t.Fatalf("pioracle: decode golden data %s: %v", goldenPath, err)
	}
}

// WriteGolden writes output into goldenPath wrapped with the pinned Pi version and commit.
// If goldenPath ends with .gz, it is written with deterministic gzip (level 9, empty header).
func WriteGolden(t testing.TB, goldenPath string, output any) {
	t.Helper()
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatalf("pioracle: marshal golden data for %s: %v", goldenPath, err)
	}
	env := goldenEnvelope{
		Upstream: pigversion.UpstreamPackageVersion,
		Commit:   pigversion.UpstreamCommit,
		Data:     data,
	}
	encoded, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("pioracle: marshal golden envelope for %s: %v", goldenPath, err)
	}
	encoded = append(encoded, '\n')
	if strings.HasSuffix(goldenPath, ".gz") {
		var buf bytes.Buffer
		gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err != nil {
			t.Fatalf("pioracle: gzip writer for %s: %v", goldenPath, err)
		}
		gz.Name = ""
		gz.Comment = ""
		gz.OS = 255
		if _, err := gz.Write(encoded); err != nil {
			t.Fatalf("pioracle: gzip write for %s: %v", goldenPath, err)
		}
		if err := gz.Close(); err != nil {
			t.Fatalf("pioracle: gzip close for %s: %v", goldenPath, err)
		}
		encoded = buf.Bytes()
	}
	if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
		t.Fatalf("pioracle: mkdir %s: %v", filepath.Dir(goldenPath), err)
	}
	if err := os.WriteFile(goldenPath, encoded, 0o644); err != nil {
		t.Fatalf("pioracle: write golden %s: %v", goldenPath, err)
	}
}

// RunScriptGolden replays a checked-in Pi oracle golden fixture into output.
// When PIG_LIVE_PI_ORACLE=1 or -update-pi-oracle is set, it runs `node scriptPath <upstream-version>` with JSON-encoded input on stdin,
// decodes stdout JSON into output, and when -update-pi-oracle is set writes goldenPath.
func RunScriptGolden(t testing.TB, goldenPath, scriptPath string, input, output any, extraArgs ...string) {
	t.Helper()
	if !Live() {
		ReadGolden(t, goldenPath, output)
		return
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("pioracle: node is required: %v", err)
	}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{scriptPath, pigversion.UpstreamPackageVersion}, extraArgs...)
	//nolint:gosec // G204 (class b): program is node from exec.LookPath; scriptPath is a tracked testdata oracle script.
	cmd := exec.CommandContext(t.Context(), node, args...)
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("pioracle: node %s failed: %v\n%s", scriptPath, err, stderr.String())
	}
	if err := decodeGolden(raw, output); err != nil {
		t.Fatalf("pioracle: undecodable output from %s: %v", scriptPath, err)
	}
	if Update() {
		WriteGolden(t, goldenPath, output)
	}
}

func decodeGolden(raw []byte, output any) error {
	return json.Unmarshal(raw, output)
}
