// SPDX-FileCopyrightText: Copyright Hewlett Packard Enterprise Development LP
// SPDX-License-Identifier: MIT

package ciimages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestImpactPlannerAndHermeticCacheWiring verifies that .github/workflows/ci.yml
// uses impact-plan.py as the single PR planner (with Go setup + module cache
// restore scoped to product pull_request runs and no legacy cidag / PIG_CI_DAG
// dual-planner steps) and wires the opt-in hermetic pure-Go test-cache partition
// on pull_request test-fast runs (overridable via vars.PIG_GO_HERMETIC_TEST_CACHE),
// without expanding token permissions or saving caches on pull requests.
func TestImpactPlannerAndHermeticCacheWiring(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				ID   string            `yaml:"id"`
				Name string            `yaml:"name"`
				If   string            `yaml:"if"`
				Uses string            `yaml:"uses"`
				Env  map[string]string `yaml:"env"`
				With map[string]any    `yaml:"with"`
				Run  string            `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatal(err)
	}

	changes, ok := wf.Jobs["changes"]
	if !ok {
		t.Fatal("ci.yml has no changes job")
	}
	if changes.Permissions["contents"] != "read" || changes.Permissions["actions"] != "read" || changes.Permissions["packages"] != "read" || len(changes.Permissions) != 3 {
		t.Errorf("changes job permissions = %v, want read-only contents+actions+packages", changes.Permissions)
	}

	var setupGoIdx, restoreModIdx, planIdx, impactIdx = -1, -1, -1, -1
	for i, step := range changes.Steps {
		for k, v := range step.Env {
			if strings.HasPrefix(k, "PIG_CI_DAG") || strings.Contains(v, "PIG_CI_DAG") {
				t.Errorf("changes step %q must not reference legacy PIG_CI_DAG (%s=%q)", step.Name, k, v)
			}
		}
		if strings.Contains(step.If, "PIG_CI_DAG") || strings.Contains(step.Run, "cidag") || strings.Contains(step.Name, "CI DAG") {
			t.Errorf("changes step %q must not reference legacy cidag/PIG_CI_DAG", step.Name)
		}
		if strings.HasPrefix(step.Uses, "actions/upload-artifact@") && step.With["name"] == "ci-dag-plan" {
			t.Errorf("changes step %q must not upload legacy ci-dag-plan artifact", step.Name)
		}

		switch {
		case strings.HasPrefix(step.Uses, "actions/setup-go@"):
			setupGoIdx = i
			if step.With["go-version-file"] != ".go-version" {
				t.Errorf("changes setup-go go-version-file = %v, want .go-version", step.With["go-version-file"])
			}
			if cache, _ := step.With["cache"].(bool); cache {
				t.Errorf("changes setup-go must set cache: false")
			}
			if !strings.Contains(step.If, "github.event_name == 'pull_request'") || !strings.Contains(step.If, "steps.classify.outputs.product == 'true'") {
				t.Errorf("changes setup-go if = %q, want product pull_request condition", step.If)
			}
		case strings.HasPrefix(step.Uses, "actions/cache/restore@"):
			restoreModIdx = i
			if step.With["path"] != "~/go/pkg/mod" {
				t.Errorf("changes cache/restore path = %v, want ~/go/pkg/mod", step.With["path"])
			}
			if !strings.Contains(step.If, "github.event_name == 'pull_request'") || !strings.Contains(step.If, "steps.classify.outputs.product == 'true'") {
				t.Errorf("changes cache/restore if = %q, want product pull_request condition", step.If)
			}
		case step.ID == "plan":
			planIdx = i
		case step.ID == "impact":
			impactIdx = i
			if !strings.Contains(step.Run, "automation/ci/impact-plan.py") {
				t.Errorf("impact step run = %q, want automation/ci/impact-plan.py", step.Run)
			}
		}
	}
	if setupGoIdx < 0 || restoreModIdx < 0 || planIdx < 0 || impactIdx < 0 {
		t.Fatalf("missing changes planner steps: setupGo=%d restoreMod=%d plan=%d impact=%d", setupGoIdx, restoreModIdx, planIdx, impactIdx)
	}
	if setupGoIdx >= restoreModIdx || restoreModIdx >= impactIdx {
		t.Errorf("changes planner steps out of order: setupGo=%d restoreMod=%d impact=%d", setupGoIdx, restoreModIdx, impactIdx)
	}

	linux, ok := wf.Jobs["linux"]
	if !ok {
		t.Fatal("ci.yml has no linux job")
	}
	foundHermetic := false
	for _, step := range linux.Steps {
		if step.Name == "Run PiG verification shard" {
			got := step.Env["PIG_GO_HERMETIC_TEST_CACHE"]
			if !strings.Contains(got, "matrix.shard == 'test-fast'") || !strings.Contains(got, "vars.PIG_GO_HERMETIC_TEST_CACHE") {
				t.Errorf("linux Run PiG verification shard PIG_GO_HERMETIC_TEST_CACHE = %q, want test-fast gated by vars.PIG_GO_HERMETIC_TEST_CACHE", got)
			}
			foundHermetic = true
		}
	}
	if !foundHermetic {
		t.Error("linux job has no Run PiG verification shard step")
	}
}
