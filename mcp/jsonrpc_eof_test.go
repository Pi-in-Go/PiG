// SPDX-License-Identifier: MIT

package mcp

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseJSONRPCMessageRejectsTrailingData(t *testing.T) {
	const control = "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"
	assertControlAnswer := func(t *testing.T, msg JSONRPCMessage, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !msg.IsRequest() || msg.JSONRPC != "2.0" || msg.ID == nil || *msg.ID != NumberID(1) || msg.Method != "ping" {
			t.Fatalf("got %#v, want ping request id=1", msg)
		}
	}

	t.Run("valid control", func(t *testing.T) {
		msg, err := ParseJSONRPCMessage([]byte(control))
		assertControlAnswer(t, msg, err)
	})

	t.Run("appended second valid request", func(t *testing.T) {
		input := control + "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"ping\"}\n"
		msg, err := ParseJSONRPCMessage([]byte(input))
		var mcpErr *McpError
		if !errors.As(err, &mcpErr) || mcpErr.Code != JSONRPCInvalidRequest || mcpErr.Message != "Invalid JSON-RPC message" {
			t.Fatalf("got (%#v, %v), want McpError(%d, %q)", msg, err, JSONRPCInvalidRequest, "Invalid JSON-RPC message")
		}
		if !reflect.DeepEqual(msg, JSONRPCMessage{}) {
			t.Fatalf("expected zero JSONRPCMessage on error, got %#v", msg)
		}
	})

	t.Run("minimal shrunk counterexample", func(t *testing.T) {
		input := control + "{\n"
		msg, err := ParseJSONRPCMessage([]byte(input))
		var mcpErr *McpError
		if !errors.As(err, &mcpErr) || mcpErr.Code != JSONRPCInvalidRequest || mcpErr.Message != "Invalid JSON-RPC message" {
			t.Fatalf("got (%#v, %v), want McpError(%d, %q)", msg, err, JSONRPCInvalidRequest, "Invalid JSON-RPC message")
		}
		if !reflect.DeepEqual(msg, JSONRPCMessage{}) {
			t.Fatalf("expected zero JSONRPCMessage on error, got %#v", msg)
		}
	})

	t.Run("one-byte deletion boundary", func(t *testing.T) {
		// Deleting '{' from "{\n" leaves "\n" (trailing JSON whitespace), which is valid.
		input := control + "\n"
		msg, err := ParseJSONRPCMessage([]byte(input))
		assertControlAnswer(t, msg, err)
	})
}
