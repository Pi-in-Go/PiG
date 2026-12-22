// SPDX-License-Identifier: MIT

package ciimages

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

func TestPrebakedCIDockerfileBakesRequiredToolchains(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "docker", "ci", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	df := string(data)
	for _, want := range []string{
		"ARG UBUNTU_BASE=ubuntu:24.04@sha256:",
		"PIG_CI_PREBAKED=1",
		"PIG_CI_ROOT=/opt/pig-ci",
		"install-native-test-packages.sh",
		".go-version",
		".node-version",
		"install-npm-toolchain.sh",
		"RUST_VERSION:",
		"rustfmt",
		"clippy",
		"wasm32-unknown-unknown",
		"wasm32-wasip1",
		"tinygo-install.sh",
		"install-zstd.sh",
		"install-sbcl.sh",
		"GREMLINS_VERSION=0.7.0",
		"mirror-upstream.sh",
		"/opt/pig-ci/manifest.env",
		"python-is-python3",
		"pigci:pigci",
		"USER pigci",
	} {
		if !strings.Contains(df, want) {
			t.Errorf("docker/ci/Dockerfile missing %q", want)
		}
	}
}

func TestPrebakedCIImageInputsHashTracksEveryInput(t *testing.T) {
	script := repoScript(t, "automation/ci/ci-image-inputs.sh")
	out, err := exec.CommandContext(t.Context(), testenv.Bash(t), script, "ci").Output()
	if err != nil {
		t.Fatalf("ci-image-inputs.sh ci: %v", err)
	}
	hash := strings.TrimSpace(string(out))
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(hash) {
		t.Fatalf("ci-image-inputs.sh ci = %q, want 64-hex sha256", hash)
	}
}

func TestPrebakedCIImageWorkflowWiring(t *testing.T) {
	root := repoRoot(t)
	ciImagesData, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci-images.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var ciImages struct {
		On   map[string]yaml.Node
		Jobs map[string]struct {
			If          string
			Permissions map[string]string
			Steps       []struct {
				Name string
				Run  string
			}
		}
	}
	if err := yaml.Unmarshal(ciImagesData, &ciImages); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"push", "pull_request"} {
		var trigger struct{ Paths []string }
		node := ciImages.On[event]
		if err := node.Decode(&trigger); err != nil {
			t.Fatalf("%s trigger: %v", event, err)
		}
		paths := "\n" + strings.Join(trigger.Paths, "\n") + "\n"
		for _, want := range []string{
			"docker/ci/**",
			"automation/dev/toolchains.lock",
			"automation/ci/install-native-test-packages.sh",
			"automation/ci/fetch-pinned.sh",
		} {
			if !strings.Contains(paths, "\n"+want+"\n") {
				t.Errorf("ci-images.yml %s trigger ignores %s", event, want)
			}
		}
	}
	for _, jobName := range []string{"prebaked-ci-verify", "prebaked-ci-publish"} {
		job, ok := ciImages.Jobs[jobName]
		if !ok {
			t.Fatalf("ci-images.yml missing job %s", jobName)
		}
		var joined strings.Builder
		for _, s := range job.Steps {
			joined.WriteString(s.Run)
			joined.WriteByte('\n')
		}
		if !strings.Contains(joined.String(), "ci-image-inputs.sh ci") {
			t.Errorf("ci-images.yml job %s does not compute content hash via ci-image-inputs.sh ci", jobName)
		}
		if !strings.Contains(joined.String(), "ghcr.io/pi-in-go/pig-ci:") {
			t.Errorf("ci-images.yml job %s does not reference ghcr.io/pi-in-go/pig-ci:<hash>", jobName)
		}
	}

	ciData, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var ci struct {
		Permissions map[string]string
		Jobs        map[string]struct {
			Outputs     map[string]string
			Permissions map[string]string
			Container   struct {
				Image       string
				Options     string
				Credentials struct {
					Username string
					Password string
				}
			}
			Steps []struct {
				Uses string
				If   string
				With struct {
					PythonVersion string `yaml:"python-version"`
				}
			}
		}
	}
	if err := yaml.Unmarshal(ciData, &ci); err != nil {
		t.Fatal(err)
	}
	if got := ci.Permissions["packages"]; got != "read" {
		t.Errorf("ci.yml top-level permissions.packages = %q, want read", got)
	}
	for _, jobName := range []string{"bookkeeping", "bookkeeping-history"} {
		if got := ci.Jobs[jobName].Permissions["packages"]; got != "read" {
			t.Errorf("ci.yml job %s permissions.packages = %q, want read", jobName, got)
		}
	}
	if ci.Jobs["changes"].Outputs["prebaked-image"] == "" {
		t.Error("ci.yml changes job does not expose prebaked-image output")
	}
	containerJobs := []string{
		"docs",
		"bookkeeping",
		"bookkeeping-history",
		"preflight",
		"preflight-platforms",
		"linux",
		"node-runtime",
		"durable-cf-host",
		"durable-contract-ref",
		"durable-contract",
		"linux-impact",
		"portmap-impact",
	}
	for _, jobName := range containerJobs {
		job, ok := ci.Jobs[jobName]
		if !ok {
			t.Fatalf("ci.yml missing job %s", jobName)
		}
		if got := job.Container.Image; got != "${{ needs.changes.outputs.prebaked-image }}" {
			t.Errorf("ci.yml job %s container.image = %q, want ${{ needs.changes.outputs.prebaked-image }}", jobName, got)
		}
		if got := job.Container.Options; got != "--init" {
			t.Errorf("ci.yml job %s container.options = %q, want --init", jobName, got)
		}
		if got := job.Container.Credentials.Username; got != "${{ github.actor }}" {
			t.Errorf("ci.yml job %s container.credentials.username = %q, want ${{ github.actor }}", jobName, got)
		}
		if got := job.Container.Credentials.Password; got != "${{ secrets.GITHUB_TOKEN }}" {
			t.Errorf("ci.yml job %s container.credentials.password = %q, want ${{ secrets.GITHUB_TOKEN }}", jobName, got)
		}
	}
	for _, jobName := range []string{"docs", "bookkeeping-history", "preflight", "preflight-platforms"} {
		for _, step := range ci.Jobs[jobName].Steps {
			if strings.HasPrefix(step.Uses, "actions/setup-go@") || strings.HasPrefix(step.Uses, "actions/setup-node@") {
				if !strings.Contains(step.If, "needs.changes.outputs.prebaked-image == ''") {
					t.Errorf("ci.yml job %s step %s if = %q, want prebaked-image guard", jobName, step.Uses, step.If)
				}
			}
		}
	}
	for _, jobName := range []string{"linux", "linux-impact"} {
		found := false
		for _, step := range ci.Jobs[jobName].Steps {
			if strings.HasPrefix(step.Uses, "actions/setup-python@") && step.With.PythonVersion == "3.12" {
				found = true
				if !strings.Contains(step.If, "needs.changes.outputs.prebaked-image == ''") {
					t.Errorf("ci.yml job %s step %s (3.12) if = %q, want prebaked-image guard", jobName, step.Uses, step.If)
				}
			}
		}
		if !found {
			t.Errorf("ci.yml job %s missing Python 3.12 actions/setup-python step", jobName)
		}
	}
}

func TestCIWorkflowsAndScriptsUsePiInGoGHCRNamespace(t *testing.T) {
	root := repoRoot(t)
	files := []struct {
		rel      string
		wantText string
	}{
		{"automation/ci/fetch-pinned.sh", "pi-in-go/pig-ci-tools"},
		{"automation/ci/mirror-ci-tools.sh", "pi-in-go/pig-ci-tools"},
		{"automation/ci/build-ci-image.sh", "ghcr.io/pi-in-go"},
		{"automation/ci/propose-ci-image-change.py", "ghcr\\.io/pi-in-go/pig-ci-"},
		{".github/workflows/ci-images.yml", "REGISTRY: ghcr.io/pi-in-go"},
		{".github/workflows/ci.yml", "ghcr.io/pi-in-go/pig-ci"},
	}
	for _, tc := range files {
		data, err := os.ReadFile(filepath.Join(root, tc.rel))
		if err != nil {
			t.Fatalf("read %s: %v", tc.rel, err)
		}
		text := string(data)
		if strings.Contains(text, "michaelkinsy") {
			t.Errorf("%s still references stale michaelkinsy GHCR namespace", tc.rel)
		}
		if !strings.Contains(text, tc.wantText) {
			t.Errorf("%s missing expected %q", tc.rel, tc.wantText)
		}
	}
}

func TestPrebakedCIContainerJobsDefaultToBashShell(t *testing.T) {
	root := repoRoot(t)
	ciData, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var ci struct {
		Jobs map[string]struct {
			Container *struct {
				Image string `yaml:"image"`
			} `yaml:"container"`
			Defaults struct {
				Run struct {
					Shell string `yaml:"shell"`
				} `yaml:"run"`
			} `yaml:"defaults"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(ciData, &ci); err != nil {
		t.Fatal(err)
	}
	containerJobs := 0
	for jobName, job := range ci.Jobs {
		if job.Container == nil {
			continue
		}
		containerJobs++
		if got := job.Defaults.Run.Shell; got != "bash" {
			t.Errorf("ci.yml job %s sets container: without defaults.run.shell = bash (got %q)", jobName, got)
		}
	}
	if containerJobs == 0 {
		t.Fatal("ci.yml has no container jobs")
	}
}
