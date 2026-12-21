package mcp

import (
	"crypto/x509"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"syscall"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// ProblemOf translates err from a failed MCP connection over transportKind ("http" or "stdio")
// with captured program stderr into a person-facing Problem.
// Upstream: apps/p4/plugins/mcp/problems.ts:34.
func ProblemOf(err error, transportKind string, stderr string) Problem {
	return Problem{
		Message: problemMessageOf(err, transportKind),
		Details: problemDetailsOf(WordsOf(err), stderr),
	}
}

// ClosedProblem returns the Problem for a connection ended by the server.
// Upstream: apps/p4/plugins/mcp/problems.ts:39.
func ClosedProblem(stderr string) Problem {
	return Problem{
		Message: Message("closed"),
		Details: strings.TrimSpace(stderr),
	}
}

func problemMessageOf(err error, transportKind string) contracts.MessageData {
	var sessExp *pigmcp.McpSessionExpiredError
	if errors.As(err, &sessExp) {
		return Message("closed")
	}
	var httpErr *pigmcp.McpHttpError
	if errors.As(err, &httpErr) {
		if httpErr.Status >= 400 {
			return Message("httpStatus", httpErr.Status)
		}
		return Message("notMcp")
	}
	var initRej *pigmcp.McpInitializeRejectedError
	if errors.As(err, &initRej) {
		return Message("notMcp")
	}
	var mcpErr *pigmcp.McpError
	if errors.As(err, &mcpErr) {
		return Message("serverError")
	}
	var timeoutErr *pigmcp.McpTimeoutError
	if errors.As(err, &timeoutErr) {
		return Message("timedOut")
	}
	var closedErr *pigmcp.McpConnectionClosedError
	if errors.As(err, &closedErr) {
		if transportKind == "stdio" {
			return Message("exited")
		}
		return Message("closed")
	}
	if isProgramMissingError(err) {
		return Message("noProgram")
	}
	if isUnreachableError(err) {
		return Message("unreachable")
	}
	return Message("connectFailed")
}

func isProgramMissingError(err error) bool {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.Is(err, exec.ErrNotFound) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == syscall.ENOENT || errno == syscall.EACCES
	}
	return false
}

func isUnreachableError(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EHOSTUNREACH, syscall.ENETUNREACH, syscall.ETIMEDOUT:
			return true
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var certInvalid x509.CertificateInvalidError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	return errors.As(err, &certInvalid) || errors.As(err, &unknownAuth) || errors.As(err, &hostErr)
}

// WordsOf extracts err's message (and unwrapped cause when distinct).
// Upstream: apps/p4/plugins/mcp/problems.ts:90.
func WordsOf(err error) string {
	if err == nil {
		return ""
	}
	own := err.Error()
	cause := errors.Unwrap(err)
	if cause != nil && cause.Error() != own {
		return own + ": " + cause.Error()
	}
	return own
}

func problemDetailsOf(words, stderr string) string {
	w := strings.TrimSpace(words)
	written := strings.TrimSpace(stderr)
	if written == "" {
		return w
	}
	if w == "" {
		return written
	}
	return w + "\n\n" + written
}
