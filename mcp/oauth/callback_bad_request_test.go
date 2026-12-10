// SPDX-License-Identifier: MIT

package oauth_test

import (
	"io"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/mcp/oauth"
)

// Pi v1.9.0 22444492a packages/mcp/test/oauth.test.ts "OAuthCallbackServer pages" "answers 400 to a request target that is no URL"
func TestOAuthCallbackServerAnswers400ToARequestTargetThatIsNoURL(t *testing.T) {
	callback, err := oauth.ListenOAuthCallbackServer(oauth.OAuthCallbackServerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = callback.Close() }()
	u, err := url.Parse(callback.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET http://[ HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	answer, err := io.ReadAll(conn)
	if err != nil {
		t.Fatal(err)
	}
	statusLine, _, _ := strings.Cut(string(answer), "\r\n")
	if statusLine != "HTTP/1.1 400 Bad Request" {
		t.Fatalf("status line = %q, want %q", statusLine, "HTTP/1.1 400 Bad Request")
	}
}
