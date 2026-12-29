// SPDX-License-Identifier: MIT

// Package testingkit ports upstream apps/p4/src/api/v1/testing/ (pure-Go test
// kits, contracts, fixtures, hosts, harnesses, and waits; browser-only Playwright
// files excluded).
package testingkit

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/durable"
)

// RootConversation is Durable's root conversation key in tests
// (apps/p4/src/api/v1/testing/test-ids.ts).
const RootConversation = "1"

// IDs provides typed test literal constructors matching upstream testing/test-ids.ts.
var IDs = struct {
	Workspace    func(id string) roamapi.WorkspaceID
	Session      func(id string) roamapi.SessionID
	Thing        func(id string) roamapi.ThingID
	Person       func(id string) roamapi.PersonID
	Group        func(id string) roamapi.GroupID
	Kind         func(name string) roamapi.KindName
	EpochMs      func(ms int64) roamapi.EpochMs
	Folder       func(path string) roamapi.FolderPath
	View         func(id string) roamapi.ViewID
	Conversation func(key string) string
	Entry        func(id int64) durable.EntryId
	Model        func(id string) string
	Plugin       func(name string) roamapi.PluginName
	PluginPath   func(path string) roamapi.PluginPath
	SignIn       func(id string) roamapi.SignInID
}{
	Workspace:    func(id string) roamapi.WorkspaceID { return roamapi.WorkspaceID(id) },
	Session:      func(id string) roamapi.SessionID { return roamapi.SessionID(id) },
	Thing:        func(id string) roamapi.ThingID { return roamapi.ThingID(id) },
	Person:       func(id string) roamapi.PersonID { return roamapi.PersonID(id) },
	Group:        func(id string) roamapi.GroupID { return roamapi.GroupID(id) },
	Kind:         func(name string) roamapi.KindName { return roamapi.KindName(name) },
	EpochMs:      func(ms int64) roamapi.EpochMs { return roamapi.EpochMs(ms) },
	Folder:       func(path string) roamapi.FolderPath { return roamapi.FolderPath(path) },
	View:         func(id string) roamapi.ViewID { return roamapi.ViewID(id) },
	Conversation: func(key string) string { return key },
	Entry:        func(id int64) durable.EntryId { return durable.EntryId(id) },
	Model:        func(id string) string { return id },
	Plugin:       func(name string) roamapi.PluginName { return roamapi.PluginName(name) },
	PluginPath:   func(path string) roamapi.PluginPath { return roamapi.PluginPath(path) },
	SignIn:       func(id string) roamapi.SignInID { return roamapi.SignInID(id) },
}
