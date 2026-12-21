package files

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable/env"
)

type mentionFolderEnv struct{ env.ExecutionEnv }

func (mentionFolderEnv) CanonicalPath(ctx context.Context, p string) (string, error) {
	return p, ctx.Err()
}

func (mentionFolderEnv) FileInfo(ctx context.Context, p string) (env.FileInfo, error) {
	return env.FileInfo{Path: p, Kind: env.FileKindDirectory}, ctx.Err()
}

func (mentionFolderEnv) ListDir(ctx context.Context, p string) ([]env.FileInfo, error) {
	return []env.FileInfo{{Name: "report.csv", Path: p + "/report.csv", Kind: env.FileKindFile}}, ctx.Err()
}

func TestFileWorkerExpandsOnlyCheckedAndReachableSubjects(t *testing.T) {
	registry := mentions.NewMentionExpanderRegistry()
	entry := fileExpanderEntry()
	registry.Register(PluginName, entry.Type, entry.Worker)
	svc := mentions.ExpansionService{Expanders: registry}
	at := &mentions.ExpandAt{Tools: func(context.Context) (*mentions.ToolsAt, error) {
		return &mentions.ToolsAt{Location: harness.Location{Machine: "work", Folder: "/project"}, Env: mentionFolderEnv{}}, nil
	}}
	valid := delta.JsonObjectOf("machine", "work", "path", "/project/reports")
	denied := delta.JsonObjectOf("machine", "private", "path", "/secret")
	bad := delta.JsonObjectOf("machine", "work", "path", "/project/../secret")
	available, err := svc.Check(t.Context(), base.P4Principal{Kind: "person"}, []mentions.CheckedMention{
		{Type: FileMention.Name, Subject: valid},
		{Type: FileMention.Name, Subject: denied},
		{Type: FileMention.Name, Subject: bad},
	}, at)
	if err != nil || len(available) != 3 || available[0] != mentions.AvailabilityReadable || available[1] != mentions.AvailabilityUnavailable || available[2] != mentions.AvailabilityUnavailable {
		t.Fatalf("availability: %v, %v", available, err)
	}
	expand := func(subject delta.JsonValue) (mentions.ExpandedInput, error) {
		return svc.Expand(t.Context(), "@docs", []mentions.PlacedMention{{Type: FileMention.Name, Subject: subject, Label: "docs", End: 5}}, 0, at)
	}
	if _, err := expand(bad); err == nil {
		t.Fatal("non-canonical subject reached expansion")
	}
	for _, tc := range []struct {
		subject delta.JsonValue
		outcome mentions.MentionOutcome
		want    string
	}{
		{valid, mentions.OutcomeExpanded, "report.csv"},
		{denied, mentions.OutcomeUnavailable, NoWorkReason},
	} {
		out, err := expand(tc.subject)
		if err != nil || len(out.Mentions) != 1 || out.Mentions[0].Mention.Outcome != tc.outcome {
			t.Fatalf("expansion: %+v, %v", out, err)
		}
		var text strings.Builder
		for _, b := range out.Mentions[0].Content {
			text.WriteString(b.Text)
		}
		shown := text.String()
		if !strings.Contains(shown, tc.want) || strings.Contains(shown, "private") || strings.Contains(shown, "/secret") {
			t.Errorf("model content: %q", shown)
		}
	}
}
