package ssh

import (
	"strings"
	"testing"
)

func TestMessagesCatalog(t *testing.T) {
	keys := MessageKeys()
	if len(keys) < 70 {
		t.Fatalf("expected full upstream catalog, got %d keys", len(keys))
	}
	for _, key := range keys {
		msg := Message(key, "arg1", "arg2")
		if msg.Plugin != PluginName {
			t.Fatalf("key %q: plugin = %q, want %q", key, msg.Plugin, PluginName)
		}
		rendered := DefaultMessages.Render(msg)
		if strings.TrimSpace(rendered) == "" {
			t.Fatalf("key %q rendered empty text", key)
		}
	}

	// Verify parameterized messages format their arguments faithfully.
	if got := DefaultMessages.Render(Message("keyFacts", "ssh-ed25519", "SHA256:abc")); got != "ssh-ed25519 · SHA256:abc" {
		t.Fatalf("keyFacts = %q", got)
	}
	if got := DefaultMessages.Render(Message("nameFrom", "anna", "box")); got != "anna@box" {
		t.Fatalf("nameFrom = %q", got)
	}
	if got := DefaultMessages.Render(Message("signInRefused", "publickey, password")); !strings.Contains(got, "publickey, password") {
		t.Fatalf("signInRefused = %q", got)
	}
	if got := DefaultMessages.Render(Message("noDaemon", "linux-x64")); !strings.Contains(got, "linux-x64") {
		t.Fatalf("noDaemon = %q", got)
	}
	if got := DefaultMessages.Render(Message("keyChanged", "SHA256:old", "SHA256:new")); !strings.Contains(got, "SHA256:old") || !strings.Contains(got, "SHA256:new") {
		t.Fatalf("keyChanged = %q", got)
	}

	// A second catalog overrides translations cleanly.
	custom := &MessageCatalog{
		Entries: map[string]func(args ...string) string{
			"sshHost": staticMsg("SSH-Host (DE)"),
		},
	}
	if got := custom.Render(Message("sshHost")); got != "SSH-Host (DE)" {
		t.Fatalf("custom catalog override = %q", got)
	}
	if got := custom.Render(Message("ready")); got != "Ready" {
		t.Fatalf("custom catalog fallback = %q", got)
	}
}

func TestProblemOfMappings(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantKey  string
		wantArg0 string
	}{
		{
			name:    "domain error keeps own message",
			err:     invalidErr("jump", ptrMsg(Message("needsJump"))),
			wantKey: "needsJump",
		},
		{
			name:    "master backgrounded",
			err:     &MasterBackgroundedError{MasterError: MasterError{Msg: ""}},
			wantKey: "backgrounded",
		},
		{
			name:     "permission denied with methods",
			err:      errText("anna@box: Permission denied (publickey,password)."),
			wantKey:  "signInRefused",
			wantArg0: "publickey, password",
		},
		{
			name:    "host key changed",
			err:     errText("REMOTE HOST IDENTIFICATION HAS CHANGED!"),
			wantKey: "hostKeyChanged",
		},
		{
			name:    "host key unknown",
			err:     errText("Host key verification failed."),
			wantKey: "hostKeyUnknown",
		},
		{
			name:    "no such host",
			err:     errText("ssh: Could not resolve hostname nope.invalid: nodename nor servname provided"),
			wantKey: "noSuchHost",
		},
		{
			name:    "connection refused",
			err:     errText("ssh: connect to host 127.0.0.1 port 1: Connection refused"),
			wantKey: "refused",
		},
		{
			name:    "timed out",
			err:     errText("ssh: connect to host 10.0.0.1 port 22: Operation timed out"),
			wantKey: "timedOut",
		},
		{
			name:     "missing daemon",
			err:      errText("ssh: no pi-env daemon for freebsd-amd64 here"),
			wantKey:  "noDaemon",
			wantArg0: "freebsd-amd64",
		},
		{
			name:    "missing agent",
			err:     errText(noAgentMessage),
			wantKey: "noAgent",
		},
		{
			name:    "unknown failure",
			err:     errText("ssh exited 255"),
			wantKey: "connectFailed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prob := ProblemOf(tc.err)
			if prob.Message.Key != tc.wantKey {
				t.Fatalf("ProblemOf(%v).Message.Key = %q, want %q", tc.err, prob.Message.Key, tc.wantKey)
			}
			if tc.wantArg0 != "" && (len(prob.Message.Args) == 0 || prob.Message.Args[0] != tc.wantArg0) {
				t.Fatalf("ProblemOf(%v).Message.Args = %v, want [%q]", tc.err, prob.Message.Args, tc.wantArg0)
			}
		})
	}
}

type simpleErr string

func (e simpleErr) Error() string { return string(e) }

func errText(s string) error { return simpleErr(s) }

func ptrMsg(m MessageData) *MessageData { return &m }
