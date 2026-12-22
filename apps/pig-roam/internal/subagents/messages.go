package subagents

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Upstream apps/p4/plugins/subagents/messages.ts: the subagents plugin's
// English texts by key, paired with internal/i18n/de/catalog_subagents.go.

// MessageFormatter formats an English catalog entry from call arguments.
type MessageFormatter func(args []any) (string, error)

func staticMsg(s string) MessageFormatter {
	return func([]any) (string, error) { return s, nil }
}

func oneStringMsg(format string) MessageFormatter {
	return func(args []any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("subagents: expected 1 argument, got %d", len(args))
		}
		s, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("subagents: argument is not a string")
		}
		return fmt.Sprintf(format, s), nil
	}
}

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
	default:
		return 0, false
	}
}

func oneCountMsg(singular string, pluralFmt string) MessageFormatter {
	return func(args []any) (string, error) {
		if len(args) != 1 {
			return "", fmt.Errorf("subagents: expected 1 argument, got %d", len(args))
		}
		n, ok := countOf(args[0])
		if !ok {
			return "", fmt.Errorf("subagents: argument is not a count")
		}
		if n == 1 {
			return singular, nil
		}
		return fmt.Sprintf(pluralFmt, n), nil
	}
}

var catalogEntries = []struct {
	key string
	msg MessageFormatter
}{
	{"plugin", staticMsg("Subagents")},
	{"kindTitle", staticMsg("Subagents")},
	{"hiddenLine", staticMsg("Disabled here: agents here and below start no subagents (messages already sent still arrive).")},
	{"tickUse", staticMsg("Start and message subagents")},
	{"moreSubagents", oneCountMsg("1 more subagent", "%d more subagents")},
	{"listTitle", staticMsg("Subagents")},
	{"filter", staticMsg("Filter by name")},
	{"main", staticMsg("Main")},
	{"archived", staticMsg("Archived")},
	{"noArchived", staticMsg("No archived subagents")},
	{"forked", staticMsg("Forked from the main conversation")},
	{"thinking", staticMsg("thinking")},
	{"compacting", staticMsg("compacting")},
	{"working", staticMsg("working")},
	{"usingTools", oneStringMsg("%s…")},
	{"idle", staticMsg("idle")},
	{"starting", staticMsg("starting")},
	{"answered", staticMsg("answered")},
	{"failedWhy", oneStringMsg("failed: %s")},
	{"stopped", staticMsg("stopped")},
	{"more", oneStringMsg("More for %s")},
	{"archive", staticMsg("Archive")},
	{"restore", staticMsg("Restore")},
	{"back", staticMsg("Back to the main conversation")},
	{"spawned", staticMsg("Started subagent")},
	{"spawning", staticMsg("Starting subagent")},
	{"calls", oneCountMsg("1 subagent call", "%d subagent calls")},
	{"messaged", staticMsg("Messaged")},
	{"asked", staticMsg("Asked")},
	{"configured", staticMsg("Configured")},
	{"stoppedAgent", staticMsg("Stopped")},
	{"archivedAgent", staticMsg("Archived")},
	{"called", staticMsg("Subagent call")},
	{"listed", staticMsg("Listed subagents")},
	{"openAgent", oneStringMsg("Open %s's transcript")},
}

var catalogIndex = func() map[string]MessageFormatter {
	m := make(map[string]MessageFormatter, len(catalogEntries))
	for _, e := range catalogEntries {
		m[e.key] = e.msg
	}
	return m
}()

// Message returns a contracts.MessageData pointing at key in the pi.subagents catalog.
func Message(key string, args ...any) contracts.MessageData {
	params := []any{}
	if len(args) > 0 {
		params = slices.Clone(args)
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

// LookupMessage returns the English formatter for key.
func LookupMessage(key string) (MessageFormatter, bool) {
	fn, ok := catalogIndex[key]
	return fn, ok
}

// FormatMessage renders the English text for key with args.
func FormatMessage(key string, args ...any) (string, error) {
	fn, ok := catalogIndex[key]
	if !ok {
		return "", fmt.Errorf("subagents: unknown message key %q", key)
	}
	return fn(args)
}

// CatalogKeys returns every key in the English message catalog in upstream order.
func CatalogKeys() []string {
	keys := make([]string, len(catalogEntries))
	for i, e := range catalogEntries {
		keys[i] = e.key
	}
	return keys
}
