package mcp

import (
	"crypto/x509"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"strings"
	"syscall"
	"testing"

	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

func TestProblemsTranslation(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		kind    string
		stderr  string
		wantKey string
	}{
		{"sessionExpired", pigmcp.NewMcpSessionExpiredError("expired"), "http", "", "closed"},
		{"http404", pigmcp.NewMcpHttpError(404, "not found", ""), "http", "", "httpStatus"},
		{"http200NotMcp", pigmcp.NewMcpHttpError(200, "html page", ""), "http", "", "notMcp"},
		{"initRejected", &pigmcp.McpInitializeRejectedError{Message: "bad"}, "http", "", "notMcp"},
		{"mcpError", pigmcp.NewMcpError(-32601, "method not found", nil), "http", "", "serverError"},
		{"timeout", pigmcp.NewMcpTimeoutError(5000), "http", "", "timedOut"},
		{"closedStdio", pigmcp.NewMcpConnectionClosedError("eof"), "stdio", "boom\n", "exited"},
		{"closedHttp", pigmcp.NewMcpConnectionClosedError("eof"), "http", "", "closed"},
		{"enoent", fs.ErrNotExist, "stdio", "", "noProgram"},
		{"eacces", syscall.EACCES, "stdio", "", "noProgram"},
		{"connRefused", syscall.ECONNREFUSED, "http", "", "unreachable"},
		{"dnsErr", &net.DNSError{Err: "no such host", Name: "bad.test"}, "http", "", "unreachable"},
		{"urlErr", &url.Error{Op: "Post", URL: "https://x.test", Err: errors.New("dial tcp")}, "http", "", "unreachable"},
		{"tlsCert", x509.UnknownAuthorityError{}, "http", "", "unreachable"},
		{"unknown", errors.New("boom"), "http", "line1\n", "connectFailed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := ProblemOf(tc.err, tc.kind, tc.stderr)
			if p.Message.Key != tc.wantKey {
				t.Fatalf("ProblemOf(%v).Message.Key = %q, want %q", tc.err, p.Message.Key, tc.wantKey)
			}
			if tc.stderr != "" && !strings.Contains(p.Details, strings.TrimSpace(tc.stderr)) {
				t.Fatalf("expected stderr in details, got %q", p.Details)
			}
		})
	}

	closed := ClosedProblem("  fake: quitting \n")
	if closed.Message.Key != "closed" || closed.Details != "fake: quitting" {
		t.Fatalf("ClosedProblem = %+v", closed)
	}
}
