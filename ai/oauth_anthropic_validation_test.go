package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type failingReadCloser struct {
	err error
}

func (f failingReadCloser) Read([]byte) (int, error) { return 0, f.err }
func (f failingReadCloser) Close() error             { return nil }

func TestAnthropicOAuthTokenResponseValidation(t *testing.T) {
	cases := []struct {
		name    string
		body    func() io.ReadCloser
		wantErr string
	}{
		{
			name:    "empty object",
			body:    func() io.ReadCloser { return io.NopCloser(strings.NewReader(`{}`)) },
			wantErr: "missing required fields",
		},
		{
			name: "missing access_token",
			body: func() io.ReadCloser {
				return io.NopCloser(strings.NewReader(`{"refresh_token":"r","expires_in":3600}`))
			},
			wantErr: "missing required fields",
		},
		{
			name:    "missing refresh_token",
			body:    func() io.ReadCloser { return io.NopCloser(strings.NewReader(`{"access_token":"a","expires_in":3600}`)) },
			wantErr: "missing required fields",
		},
		{
			name: "missing expires_in",
			body: func() io.ReadCloser {
				return io.NopCloser(strings.NewReader(`{"access_token":"a","refresh_token":"r"}`))
			},
			wantErr: "missing required fields",
		},
		{
			name: "non-numeric string expires_in",
			body: func() io.ReadCloser {
				return io.NopCloser(strings.NewReader(`{"access_token":"a","refresh_token":"r","expires_in":"not-a-number"}`))
			},
			wantErr: "missing required fields",
		},
		{
			name: "null expires_in",
			body: func() io.ReadCloser {
				return io.NopCloser(strings.NewReader(`{"access_token":"a","refresh_token":"r","expires_in":null}`))
			},
			wantErr: "missing required fields",
		},
		{
			name:    "read failure",
			body:    func() io.ReadCloser { return failingReadCloser{err: errors.New("boom")} },
			wantErr: "boom",
		},
	}

	for _, op := range []struct {
		name string
		call func(context.Context) (OAuthCredentials, error)
	}{
		{
			name: "exchange",
			call: func(ctx context.Context) (OAuthCredentials, error) {
				return exchangeAnthropicCode(ctx, "code", "state", "verifier", anthropicRedirectURI)
			},
		},
		{
			name: "refresh",
			call: func(ctx context.Context) (OAuthCredentials, error) {
				return RefreshAnthropicToken(ctx, "old-refresh")
			},
		},
	} {
		for _, tc := range cases {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				prev := http.DefaultClient
				t.Cleanup(func() { http.DefaultClient = prev })
				http.DefaultClient = &http.Client{
					Transport: responsesTestRoundTripperFunc(func(*http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     http.Header{},
							Body:       tc.body(),
						}, nil
					}),
				}
				if _, err := op.call(t.Context()); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("%s/%s error = %v, want substring %q", op.name, tc.name, err, tc.wantErr)
				}
			})
		}
	}
}
