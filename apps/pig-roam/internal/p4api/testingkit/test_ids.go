// Package testingkit ports upstream apps/p4/src/api/v1/testing/ (pure-Go test
// kits, contracts, fixtures, hosts, harnesses, and waits; browser-only Playwright
// files excluded).
package testingkit

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4api"
	"github.com/Pi-in-Go/PiG/durable"
)

// RootConversation is Durable's root conversation key in tests
// (apps/p4/src/api/v1/testing/test-ids.ts).
const RootConversation = "1"

// IDs provides typed test literal constructors matching upstream testing/test-ids.ts.
var IDs = struct {
	Workspace    func(id string) p4api.WorkspaceID
	Session      func(id string) p4api.SessionID
	Thing        func(id string) p4api.ThingID
	Person       func(id string) p4api.PersonID
	Group        func(id string) p4api.GroupID
	Kind         func(name string) p4api.KindName
	EpochMs      func(ms int64) p4api.EpochMs
	Folder       func(path string) p4api.FolderPath
	View         func(id string) p4api.ViewID
	Conversation func(key string) string
	Entry        func(id int64) durable.EntryId
	Model        func(id string) string
	Plugin       func(name string) p4api.PluginName
	PluginPath   func(path string) p4api.PluginPath
	SignIn       func(id string) p4api.SignInID
}{
	Workspace:    func(id string) p4api.WorkspaceID { return p4api.WorkspaceID(id) },
	Session:      func(id string) p4api.SessionID { return p4api.SessionID(id) },
	Thing:        func(id string) p4api.ThingID { return p4api.ThingID(id) },
	Person:       func(id string) p4api.PersonID { return p4api.PersonID(id) },
	Group:        func(id string) p4api.GroupID { return p4api.GroupID(id) },
	Kind:         func(name string) p4api.KindName { return p4api.KindName(name) },
	EpochMs:      func(ms int64) p4api.EpochMs { return p4api.EpochMs(ms) },
	Folder:       func(path string) p4api.FolderPath { return p4api.FolderPath(path) },
	View:         func(id string) p4api.ViewID { return p4api.ViewID(id) },
	Conversation: func(key string) string { return key },
	Entry:        func(id int64) durable.EntryId { return durable.EntryId(id) },
	Model:        func(id string) string { return id },
	Plugin:       func(name string) p4api.PluginName { return p4api.PluginName(name) },
	PluginPath:   func(path string) p4api.PluginPath { return p4api.PluginPath(path) },
	SignIn:       func(id string) p4api.SignInID { return p4api.SignInID(id) },
}
