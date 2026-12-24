package runtime

import (
	"strings"
	"testing"
)

func TestP4TranscriptGUICSPEmbedAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-transcript")
}

func TestP4TranscriptGUIFilesPresent(t *testing.T) {
	var spec *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-transcript" {
			cp := s
			spec = &cp
			break
		}
	}
	if spec == nil {
		t.Fatal("gui-transcript plugin not registered")
	}
	if strings.TrimSpace(spec.CSS) == "" {
		t.Fatal("expected non-empty styles.css")
	}
	required := []string{
		"answer-chips.ts",
		"answer-markdown.ts",
		"attach-drop.ts",
		"attachers.ts",
		"call-words.ts",
		"composer-buttons.ts",
		"detail-picker.ts",
		"figures.ts",
		"marker-sheet.ts",
		"rows/marker-row.ts",
		"rows/nested-row.ts",
		"rows/results-row.ts",
		"rows/row-view.ts",
		"rows/step-row.ts",
		"rows/thought-row.ts",
		"script-detail.ts",
		"send-menu.ts",
		"session-composer.ts",
		"session-view.ts",
		"stand-ins/timeline.ts",
		"steps-view.ts",
		"thinking-levels.ts",
		"upload-notices.ts",
		"written-in.ts",
	}
	for _, rel := range required {
		if _, ok := spec.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}
}
