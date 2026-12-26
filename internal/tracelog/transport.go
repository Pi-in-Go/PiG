// SPDX-License-Identifier: MIT

package tracelog

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	_ "github.com/Pi-in-Go/PiG/internal/tlsdistrust"
)

type requestMetaKey struct{}

// RequestMeta carries optional provider, model, and timeout metadata for
// http.request and retry.attempt events.
type RequestMeta struct {
	Provider  string
	Model     string
	TimeoutMs *int
}

// WithRequestMeta attaches RequestMeta to ctx when tracing is enabled.
// When tracing is disabled it returns ctx unchanged with 0 allocations.
func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	if !enabled.Load() {
		return ctx
	}
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

// RequestMetaFromContext extracts RequestMeta from ctx when tracing is enabled.
// When tracing is disabled it returns the zero value with 0 allocations.
func RequestMetaFromContext(ctx context.Context) (RequestMeta, bool) {
	if !enabled.Load() || ctx == nil {
		return RequestMeta{}, false
	}
	meta, ok := ctx.Value(requestMetaKey{}).(RequestMeta)
	return meta, ok
}

// WrapTransport wraps base to emit http.request events when tracing is enabled.
// When tracing is disabled it returns base unchanged (pointer identity) with
// 0 allocations.
func WrapTransport(base http.RoundTripper) http.RoundTripper {
	if !enabled.Load() {
		return base
	}
	if base == nil {
		base = http.DefaultTransport
	}
	if _, already := base.(*tracedTransport); already {
		return base
	}
	return &tracedTransport{base: base}
}

type tracedTransport struct {
	base http.RoundTripper
}

func (t *tracedTransport) Unwrap() http.RoundTripper {
	return t.base
}

func (t *tracedTransport) CloseIdleConnections() {
	if closer, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func (t *tracedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !enabled.Load() {
		return t.base.RoundTrip(req)
	}
	meta, _ := RequestMetaFromContext(req.Context())
	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	durationMs := time.Since(start).Milliseconds()

	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	errCode, errCause := ClassifyError(err)

	LogHTTPRequest(HTTPEvent{
		Method:     req.Method,
		URL:        SanitizeURL(req.URL),
		TimeoutMs:  meta.TimeoutMs,
		Status:     status,
		DurationMs: durationMs,
		ErrCode:    errCode,
		ErrCause:   errCause,
	})
	return resp, err
}

// ClassifyError extracts a concise errCode and sanitized errCause from err.
func ClassifyError(err error) (code, cause string) {
	if err == nil {
		return "", ""
	}
	// Strip *url.Error wrapper so the raw URL (potentially carrying query params)
	// is never included in errCause.
	if ue, ok := errors.AsType[*url.Error](err); ok && ue.Err != nil {
		err = ue.Err
	}
	cause = sanitizeCause(err.Error())

	if errors.Is(err, context.Canceled) {
		return "CONTEXT_CANCELED", cause
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "DEADLINE_EXCEEDED", cause
	}
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok {
		switch {
		case dnsErr.IsNotFound:
			return "ENOTFOUND", cause
		case dnsErr.IsTimeout:
			return "DNS_TIMEOUT", cause
		case dnsErr.IsTemporary:
			return "EAI_AGAIN", cause
		default:
			return "DNS_ERROR", cause
		}
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		switch errno {
		case syscall.ECONNREFUSED:
			return "ECONNREFUSED", cause
		case syscall.ECONNRESET:
			return "ECONNRESET", cause
		case syscall.ECONNABORTED:
			return "ECONNABORTED", cause
		case syscall.ETIMEDOUT:
			return "ETIMEDOUT", cause
		case syscall.EPIPE:
			return "EPIPE", cause
		case syscall.EHOSTUNREACH:
			return "EHOSTUNREACH", cause
		case syscall.ENETUNREACH:
			return "ENETUNREACH", cause
		default:
			return strings.ToUpper(errno.Error()), cause
		}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return "ETIMEDOUT", cause
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return "UNEXPECTED_EOF", cause
	}
	if errors.Is(err, io.EOF) {
		return "EOF", cause
	}
	if strings.Contains(cause, "tls:") || strings.Contains(cause, "TLS") {
		return "TLS_ERROR", cause
	}
	return "TRANSPORT_ERROR", cause
}
