package ai

import (
	"context"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateServerRetryDelayClampsHugeFiniteValues(t *testing.T) {
	for _, delayMs := range []float64{1e23, math.MaxFloat64} {
		_, err := validateServerRetryDelay(delayMs, 60_000, "too many requests")
		if err == nil {
			t.Fatalf("delayMs=%g: expected error when exceeding cap", delayMs)
		}
		wantPrefix := "Server requested " + strconv.Itoa(math.MaxInt) + "s retry delay (max: 60s)"
		if !strings.HasPrefix(err.Error(), wantPrefix) {
			t.Fatalf("delayMs=%g: error = %q, want prefix %q", delayMs, err.Error(), wantPrefix)
		}

		d, err := validateServerRetryDelay(delayMs, 0, "no cap")
		if err != nil {
			t.Fatalf("delayMs=%g with cap=0: unexpected error: %v", delayMs, err)
		}
		if d != math.MaxInt64 {
			t.Fatalf("delayMs=%g with cap=0: duration = %v, want math.MaxInt64", delayMs, d)
		}
	}

	if d, err := validateServerRetryDelay(-5000, 0, "negative"); err != nil || d != 0 {
		t.Fatalf("negative delayMs: got (%v, %v), want (0, nil)", d, err)
	}
}

func TestRetryTransportCancelDuringSleepDoesNotLeakGetBody(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = WithProviderRequestRetry(ctx, 1, new(60_000))

	var getBodyCalls atomic.Int32
	var closedBodies atomic.Int32
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.invalid/v1/messages", io.NopCloser(strings.NewReader("payload")))
	if err != nil {
		t.Fatal(err)
	}
	req.GetBody = func() (io.ReadCloser, error) {
		getBodyCalls.Add(1)
		return &trackingCloser{
			Reader:  strings.NewReader("payload"),
			onClose: func() { closedBodies.Add(1) },
		}, nil
	}

	rt := &retryTransport{
		base: responsesTestRoundTripperFunc(func(*http.Request) (*http.Response, error) {
			go func() {
				time.Sleep(15 * time.Millisecond)
				cancel()
			}()
			h := make(http.Header)
			h.Set("retry-after-ms", "10000")
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Status:     "429 Too Many Requests",
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("rate limited")),
			}, nil
		}),
	}

	resp, err := rt.RoundTrip(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected context cancellation error")
	}
	if calls, closed := getBodyCalls.Load(), closedBodies.Load(); calls != closed {
		t.Fatalf("leaked GetBody: calls=%d closed=%d", calls, closed)
	}
}

type trackingCloser struct {
	io.Reader
	onClose func()
}

func (c *trackingCloser) Close() error {
	if c.onClose != nil {
		c.onClose()
	}
	return nil
}
