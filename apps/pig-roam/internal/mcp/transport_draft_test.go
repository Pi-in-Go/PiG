package mcp

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func TestTransportDraftCheckedAndRoundTrip(t *testing.T) {
	t.Run("gives an address only when it is http or https", func(t *testing.T) {
		d := NoDraft
		d.URL = " https://mcp.acme.dev/mcp "
		got := CheckedTransport(d)
		if got.Kind != "ready" || got.Transport == nil || got.Transport.Kind != "http" || got.Transport.URL != "https://mcp.acme.dev/mcp" {
			t.Fatalf("got %+v", got)
		}
		for _, bad := range []string{"", "mcp.acme.dev", "ftp://acme.dev", "https://"} {
			d := NoDraft
			d.URL = bad
			res := CheckedTransport(d)
			if res.Kind != "missing" || res.Key != "missingUrl" {
				t.Fatalf("CheckedTransport(%q) = %+v, want missingUrl", bad, res)
			}
		}
	})

	t.Run("gives a command line's program and arguments, in a full path's folder or none", func(t *testing.T) {
		stdio := TransportDraft{Kind: "stdio", Command: "npx -y '@acme/files'"}
		res := CheckedTransport(stdio)
		if res.Kind != "ready" || res.Transport == nil || !SameTransport(*res.Transport, McpTransport{
			Kind:    "stdio",
			Command: "npx",
			Args:    []string{"-y", "@acme/files"},
		}) {
			t.Fatalf("got %+v", res)
		}

		withFolder := stdio
		withFolder.Folder = "/srv"
		srv := base.FolderPath("/srv")
		res = CheckedTransport(withFolder)
		if res.Kind != "ready" || res.Transport == nil || !SameTransport(*res.Transport, McpTransport{
			Kind:    "stdio",
			Command: "npx",
			Args:    []string{"-y", "@acme/files"},
			Folder:  &srv,
		}) {
			t.Fatalf("got %+v", res)
		}

		for _, folder := range []string{"srv", `C:srv`, `\\server\share`} {
			badFolder := stdio
			badFolder.Folder = folder
			if r := CheckedTransport(badFolder); r.Kind != "missing" || r.Key != "badFolder" {
				t.Fatalf("folder %q: got %+v, want badFolder", folder, r)
			}
		}

		blankCmd := stdio
		blankCmd.Command = " "
		if r := CheckedTransport(blankCmd); r.Kind != "missing" || r.Key != "missingCommand" {
			t.Fatalf("got %+v, want missingCommand", r)
		}
	})

	t.Run("shows a transport as the text that gives it back", func(t *testing.T) {
		srv := base.FolderPath("/srv")
		win := base.FolderPath(`C:\MCP servers\project`)
		transports := []McpTransport{
			{Kind: "http", URL: "https://mcp.acme.dev/mcp"},
			{Kind: "stdio", Command: "uvx", Args: []string{"mcp server", ""}, Folder: &srv},
			{Kind: "stdio", Command: "node", Args: []string{}, Folder: &win},
			{Kind: "stdio", Command: "node", Args: []string{}},
		}
		for _, tr := range transports {
			back := CheckedTransport(DraftOf(tr))
			if back.Kind != "ready" || back.Transport == nil || !SameTransport(*back.Transport, tr) {
				t.Fatalf("roundtrip failed for %+v: got %+v", tr, back)
			}
		}
	})
}

func TestNameOfTransport(t *testing.T) {
	cases := []struct {
		transport McpTransport
		want      string
	}{
		{McpTransport{Kind: "http", URL: "https://mcp.acme.dev/mcp"}, "acme"},
		{McpTransport{Kind: "http", URL: "https://radius.pi.dev/mcp"}, "radius"},
		{McpTransport{Kind: "http", URL: "https://acme.dev/mcp"}, "acme"},
		{McpTransport{Kind: "http", URL: "http://localhost:8080/mcp"}, "localhost"},
		{McpTransport{Kind: "http", URL: "http://127.0.0.1:8080/mcp"}, "127.0.0.1"},
		{McpTransport{Kind: "stdio", Command: "npx", Args: []string{"-y", "@acme/files", "/tmp"}}, "files"},
		{McpTransport{Kind: "stdio", Command: "uvx", Args: []string{"mcp-server-fetch"}}, "mcp-server-fetch"},
		{McpTransport{Kind: "stdio", Command: "/usr/local/bin/acme-mcp", Args: []string{"--stdio"}}, "acme-mcp"},
	}
	for _, tc := range cases {
		if got := NameOf(tc.transport); got != tc.want {
			t.Fatalf("NameOf(%+v) = %q, want %q", tc.transport, got, tc.want)
		}
	}
}
