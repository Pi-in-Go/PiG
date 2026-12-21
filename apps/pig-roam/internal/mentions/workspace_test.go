package mentions

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func TestPlacesOfAndMatchingPlaces(t *testing.T) {
	rows := []RolePlaceRow{
		{
			Workspace: "pi",
			Kind:      things.WorkspaceKindPi,
			Name:      "Root",
			Path:      []things.PathRow{{Workspace: "pi", Name: "Root"}},
		},
		{
			Workspace: "shop",
			Kind:      "p4.coding.project",
			Name:      "webshop",
			Path:      []things.PathRow{{Workspace: "pi", Name: "Root"}, {Workspace: "shop", Name: "webshop"}},
		},
		{
			Workspace: "api",
			Kind:      "p4.coding.project",
			Name:      "api",
			Path:      []things.PathRow{{Workspace: "pi", Name: "Root"}, {Workspace: "shop", Name: "webshop"}, {Workspace: "api", Name: "api"}},
		},
	}
	places := PlacesOf(rows, func(kind base.KindName, name string) string {
		if kind == things.WorkspaceKindPi {
			return "Global"
		}
		return name
	}, func(base.KindName) string { return "folder" })

	if len(places) != 3 {
		t.Fatalf("len(places) = %d, want 3", len(places))
	}
	if places[0].Label != "Global" || places[0].Hint != "" {
		t.Fatalf("places[0] = %+v", places[0])
	}
	if places[1].Label != "webshop" || places[1].Hint != "" {
		t.Fatalf("places[1] = %+v", places[1])
	}
	if places[2].Label != "api" || places[2].Hint != "webshop" {
		t.Fatalf("places[2] = %+v", places[2])
	}

	list := []Place{
		{Workspace: "pi", Label: "Global"},
		{Workspace: "shop", Label: "webshop"},
		{Workspace: "api", Label: "api"},
		{Workspace: "docs", Label: "Docs"},
	}
	bare := MatchingPlaces(list, "", "shop")
	if len(bare) != 3 || bare[0].Label != "api" || bare[1].Label != "Docs" || bare[2].Label != "Global" {
		t.Fatalf("bare MatchingPlaces = %+v", bare)
	}
	typed := MatchingPlaces(list, "shop", "elsewhere")
	if len(typed) != 1 || typed[0].Label != "webshop" {
		t.Fatalf("typed shop = %+v", typed)
	}
	// In-order letters only (< 50) are excluded for typed queries (workspace-web.test.ts:81).
	if got := MatchingPlaces(list, "wbs", "elsewhere"); len(got) != 0 {
		t.Fatalf("in-order only should return empty, got %+v", got)
	}
	if got := MatchingPlaces(list, "glob", "elsewhere"); len(got) != 1 || got[0].Label != "Global" {
		t.Fatalf("glob = %+v", got)
	}
}

type stubWorkspaceLookup struct {
	role bool
}

func (s *stubWorkspaceLookup) PathTo(_ context.Context, ws base.WorkspaceId) ([]things.PathRow, error) {
	if !s.role {
		return nil, data.Forbidden("no role", nil)
	}
	return []things.PathRow{
		{Workspace: "pi", Name: "Root"},
		{Workspace: string(ws), Name: "webshop", Kind: "p4.coding.project"},
	}, nil
}

func (s *stubWorkspaceLookup) DefaultsAt(_ context.Context, _ base.WorkspaceId) (*WorkspaceDefaults, error) {
	if !s.role {
		return nil, data.Forbidden("no role", nil)
	}
	return &WorkspaceDefaults{
		Kind:     "read",
		Location: &harness.Location{Machine: "m1", Folder: "/srv/webshop"},
	}, nil
}

func (s *stubWorkspaceLookup) MachineName(_ context.Context, _ base.WorkspaceId, machine base.ThingId) (string, error) {
	if machine == "m1" {
		return "This device", nil
	}
	return "", nil
}

func TestWorkspaceExpander(t *testing.T) {
	lookup := &stubWorkspaceLookup{role: false}
	exp := WorkspaceExpander{Lookup: lookup}
	subj := delta.JsonObjectOf("workspace", "ws-shop")

	avail, err := exp.Available(context.Background(), subj, ExpandAt{})
	if err != nil || avail.Kind != AvailabilityUnavailable {
		t.Fatalf("no role available = (%+v, %v)", avail, err)
	}
	res, err := exp.Expand(context.Background(), subj, ExpandAt{}, DefaultMentionBudget)
	if err != nil || res.Kind != ExpandedUnavailable || !strings.Contains(res.Reason, "no role") {
		t.Fatalf("no role expand = (%+v, %v)", res, err)
	}

	lookup.role = true
	avail, err = exp.Available(context.Background(), subj, ExpandAt{})
	if err != nil || avail.Kind != AvailabilityReadable {
		t.Fatalf("with role available = (%+v, %v)", avail, err)
	}
	res, err = exp.Expand(context.Background(), subj, ExpandAt{}, DefaultMentionBudget)
	if err != nil || res.Kind != ExpandedOK {
		t.Fatalf("with role expand = (%+v, %v)", res, err)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, `folder /srv/webshop on "This device"`) {
		t.Fatalf("expected machine and folder in workspace expansion text, got:\n%s", text)
	}
	if !strings.Contains(text, `p4__sessions__session__edit`) {
		t.Fatalf("expected session edit tool hint in workspace expansion text, got:\n%s", text)
	}
	if !strings.Contains(text, `p4__workspace__things({ workspace: "ws-shop" })`) {
		t.Fatalf("expected workspace things tool hint in workspace expansion text, got:\n%s", text)
	}
}
