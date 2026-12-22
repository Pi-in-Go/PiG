package control

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Message keys of the control plugin's catalog (upstream messages.ts, decision 65):
// what a refused agent reads, and its tools' cards in a transcript.
const (
	MsgNoWork            = "noWork"
	MsgCardApplying      = "cardApplying"
	MsgCardApplied       = "cardApplied"
	MsgCardApplyFailed   = "cardApplyFailed"
	MsgCardApplies       = "cardApplies"
	MsgCardRestarting    = "cardRestarting"
	MsgCardRestarted     = "cardRestarted"
	MsgCardRestartFailed = "cardRestartFailed"
	MsgCardRestarts      = "cardRestarts"
)

// EnglishMessages holds the catalog's static English texts. The two counted
// texts (cardApplies, cardRestarts) are functions of a count: see
// CardApplies and CardRestarts.
var EnglishMessages = map[string]string{
	MsgNoWork:            "Applying and restarting need Work on This device for this session's agents.",
	MsgCardApplying:      "Applying plugin changes",
	MsgCardApplied:       "Applied plugin changes",
	MsgCardApplyFailed:   "Apply failed",
	MsgCardRestarting:    "Restarting the server",
	MsgCardRestarted:     "Restarted the server",
	MsgCardRestartFailed: "Restart failed",
}

// CardApplies is the card text for count applies in one call group.
func CardApplies(count int) string {
	if count == 1 {
		return "Applied plugin changes"
	}
	return fmt.Sprintf("Applied plugin changes %d times", count)
}

// CardRestarts is the card text for count restarts in one call group.
func CardRestarts(count int) string {
	if count == 1 {
		return "Restarted the server"
	}
	return fmt.Sprintf("Restarted the server %d times", count)
}

// MessageKeys lists every key of the catalog, in upstream's order.
func MessageKeys() []string {
	return []string{
		MsgNoWork, MsgCardApplying, MsgCardApplied, MsgCardApplyFailed, MsgCardApplies,
		MsgCardRestarting, MsgCardRestarted, MsgCardRestartFailed, MsgCardRestarts,
	}
}

// Message builds a message as data in the control plugin's namespace
// (`messages.message(key, ...params)`).
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{Namespace: PluginName, Key: key, Params: params}
}

// Render returns the English text of key with its params: the counted keys
// take one integer count. ok is false for a key the catalog does not have or
// a counted key without a count.
func Render(key string, params ...any) (text string, ok bool) {
	switch key {
	case MsgCardApplies, MsgCardRestarts:
		if len(params) != 1 {
			return "", false
		}
		count, isCount := asCount(params[0])
		if !isCount {
			return "", false
		}
		if key == MsgCardApplies {
			return CardApplies(count), true
		}
		return CardRestarts(count), true
	}
	text, ok = EnglishMessages[key]
	return text, ok
}

func asCount(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), n == float64(int(n))
	}
	return 0, false
}
