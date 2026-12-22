package files

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4things"
)

type startListing = p4things.WholeHold[p4things.ThingListRow]

func TestSessionFilesStart(t *testing.T) {
	above := "parent"
	devices := startListing{Kind: p4things.ListHoldReady, Rows: []p4things.ThingListRow{
		{Thing: "far", Implements: environments.MachineV1.Name},
		{Thing: "near", Implements: environments.MachineV1.Name, From: &above},
	}}
	home := FilesStart{Kind: "at", Machine: "near"}
	inherited := p4things.ThingListRow{Thing: "parent-agent", From: &above}
	for _, tc := range []struct {
		agents startListing
		want   FilesStart
	}{
		{startListing{Kind: p4things.ListHoldLoading}, FilesStart{Kind: "loading"}},
		{startListing{Kind: p4things.ListHoldDenied}, home},
		{startListing{Kind: p4things.ListHoldFailed}, home},
		{startListing{Kind: p4things.ListHoldReady}, home},
		{startListing{Kind: p4things.ListHoldReady, Rows: []p4things.ThingListRow{inherited}}, home},
	} {
		got := ResolveFilesStart("session", tc.agents, devices, func(base.SessionId, base.ThingId) (*p4sessions.Location, bool) {
			t.Fatal("read an agent not linked in the session")
			return nil, false
		})
		if got != tc.want {
			t.Errorf("agents %+v: got %+v, want %+v", tc.agents, got, tc.want)
		}
	}

	agents := startListing{Kind: p4things.ListHoldReady, Rows: []p4things.ThingListRow{inherited, {Thing: "own"}}}
	var at *p4sessions.Location
	known := false
	read := func(s base.SessionId, a base.ThingId) (*p4sessions.Location, bool) {
		if s != "session" || a != "own" {
			t.Fatalf("wrong location hold: %q, %q", s, a)
		}
		return at, known
	}
	if got := ResolveFilesStart("session", agents, devices, read); got.Kind != "loading" {
		t.Fatalf("fell back before own location was known: %+v", got)
	}
	known = true
	if got := ResolveFilesStart("session", agents, devices, read); got != home {
		t.Fatalf("known null location: %+v", got)
	}
	at = &p4sessions.Location{Machine: "remote", Folder: "/"}
	if got := ResolveFilesStart("session", agents, startListing{Kind: p4things.ListHoldLoading}, read); got.Kind != "at" || got.Machine != "remote" || got.Folder == nil || *got.Folder != "/" {
		t.Fatalf("session root mistaken for home or delayed by device: %+v", got)
	}
}

func TestHomeAndPlaceStart(t *testing.T) {
	for _, devices := range []startListing{
		{Kind: p4things.ListHoldDenied}, {Kind: p4things.ListHoldFailed}, {Kind: p4things.ListHoldReady},
		{Kind: p4things.ListHoldReady, Rows: []p4things.ThingListRow{{Thing: "far", Implements: environments.MachineV1.Name}, {Thing: "other", Implements: "not-machine"}}},
	} {
		if got := HomeStart(devices); got.Kind != "none" || got.Machine != "" {
			t.Errorf("unavailable device gave %+v", got)
		}
	}
	loading := startListing{Kind: p4things.ListHoldLoading}
	devices := startListing{Kind: p4things.ListHoldReady, Rows: []p4things.ThingListRow{{Thing: "here", Implements: environments.MachineV1.Name}}}
	defaults := &p4sessions.SessionDefaults{Location: &p4sessions.Location{Machine: "there", Folder: "/work"}}
	if got := PlaceStart(nil, false, devices); got.Kind != "loading" {
		t.Fatalf("pending defaults: %+v", got)
	}
	if got := PlaceStart(defaults, true, loading); got.Kind != "at" || got.Machine != "there" || got.Folder == nil || *got.Folder != "/work" {
		t.Fatalf("workspace defaults: %+v", got)
	}
	if got := PlaceStart(nil, true, loading); got.Kind != "loading" {
		t.Fatalf("pending home: %+v", got)
	}
	if got := PlaceStart(&p4sessions.SessionDefaults{}, true, devices); got != (FilesStart{Kind: "at", Machine: "here"}) {
		t.Fatalf("no default location: %+v", got)
	}
}

func TestConversationStartTracksRunAndChoice(t *testing.T) {
	main := p4sessions.ConversationKey("3")
	session := FilesStart{Kind: "at", Machine: "session"}
	where := &ConversationLocation{
		Key:     "4",
		Running: &p4sessions.Location{Machine: "run", Folder: "/working"},
		Chosen:  &p4sessions.Location{Machine: "next", Folder: "/choice"},
	}
	if got := ConversationStart(session, nil, "4", where); got.Kind != "loading" {
		t.Fatalf("unknown main: %+v", got)
	}
	if got := ConversationStart(session, &main, main, nil); got != session {
		t.Fatalf("main should not await conversation: %+v", got)
	}
	if got := ConversationStart(session, &main, "5", where); got.Kind != "loading" {
		t.Fatalf("used another subagent's location: %+v", got)
	}
	if got := ConversationStart(FilesStart{Kind: "loading"}, &main, "4", where); got.Machine != "run" || got.Folder == nil || *got.Folder != "/working" {
		t.Fatalf("running subagent: %+v", got)
	}
	where.Running = nil
	if got := ConversationStart(session, &main, "4", where); got.Machine != "next" || got.Folder == nil || *got.Folder != "/choice" {
		t.Fatalf("idle subagent: %+v", got)
	}
	where.Chosen = nil
	if got := ConversationStart(session, &main, "4", where); got != session {
		t.Fatalf("subagent working nowhere: %+v", got)
	}
}
