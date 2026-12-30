// This file ports upstream apps/p4/plugins/notes/plugin.ts: the maker of the
// notes plugin's names ("pi.notes.<short>").
package roamcore

// NotesPluginName is the notes plugin's namespace ("pi.notes").
const NotesPluginName = "pi.notes"

// NotesPlugin is the validated PluginNamespace for pi.notes
// (upstream apps/p4/plugins/notes/plugin.ts:7).
var NotesPlugin = mustPluginNamespace(NotesPluginName)

// NotesPluginID returns "pi.notes.<short>" after validating short.
func NotesPluginID(short string) (string, error) {
	return NotesPlugin.ID(short)
}
