package roamharness

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// MessageKey identifies a message in the harness plugin's catalog (apps/p4/plugins/harness/messages.ts:7).
type MessageKey string

const (
	MsgWorkEnded           MessageKey = "workEnded"
	MsgCardOpen            MessageKey = "cardOpen"
	MsgNotAvailable        MessageKey = "notAvailable"
	MsgCardRemovedPlace    MessageKey = "cardRemovedPlace"
	MsgCardRemovedThing    MessageKey = "cardRemovedThing"
	MsgCardRemovedTimes    MessageKey = "cardRemovedTimes"
	MsgCardRemoving        MessageKey = "cardRemoving"
	MsgCardRenamed         MessageKey = "cardRenamed"
	MsgCardRenamedTimes    MessageKey = "cardRenamedTimes"
	MsgCardRenaming        MessageKey = "cardRenaming"
	MsgCardShowed          MessageKey = "cardShowed"
	MsgCardShowedSomething MessageKey = "cardShowedSomething"
	MsgCardShowedThings    MessageKey = "cardShowedThings"
	MsgCardShowing         MessageKey = "cardShowing"
	MsgCardShown           MessageKey = "cardShown"
	MsgCardShownTo         MessageKey = "cardShownTo"
)

var messageKeys = []MessageKey{
	MsgWorkEnded,
	MsgCardOpen,
	MsgNotAvailable,
	MsgCardRemovedPlace,
	MsgCardRemovedThing,
	MsgCardRemovedTimes,
	MsgCardRemoving,
	MsgCardRenamed,
	MsgCardRenamedTimes,
	MsgCardRenaming,
	MsgCardShowed,
	MsgCardShowedSomething,
	MsgCardShowedThings,
	MsgCardShowing,
	MsgCardShown,
	MsgCardShownTo,
}

// MessageKeys returns all keys in the harness message catalog in declaration order.
func MessageKeys() []MessageKey {
	out := make([]MessageKey, len(messageKeys))
	copy(out, messageKeys)
	return out
}

// Message builds a contracts.MessageData in the p4.harness namespace.
func Message(key MessageKey, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       string(key),
		Params:    params,
	}
}

// TranscriptMessage builds a transcript.MessageData in the p4.harness namespace for ToolCard hooks.
func TranscriptMessage(key MessageKey, params ...any) transcript.MessageData {
	if params == nil {
		params = []any{}
	}
	return transcript.MessageData{
		Namespace: PluginName,
		Key:       string(key),
		Params:    params,
	}
}

// EnglishCatalog renders every key in the p4.harness message catalog in English
// (apps/p4/plugins/harness/messages.ts:8-25).
var EnglishCatalog = map[MessageKey]func(params ...any) (string, bool){
	MsgWorkEnded:           staticMsg("This session's work ended: it was archived or removed."),
	MsgCardOpen:            staticMsg("Open"),
	MsgNotAvailable:        staticMsg("Not available"),
	MsgCardRemovedPlace:    staticMsg("Removed a place"),
	MsgCardRemovedThing:    staticMsg("Removed a thing"),
	MsgCardRemovedTimes:    countedMsg("Removed one", "Removed %d"),
	MsgCardRemoving:        staticMsg("Removing"),
	MsgCardRenamed:         staticMsg("Renamed to"),
	MsgCardRenamedTimes:    countedMsg("Renamed once", "Renamed %d times"),
	MsgCardRenaming:        staticMsg("Renaming to"),
	MsgCardShowed:          staticMsg("Showed a thing"),
	MsgCardShowedSomething: staticMsg("Showed something"),
	MsgCardShowedThings:    countedMsg("Showed a thing", "Showed %d things"),
	MsgCardShowing:         staticMsg("Showing a thing"),
	MsgCardShown:           staticMsg("shown"),
	MsgCardShownTo: func(params ...any) (string, bool) {
		if len(params) < 1 {
			return "", false
		}
		name, ok := params[0].(string)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("shown to %s", name), true
	},
}

func staticMsg(s string) func(...any) (string, bool) {
	return func(...any) (string, bool) { return s, true }
}

func countedMsg(one, manyFmt string) func(...any) (string, bool) {
	return func(params ...any) (string, bool) {
		if len(params) < 1 {
			return "", false
		}
		count, ok := asInt(params[0])
		if !ok {
			return "", false
		}
		if count == 1 {
			return one, true
		}
		return fmt.Sprintf(manyFmt, count), true
	}
}

func asInt(v any) (int, bool) {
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

// Render renders key with params in English, returning ("", false) when key is unknown or params are invalid.
func Render(key MessageKey, params ...any) (string, bool) {
	fn, ok := EnglishCatalog[key]
	if !ok {
		return "", false
	}
	return fn(params...)
}

// RenderMessage renders a contracts.MessageData in the p4.harness namespace.
func RenderMessage(m contracts.MessageData) (string, bool) {
	if m.Namespace != PluginName {
		return "", false
	}
	return Render(MessageKey(m.Key), m.Params...)
}
