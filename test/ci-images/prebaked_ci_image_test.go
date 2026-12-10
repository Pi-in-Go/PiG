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
		for _, want := range []string{"docker/ci/**", "automation/dev/toolchains.lock", "automation/ci/install-native-test-packages.sh"} {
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
		Jobs map[string]struct {
			Outputs   map[string]string
			Container struct {
				Image string
			}
		}
	}
	if err := yaml.Unmarshal(ciData, &ci); err != nil {
		t.Fatal(err)
	}
	if ci.Jobs["changes"].Outputs["prebaked-image"] == "" {
		t.Error("ci.yml changes job does not expose prebaked-image output")
	}
	for _, jobName := range []string{"bookkeeping", "linux", "node-runtime", "durable-cf-host", "durable-contract-ref", "durable-contract", "linux-impact", "portmap-impact"} {
		got := ci.Jobs[jobName].Container.Image
		if got != "${{ needs.changes.outputs.prebaked-image }}" {
			t.Errorf("ci.yml job %s container.image = %q, want ${{ needs.changes.outputs.prebaked-image }}", jobName, got)
		}
	}
}
