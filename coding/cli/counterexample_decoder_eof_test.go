// SPDX-License-Identifier: MIT

package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

func runProviderBridgeOnce(input []byte) (int, string) {
	var out bytes.Buffer
	exitCode := runProviderBridge(bytes.NewReader(input), &out)
	return exitCode, out.String()
}

func TestCounterexampleProviderBridgeDecoderEOF(t *testing.T) {
	ai.ResetOpenAICodexWebSocketDebugStats()
	t.Cleanup(func() {
		ai.CloseOpenAICodexWebSocketSessions()
		ai.ResetOpenAICodexWebSocketDebugStats()
	})

	const (
		controlBody     = `{"id":"r1","type":"codexWebSocket","op":"reset","sessionId":"ce-s1"}`
		secondReqBody   = `{"id":"r2","type":"codexWebSocket","op":"reset","sessionId":"ce-s2"}`
		wantControlOut  = `{"id":"","type":"codexStats","sessionId":"ce-s1"}` + "\n"
		wantTwoLinesOut = `{"id":"","type":"codexStats","sessionId":"ce-s1"}` + "\n" + `{"id":"","type":"codexStats","sessionId":"ce-s2"}` + "\n"
	)

	t.Run("valid control", func(t *testing.T) {
		exitCode, got := runProviderBridgeOnce([]byte(controlBody + "\n"))
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if got != wantControlOut {
			t.Fatalf("stdout = %q, want %q", got, wantControlOut)
		}
	})

	t.Run("trailing json whitespace remains valid", func(t *testing.T) {
		exitCode, got := runProviderBridgeOnce([]byte(controlBody + " \t\n"))
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if got != wantControlOut {
			t.Fatalf("stdout = %q, want %q", got, wantControlOut)
		}
	})

	t.Run("appended second valid request on same line is refused with no side effect", func(t *testing.T) {
		input := []byte(controlBody + secondReqBody + "\n")
		exitCode, got := runProviderBridgeOnce(input)
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if strings.Contains(got, `"type":"codexStats"`) {
			t.Fatalf("accepted trailing request and executed side effect: stdout = %q", got)
		}
		var reply providerBridgeReply
		if err := json.Unmarshal([]byte(got), &reply); err != nil {
			t.Fatalf("unmarshal reply %q: %v", got, err)
		}
		if reply.Type != "error" || !strings.Contains(reply.Error, "provider bridge: invalid request line:") {
			t.Fatalf("reply = %+v, want error reply for invalid request line", reply)
		}
	})

	t.Run("minimal shrunk trailing payload is refused with no side effect", func(t *testing.T) {
		// Shrunk extra payload keeping final '\n': "{\n" (0x7b 0x0a).
		input := []byte(controlBody + "{\n")
		exitCode, got := runProviderBridgeOnce(input)
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if strings.Contains(got, `"type":"codexStats"`) {
			t.Fatalf("accepted minimal shrunk trailing payload and executed side effect: stdout = %q", got)
		}
		var reply providerBridgeReply
		if err := json.Unmarshal([]byte(got), &reply); err != nil {
			t.Fatalf("unmarshal reply %q: %v", got, err)
		}
		if reply.Type != "error" || !strings.Contains(reply.Error, "provider bridge: invalid request line:") {
			t.Fatalf("reply = %+v, want error reply for invalid request line", reply)
		}
	})

	t.Run("1-byte-shorter boundary restores valid control", func(t *testing.T) {
		// Deleting '{' from "{\n" leaves "\n", restoring the valid control input.
		exitCode, got := runProviderBridgeOnce([]byte(controlBody + "\n"))
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if got != wantControlOut {
			t.Fatalf("stdout = %q, want %q", got, wantControlOut)
		}
	})

	t.Run("second newline-delimited line is processed as separate JSONL record", func(t *testing.T) {
		input := []byte(controlBody + "\n" + secondReqBody + "\n")
		exitCode, got := runProviderBridgeOnce(input)
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0", exitCode)
		}
		if got != wantTwoLinesOut {
			t.Fatalf("stdout = %q, want %q", got, wantTwoLinesOut)
		}
	})
}

func TestCounterexampleRPCCommandDecoderEOF(t *testing.T) {
	const (
		controlBody   = `{"id":"r1","type":"get_state"}`
		secondReqBody = `{"id":"r2","type":"get_state"}`
	)

	t.Run("valid control", func(t *testing.T) {
		env, err := parseRPCCommand([]byte(controlBody + "\n"))
		if err != nil {
			t.Fatalf("parseRPCCommand(control): unexpected error: %v", err)
		}
		if string(env.ID) != `"r1"` || env.Type != RPCCommandGetState {
			t.Fatalf("got ID=%s Type=%q, want \"r1\" and %q", env.ID, env.Type, RPCCommandGetState)
		}
	})

	t.Run("appended second valid request before newline is refused", func(t *testing.T) {
		env, err := parseRPCCommand([]byte(controlBody + secondReqBody + "\n"))
		if err == nil {
			t.Fatalf("expected error for trailing request on same line, got env=%+v", env)
		}
		if env.ID != nil || env.Type != "" || env.Raw != nil {
			t.Fatalf("expected zero envelope on refusal, got %+v", env)
		}
	})

	t.Run("appended second valid request on second line is refused", func(t *testing.T) {
		env, err := parseRPCCommand([]byte(controlBody + "\n" + secondReqBody + "\n"))
		if err == nil {
			t.Fatalf("expected error for trailing request on second line, got env=%+v", env)
		}
		if env.ID != nil || env.Type != "" || env.Raw != nil {
			t.Fatalf("expected zero envelope on refusal, got %+v", env)
		}
	})

	t.Run("minimal shrunk trailing payload is refused", func(t *testing.T) {
		// Shrunk extra payload keeping final '\n': "{\n" (0x7b 0x0a).
		env, err := parseRPCCommand([]byte(controlBody + "{\n"))
		if err == nil {
			t.Fatalf("expected error for minimal shrunk trailing payload, got env=%+v", env)
		}
		if env.ID != nil || env.Type != "" || env.Raw != nil {
			t.Fatalf("expected zero envelope on refusal, got %+v", env)
		}
	})

	t.Run("1-byte-shorter boundary restores valid control", func(t *testing.T) {
		// Deleting '{' from "{\n" leaves "\n", restoring the valid control input.
		env, err := parseRPCCommand([]byte(controlBody + "\n"))
		if err != nil {
			t.Fatalf("parseRPCCommand(1-byte-shorter): unexpected error: %v", err)
		}
		if string(env.ID) != `"r1"` || env.Type != RPCCommandGetState {
			t.Fatalf("got ID=%s Type=%q, want \"r1\" and %q", env.ID, env.Type, RPCCommandGetState)
		}
	})
}
