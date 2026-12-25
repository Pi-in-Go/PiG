// SPDX-License-Identifier: MIT

package runtime

import (
	"cmp"
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/durable"
)

// What a person who is not an owner reads: the projects they are present in, and those projects' chats. Upstream gives
// Read on a session's agent to everybody with a role at a place above it (apps/p4/plugins/sessions/contract.ts, tick
// `read`, at least Viewer). A chat here is no workspace of its own: it belongs to the project whose folder it works in,
// as the page lists it. A chat in no project has no place that anybody could have been given, so only owners read it.
//
// Every question is answered from the world as it is now. Nothing is kept between two of them, so what a person loses
// is gone with their next request.
//
// Who is present as a member also sends to the agent of those chats and stops it, as upstream's Participant does (the ticks
// `send` and `stop`). A guest only reads, as upstream's Viewer.

// SharedAccess is what a person who is not an owner may do in a chat.
type SharedAccess int

const (
	NotShared SharedAccess = iota
	MayRead
	MaySend // and stop, and answer what the agent asks
)

// ErrNotShared answers for a chat that is not shared with the caller and for one that does not exist alike.
var ErrNotShared = errors.New("durable conversation not found")

// SharedProjects lists the projects caller is present in, as ListCodingTree lists all of them to the owner.
func (r *Runtime) SharedProjects(caller things.Caller) (CodingTree, error) {
	places, _, err := r.sharedPlaces(caller)
	if err != nil {
		return CodingTree{}, err
	}
	tree := CodingTree{Projects: []CodingProject{}}
	for _, place := range places {
		if place.Present {
			tree.Projects = append(tree.Projects, codingProjectFrom(place.Workspace, place.Name, place.Parent, place.Summary))
		}
	}
	if len(tree.Projects) == 0 {
		return tree, nil
	}
	tree.CodingID = tree.Projects[0].Parent
	// A guest of one project is not present in Coding, but it is on their way there: its name shows.
	if info, err := r.ThingsWorld().WorkspaceInfo(caller, tree.CodingID); err == nil {
		tree.CodingName = info.Name
	}
	return tree, nil
}

// SharedProject returns the project id if caller is present there, else ErrCodingProjectNotFound.
func (r *Runtime) SharedProject(caller things.Caller, id string) (CodingProject, error) {
	places, _, err := r.sharedPlaces(caller)
	if err != nil {
		return CodingProject{}, err
	}
	for _, place := range places {
		if place.Workspace == id && place.Present {
			return codingProjectFrom(place.Workspace, place.Name, place.Parent, place.Summary), nil
		}
	}
	return CodingProject{}, ErrCodingProjectNotFound
}

// SharedConversations lists the chats of the projects shared with caller, the archived ones left out: an archived
// session is nowhere to be read upstream.
func (r *Runtime) SharedConversations(ctx context.Context, caller things.Caller) ([]DurableConversationSummary, error) {
	_, folders, err := r.sharedPlaces(caller)
	if err != nil {
		return nil, err
	}
	out := []DurableConversationSummary{}
	if len(folders) == 0 {
		return out, nil
	}
	all, err := r.ListDurableConversations(ctx)
	if err != nil {
		return nil, err
	}
	for _, conv := range all {
		if folders[conv.projectFolder()] >= MayRead && !conv.Archived {
			out = append(out, conv)
		}
	}
	shared := map[string]bool{}
	for _, conv := range out {
		shared[conv.ID] = true
	}
	for i := range out {
		if !shared[out[i].ParentID] { // no word of a chat that is not shared
			out[i].ParentID, out[i].ForkEntryID = "", ""
		}
	}
	return out, nil
}

// SharedConversationEntries returns the transcript of a chat shared with caller, else ErrNotShared.
func (r *Runtime) SharedConversationEntries(ctx context.Context, caller things.Caller, convID string, limit int) ([]DurableEntryView, error) {
	conv, _, err := r.SharedConversation(ctx, caller, convID)
	if err != nil {
		return nil, err
	}
	entries, err := r.DurableConversationEntries(ctx, conv.ID, limit)
	for i := range entries {
		// The chat a message came from may not be shared, and its name is often what was said in it.
		if entries[i].Sender != nil && entries[i].Sender.Person == "" {
			entries[i].Sender = &DurableSender{Name: "Another agent"}
		}
	}
	return entries, err
}

// SharedConversation returns a chat shared with caller and what they may do there, else ErrNotShared.
func (r *Runtime) SharedConversation(ctx context.Context, caller things.Caller, convID string) (DurableConversationSummary, SharedAccess, error) {
	_, folders, err := r.sharedPlaces(caller)
	if err != nil {
		return DurableConversationSummary{}, NotShared, err
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, NotShared, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, NotShared, ErrNotShared
	}
	conv, deleted, err := r.buildDurableConversationSummary(ctx, h, durable.ConversationRecord{Id: id})
	if err != nil || deleted || conv.Archived || folders[conv.projectFolder()] == NotShared {
		return DurableConversationSummary{}, NotShared, ErrNotShared
	}
	return conv, folders[conv.projectFolder()], nil
}

// MaySendSomewhere reports whether caller may send in any chat.
func (r *Runtime) MaySendSomewhere(caller things.Caller) bool {
	_, folders, err := r.sharedPlaces(caller)
	if err != nil {
		return false
	}
	for _, access := range folders {
		if access == MaySend {
			return true
		}
	}
	return false
}

// projectFolder is the folder of the project a chat belongs to, which need not be the one it works in.
func (c DurableConversationSummary) projectFolder() string { return cmp.Or(c.Project, c.CWD) }

// sharedPlaces returns every live project with whether caller is present in it, and what caller may do in the chats of
// their folders. Two projects may have one folder, and a chat does not say which of them it was started in: then it is
// the least of what they may do in both.
func (r *Runtime) sharedPlaces(caller things.Caller) ([]things.PlaceOfKind, map[string]SharedAccess, error) {
	w := r.ThingsWorld()
	if w == nil {
		return nil, nil, errors.New("things world not initialized")
	}
	places := w.PlacesOfKind(caller, WorkspaceKindProject)
	folders := map[string]SharedAccess{}
	for _, place := range places {
		folder := codingProjectFrom(place.Workspace, place.Name, place.Parent, place.Summary).Folder
		if folder == "" {
			continue
		}
		access := NotShared
		if place.Present {
			access = MayRead
		}
		if place.Present && place.Member {
			access = MaySend
		}
		if others, seen := folders[folder]; seen {
			access = min(access, others)
		}
		folders[folder] = access
	}
	return places, folders, nil
}

// codingProjectFrom reads a project from its workspace's name and summary.
func codingProjectFrom(workspace, name, parent string, summary any) CodingProject {
	project := CodingProject{ID: workspace, Name: name, Parent: parent}
	if m, ok := summary.(map[string]any); ok {
		project.Folder, _ = m["folder"].(string)
		project.Model, _ = m["model"].(string)
		project.Machine, _ = m["machine"].(string)
	}
	return project
}
