package ssh

import "fmt"

// MessageData identifies a catalog entry and any formatted parameters.
// Upstream: @earendil-works/p4/v1 MessageData, used across apps/p4/plugins/ssh/messages.ts.
type MessageData struct {
	Plugin string   `json:"plugin"`
	Key    string   `json:"key"`
	Args   []string `json:"args,omitempty"`
}

// Problem is what a failed SSH connection shows a person: plain words plus raw diagnostics.
// Upstream: @earendil-works/p4/v1 Problem, apps/p4/plugins/ssh/problems.ts.
type Problem struct {
	Message MessageData `json:"message"`
	Details string      `json:"details"`
}

// ErrorCode classifies a domain refusal returned by the ssh plugin.
type ErrorCode string

const (
	ErrInvalid   ErrorCode = "invalid"
	ErrForbidden ErrorCode = "forbidden"
	ErrNotFound  ErrorCode = "not_found"
)

// Error is a structured refusal carrying a domain code, diagnostic text, and optional user message.
// Upstream: ChordError (`invalid`, `forbidden`) in apps/p4/plugins/ssh/*.ts.
type Error struct {
	Code    ErrorCode
	Message *MessageData
	Detail  string
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Detail
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func invalidErr(detail string, msg *MessageData) error {
	return &Error{Code: ErrInvalid, Detail: detail, Message: msg}
}

func forbiddenErr(detail string, msg *MessageData) error {
	return &Error{Code: ErrForbidden, Detail: detail, Message: msg}
}

func notFoundErr(detail string) error {
	return &Error{Code: ErrNotFound, Detail: detail}
}

// MessageCatalog renders messages for a locale (default English).
// Upstream: apps/p4/plugins/ssh/messages.ts.
type MessageCatalog struct {
	Entries map[string]func(args ...string) string
}

// Message builds a MessageData for key and optional arguments.
func Message(key string, args ...string) MessageData {
	if _, ok := DefaultMessages.Entries[key]; !ok {
		panic(fmt.Sprintf("ssh: unknown message key %q", key))
	}
	var copied []string
	if len(args) > 0 {
		copied = append([]string(nil), args...)
	}
	return MessageData{Plugin: PluginName, Key: key, Args: copied}
}

// Render renders a MessageData against this catalog, falling back to DefaultMessages.
func (c *MessageCatalog) Render(m MessageData) string {
	if c != nil {
		if fn, ok := c.Entries[m.Key]; ok {
			return fn(m.Args...)
		}
	}
	if fn, ok := DefaultMessages.Entries[m.Key]; ok {
		return fn(m.Args...)
	}
	return m.Key
}

// Keys returns all message keys in DefaultMessages.
func MessageKeys() []string {
	keys := make([]string, 0, len(DefaultMessages.Entries))
	for k := range DefaultMessages.Entries {
		keys = append(keys, k)
	}
	return keys
}

func staticMsg(s string) func(args ...string) string {
	return func(...string) string { return s }
}

func argAt(args []string, idx int) string {
	if idx < len(args) {
		return args[idx]
	}
	return ""
}

// DefaultMessages holds the English message catalog ported verbatim from upstream messages.ts.
// Upstream: apps/p4/plugins/ssh/messages.ts:7-107.
var DefaultMessages = &MessageCatalog{
	Entries: map[string]func(args ...string) string{
		"sshHost":         staticMsg("SSH host"),
		"tickEdit":        staticMsg("Edit"),
		"connection":      staticMsg("Connection"),
		"host":            staticMsg("Host"),
		"hostHint":        staticMsg("A host name or an address."),
		"hostHintOwner":   staticMsg("A host name, an address or an alias of this machine's ~/.ssh/config."),
		"aliases":         staticMsg("From ~/.ssh/config"),
		"port":            staticMsg("Port"),
		"user":            staticMsg("User"),
		"signIn":          staticMsg("How PiG Roam signs in"),
		"signInPassword":  staticMsg("Password"),
		"signInManaged":   staticMsg("PiG Roam's key"),
		"signInPasted":    staticMsg("Paste a private key"),
		"signInSystem":    staticMsg("This machine's SSH setup"),
		"password":        staticMsg("Password"),
		"passwordSaved":   staticMsg("Password saved."),
		"passwordHint":    staticMsg("Kept in PiG Roam's vault; never shown again."),
		"replacePassword": staticMsg("Replace password"),
		"publicKey":       staticMsg("Public key"),
		"copied":          staticMsg("Copied"),
		"publicKeyHint":   staticMsg("Add it to ~/.ssh/authorized_keys on the host, for example with this command there:"),
		"install":         staticMsg("Install it with the password"),
		"installHint":     staticMsg("PiG Roam signs in once with the password and adds its key to ~/.ssh/authorized_keys. The password isn't kept."),
		"privateKey":      staticMsg("Private key"),
		"privateKeyHint":  staticMsg("OpenSSH or PEM. Kept in PiG Roam's vault; never shown again."),
		"passphrase":      staticMsg("Passphrase (if the key has one)"),
		"replaceKey":      staticMsg("Replace key"),
		"keyFacts": func(args ...string) string {
			return fmt.Sprintf("%s · %s", argAt(args, 0), argAt(args, 1))
		},
		"identityFile":     staticMsg("Identity file"),
		"identityFileHint": staticMsg("A private key file on this machine; empty: ssh's own defaults, agent and ~/.ssh/config."),
		"hostKey":          staticMsg("Host key"),
		"noHostKeyYet":     staticMsg("No host key trusted yet: Test connection asks for it."),
		"checkAgain":       staticMsg("Check again"),
		"status":           staticMsg("Status"),
		"ready":            staticMsg("Ready"),
		"unavailable":      staticMsg("Unavailable"),
		"test":             staticMsg("Test connection"),
		"testing":          staticMsg("Testing…"),
		"stepReach":        staticMsg("Reach the host"),
		"stepHostKey":      staticMsg("Host key"),
		"stepSignIn":       staticMsg("Sign in"),
		"stepPi":           staticMsg("PiG Roam on the host"),
		"factAddress":      staticMsg("Address"),
		"factVia":          staticMsg("Through"),
		"factSystem":       staticMsg("System"),
		"factHome":         staticMsg("Home"),
		"factRoundTrip":    staticMsg("Round trip"),
		"trust":            staticMsg("Trust this key"),
		"trustNew":         staticMsg("Trust the new key"),
		"keyNew":           staticMsg("First contact. Compare this fingerprint with the host's own before you trust it:"),
		"keyKnown":         staticMsg("First contact for PiG Roam; it matches your ~/.ssh/known_hosts:"),
		"keyTrusted":       staticMsg("Matches the trusted key."),
		"keyChanged": func(args ...string) string {
			return fmt.Sprintf(
				"The host key changed: PiG Roam trusts %s, the host now presents %s. This may be an attack; trust the new key only if you know why it changed.",
				argAt(args, 0),
				argAt(args, 1),
			)
		},
		"save":           staticMsg("Save"),
		"cancel":         staticMsg("Cancel"),
		"testFirst":      staticMsg("Test the connection first."),
		"saveAnyway":     staticMsg("Save anyway"),
		"saveAnywayHint": staticMsg("The test didn't pass. Save anyway to add a host that is offline now."),
		"nameFrom": func(args ...string) string {
			return fmt.Sprintf("%s@%s", argAt(args, 0), argAt(args, 1))
		},
		"scanAgain":       staticMsg("The host changed: test the connection and trust its key before saving."),
		"noMake":          staticMsg("You may not add SSH hosts here."),
		"noEdit":          staticMsg("You may not change this SSH host."),
		"systemOwnerOnly": staticMsg("Only an owner may use this machine's SSH setup; choose another way to sign in."),
		"noPasswordHere":  staticMsg("This server can't sign in with a password (Windows' OpenSSH keeps no master connections)."),
		"notAgent":        staticMsg("Only a session's agent working on this machine may connect to it."),
		"staleHandle":     staticMsg("This secret is gone (it was used or waited too long). Enter it again."),
		"badKey":          staticMsg("This isn't a private key PiG Roam can use, or the passphrase is wrong."),
		"noSuchHost":      staticMsg("No such host: check the host name."),
		"refused":         staticMsg("The host refused the connection: check the port, and that SSH (Remote Login on a Mac) is on there."),
		"timedOut":        staticMsg("The host didn't answer in time: check that it is on and reachable from this machine."),
		"unreachable":     staticMsg("The host can't be reached from this machine: check the network and the host name."),
		"throughProxy":    staticMsg("Reached through a proxy: checked by signing in."),
		"hostKeyUnknown":  staticMsg("The host's key isn't trusted yet: test the connection and trust it."),
		"hostKeyChanged":  staticMsg("The host's key changed since it was trusted: test the connection, and trust the new key only if you know why it changed."),
		"signInRefused": func(args ...string) string {
			return fmt.Sprintf("Signing in to the host failed: check the user and the password or key. The host offers: %s.", argAt(args, 0))
		},
		"noDaemon": func(args ...string) string {
			return fmt.Sprintf("PiG Roam can't run on this host's system (%s): this PiG Roam has no pi-env daemon for it.", argAt(args, 0))
		},
		"noAgent":          staticMsg("ssh-agent isn't available on this machine, and a key needs it: install OpenSSH's ssh-agent, or sign in with a password."),
		"connectFailed":    staticMsg("Couldn't connect to the host: the details say what ssh reported."),
		"backgrounded":     staticMsg("ssh went to the background instead of keeping the connection: test again."),
		"needsJump":        staticMsg("This machine's SSH setup reaches the host through a jump host or proxy: only an owner may use that, signing in with this machine's SSH setup."),
		"credentialsAgain": staticMsg("A new host, port or host key needs the password or key again: enter it with the change."),
		"savedElsewhere":   staticMsg("The saved password or key is only tested at the saved host and port: save the new address with a new password or key, or enter one to test."),
		"tooManyStaged":    staticMsg("Too many secrets are waiting: make or save first, or wait a few minutes."),
		"refusedBefore":    staticMsg("Signing in to the host this way failed before: PiG Roam won't try it again until the password, the key or the address changes."),
		"details":          staticMsg("Details"),
		"duplicateKeyType": staticMsg("Two trusted keys of one type: trust the keys the host presents now."),
		"testTimedOut":     staticMsg("The test took too long and was stopped: test again."),
	},
}
