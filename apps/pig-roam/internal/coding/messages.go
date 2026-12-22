package coding

import (
	"fmt"
	"slices"
)

// MessageData names one of the coding plugin's texts with its arguments
// (upstream apps/p4/plugins/coding/messages.ts: `messages.message(key, ...args)`):
// the page turns it into text in the reader's language.
type MessageData struct {
	Plugin string
	Key    string
	Args   []any
}

// message is one English text: static, or built from the call's arguments.
type message func(args []any) (string, error)

// text is a static message.
func text(s string) message {
	return func([]any) (string, error) { return s, nil }
}

// withString is a message of one text argument; format has one %s.
func withString(format string) message {
	return func(args []any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("coding: expected 1 argument, got %d", len(args))
		}
		s, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("coding: argument is not text")
		}
		return fmt.Sprintf(format, s), nil
	}
}

// withCount is a message of one count argument; format has one %d.
func withCount(format string) message {
	return func(args []any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("coding: expected 1 argument, got %d", len(args))
		}
		n, ok := countOf(args[0])
		if !ok {
			return "", fmt.Errorf("coding: argument is not a count")
		}
		return fmt.Sprintf(format, n), nil
	}
}

// countOf reads a whole number from the numeric types a caller passes.
func countOf(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case int32:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}

// hereNamed is "<names> is here" for one person, "<names> are here" for more.
func hereNamed(args []any) (string, error) {
	if len(args) != 2 {
		return "", fmt.Errorf("coding: expected 2 arguments, got %d", len(args))
	}
	names, ok := args[0].(string)
	count, ok2 := countOf(args[1])
	if !ok || !ok2 {
		return "", fmt.Errorf("coding: hereNamed takes names and a count")
	}
	if count == 1 {
		return names + " is here", nil
	}
	return names + " are here", nil
}

// entries is the plugin's English catalog, in upstream's order.
var entries = []struct {
	key string
	msg message
}{
	{"plugin", text("Coding")},
	{"app", text("Coding")},
	{"project", text("Project")},
	{"projectView", text("Project")},
	{"noMachine", text("There is no machine to work on here: pick one.")},
	{"pick", text("Pick a project or a session")},
	{"whatToDo", text("What do you want to do?")},
	{"startApp", text("Start app")},
	{"startAppLine", text("What everyone sees first, at home.")},
	{"whereTitle", text("Where the session is made")},
	{"findPlace", text("Find a place")},
	{"sessionName", text("Session")},
	{"cantStartHere", text("A session can't be started here.")},
	{"chooseModelFirst", text("Choose a model first.")},
	{"notAvailable", text("Not available")},
	{"name", text("Name")},
	{"folder", text("Folder")},
	{"chooseFolder", text("Choose its folder.")},
	{"chooseFolderShort", text("Choose")},
	{"plugins", text("Plugins")},
	{"model", text("Model")},
	{"next", text("Next")},
	{"make", text("Make")},
	{"rail", text("Projects and sessions")},
	{"openRail", text("Projects and sessions")},
	{"collapseRail", text("Collapse sidebar")},
	{"expandRail", text("Expand sidebar")},
	{"resizeRail", text("Resize the sidebar")},
	{"settings", text("Settings")},
	{"settingsOf", withString("Settings of %s")},
	{"new", text("New")},
	{"railMenu", text("More for the rail")},
	{"showThings", text("Show things")},
	{"hideThings", text("Hide things")},
	{"older", withCount("%d older")},
	{"nothingArchived", text("Nothing archived.")},
	{"moreArchived", text("More")},
	{"restore", withString("Restore %s")},
	{"archivedIn", withString("in %s")},
	{"deleteArchived", withString("Delete %s")},
	{"hiddenCount", withCount("%d disabled")},
	{"fromAboveCount", withCount("%d inherited")},
	{"loadingThings", text("Loading…")},
	{"thingsFailed", text("The things here couldn't be loaded.")},
	{"fixed", text("Fixed: it comes with this place")},
	{"opensIn", withString("Opens in %s")},
	{"openIn", withString("Open in %s")},
	{"expand", withString("Show what is in %s")},
	{"collapse", withString("Hide what is in %s")},
	{"actions", withString("Actions for %s")},
	{"newInPlace", withString("New in %s")},
	{"open", text("Open")},
	{"newIn", withString("New in %s…")},
	{"rename", text("Rename")},
	{"copyLink", text("Copy link")},
	{"newThing", text("New…")},
	{"openSettings", text("Open settings")},
	{"hide", text("Disable here")},
	{"show", text("Enable here")},
	{"share", text("Share…")},
	{"move", text("Move…")},
	{"archive", text("Archive")},
	{"remove", text("Delete…")},
	{"cancel", text("Cancel")},
	{"removeTitle", withString("Delete “%s”?")},
	{"removeWorkspace", text("It goes with everything in it: the places and sessions below, and every thing living there, including ones you can't see. This can't be undone.")},
	{"removeThing", text("It goes for everyone, everywhere it shows. This can't be undone.")},
	{"notAllowed", text("You can't do that here any more.")},
	{"close", text("Close")},
	{"back", text("Back to all settings")},
	{"you", text("You")},
	{"yourName", text("Your name")},
	{"fromAbove", text("Inherited")},
	{"showsThings", text("Inherit things")},
	{"people", text("People")},
	{"makeOneHere", text("Make one here")},
	{"useAbove", text("Use the inherited one again")},
	{"hiddenHere", text("Disabled here")},
	{"add", text("Add")},
	{"removeHere", text("Delete")},
	{"chat", text("Chat")},
	{"loading", text("Loading…")},
	{"views", text("Views")},
	{"closeView", withString("Close %s")},
	{"unseen", text("New")},
	{"sessionThings", withCount("Things · %d")},
	{"sessionThingsTitle", text("This session's things")},
	{"hereNamed", hereNamed},
	{"hereMore", withCount("%d more")},
	{"hereShare", text("Share")},
}

// catalog is entries by key.
var catalog = func() map[string]message {
	m := make(map[string]message, len(entries))
	for _, e := range entries {
		m[e.key] = e.msg
	}
	return m
}()

// Keys is every message key of the coding plugin, in upstream's order.
func Keys() []string {
	keys := make([]string, len(entries))
	for i, e := range entries {
		keys[i] = e.key
	}
	return keys
}

// HasKey reports whether the catalog has key.
func HasKey(key string) bool {
	_, ok := catalog[key]
	return ok
}

// Message is the data naming text key with args (upstream `messages.message`).
// It panics on a key the catalog lacks, as upstream's typed keys cannot name one.
func Message(key string, args ...any) MessageData {
	if !HasKey(key) {
		panic("coding: no message " + key)
	}
	return MessageData{Plugin: PluginName, Key: key, Args: slices.Clone(args)}
}

// English renders data in English; an error names a key or arguments that fit no message.
func English(data MessageData) (string, error) {
	m, ok := catalog[data.Key]
	if !ok || data.Plugin != PluginName {
		return "", fmt.Errorf("coding: no message %s.%s", data.Plugin, data.Key)
	}
	return m(data.Args)
}
