package chrome

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// The chrome's Sign out: wraps the page's signOut call and maps its failure
// into a PluginError in the chrome's words: `signOutRefused` when the server
// returns a Chord `forbidden` error (another sign-in provider issued it), or
// `signOutFailed` for any other failure.
//
// Upstream: apps/p4/plugins/chrome/sign-out.ts.

// SignOutErrorCode is the PluginError code returned by SigningOut (`pi.chrome.sign-out`).
var SignOutErrorCode = PluginID("sign-out")

// SigningOut invokes signOut(ctx) and maps any error to a *data.PluginError
// carrying the chrome's `signOutRefused` or `signOutFailed` message.
func SigningOut(ctx context.Context, signOut func(context.Context) error) error {
	if signOut == nil {
		return signOutPluginError(MsgSignOutFailed)
	}
	err := signOut(ctx)
	if err == nil {
		return nil
	}
	key := MsgSignOutFailed
	if _, forbidden := data.IsChordErrorCode(err, data.CodeForbidden); forbidden {
		key = MsgSignOutRefused
	}
	return signOutPluginError(key)
}

func signOutPluginError(key string) *data.PluginError {
	msg := Message(key)
	return data.NewPluginError(
		SignOutErrorCode,
		"chrome: "+key,
		delta.JsonObjectOf("message", messageDataToJSON(msg)),
	)
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}
