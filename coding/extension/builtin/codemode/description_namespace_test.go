package codemode_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	sandbox "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/builtin/codemode"
	"github.com/Pi-in-Go/PiG/internal/pigstrip"
)

// Ports packages/coding-agent/src/extensions/codemode/tool.ts (describeScripts, Pi 4d1a0f0fa).
func TestCodemodeDescriptionIsFixedAndPointsToAPIAndDocs(t *testing.T) {
	docs := codemode.DocsPath()
	stripped := pigstrip.Has(pigstrip.ListFeatures, pigstrip.Docs)
	if stripped {
		if docs != "" {
			t.Errorf("DocsPath() = %q in a build that strips docs", docs)
		}
	} else if docs == "" {
		t.Error("DocsPath() is empty; upstream CODEMODE_DOCS_PATH is join(getDocsPath(), \"codemode.md\")")
	}

	withoutModels := codemode.Definition(codemode.Options{}).Description
	if !strings.HasPrefix(withoutModels, sandbox.CodemodeDescription) {
		t.Errorf("description without models does not start with CodemodeDescription:\n%s", withoutModels)
	}
	if strings.Contains(withoutModels, "`models`") {
		t.Errorf("description without models names models:\n%s", withoutModels)
	}
	if !stripped {
		want := sandbox.CodemodeDescription + "\nWhen a script does not work as described: " + docs + "."
		if withoutModels != want {
			t.Errorf("description without models =\n%q\nwant:\n%q", withoutModels, want)
		}
	}

	withModels := codemode.Definition(codemode.Options{Models: true}).Description
	if !strings.Contains(withModels, "`models`: classifiers and image generation") {
		t.Errorf("description with models lacks models line:\n%s", withModels)
	}
	if strings.Contains(withModels, "Read ") && strings.Contains(withModels, " first.") {
		t.Errorf("models line should no longer tell the model to read docs first:\n%s", withModels)
	}
	if !stripped {
		want := sandbox.CodemodeDescription + "\n`models`: classifiers and image generation, described in the same file. When a script does not work as described: " + docs + "."
		if withModels != want {
			t.Errorf("description with models =\n%q\nwant:\n%q", withModels, want)
		}
	}
}

// Ports packages/coding-agent/src/extensions/codemode/tool.ts (createCodemodeSection, Pi 4d1a0f0fa).
func TestCreateCodemodeSectionListsNamespacesAndNamesAndHiddenDirectTools(t *testing.T) {
	notes := &extension.ToolNamespace{Name: "notes", Description: "Shared notes"}
	tools := []extension.ToolInfo{
		{
			Name:             "read",
			Description:      "Read a file.",
			Parameters:       json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			PromptGuidelines: []string{"Use read to examine files."},
			Exposure:         extension.ToolExposureDirect,
		},
		{
			Name:        "note_add",
			Description: "Add a note.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
			Exposure:    extension.ToolExposureCodemode,
		},
		{
			Name:        "note_find",
			Description: "Find notes.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
			Exposure:    extension.ToolExposureDeferred,
			Namespace:   notes,
		},
	}
	active := map[string]bool{"read": true, "codemode": true}

	onSection, ok := codemode.CreateCodemodeSection(tools, nil, active, codemode.ModeOn, 0)
	if !ok {
		t.Fatal("expected section in mode on")
	}
	wantOn := "Tools scripts can call: note_add\nNamespaces of tools scripts can call; a namespace is not a tool, api(\"<namespace>\") shows its tools:\n- notes: Shared notes"
	if onSection != wantOn {
		t.Errorf("mode on section =\n%s\nwant:\n%s", onSection, wantOn)
	}

	// Mode only includes active direct tools with their declarations and prompt guidelines even with budget 0.
	onlySection, ok := codemode.CreateCodemodeSection(tools, nil, active, codemode.ModeOnly, 0)
	if !ok {
		t.Fatal("expected section in mode only")
	}
	for _, want := range []string{"### `read`", "- Use read to examine files.", "Tools scripts can call: note_add", "- notes: Shared notes"} {
		if !strings.Contains(onlySection, want) {
			t.Errorf("mode only section lacks %q:\n%s", want, onlySection)
		}
	}
	if strings.Contains(onlySection, "note_find") {
		t.Errorf("deferred tool should not be named:\n%s", onlySection)
	}
}

// tool.ts codemodeToolSystemPromptContribution and codemodeSchema of 1.0.0: the shorter prompt snippet, guideline and
// `code` parameter description.
func TestCodemodePromptContributionAndSchemaAreTheLeanerOnes(t *testing.T) {
	definition := codemode.Definition(codemode.Options{})
	if want := "Run JavaScript that calls other tools"; definition.PromptSnippet != want {
		t.Errorf("PromptSnippet = %q, want %q", definition.PromptSnippet, want)
	}
	if want := []string{"Use codemode to batch independent tool calls (Promise.allSettled), chain them, or filter large output, instead of many separate calls."}; !reflect.DeepEqual(definition.PromptGuidelines, want) {
		t.Errorf("PromptGuidelines = %q, want %q", definition.PromptGuidelines, want)
	}
	var schema struct {
		Properties struct {
			Code struct {
				Description string `json:"description"`
				Type        string `json:"type"`
			} `json:"code"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(definition.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties.Code.Description != "Raw JavaScript source." || schema.Properties.Code.Type != "string" || !reflect.DeepEqual(schema.Required, []string{"code"}) {
		t.Errorf("parameters = %s", definition.Parameters)
	}
}
