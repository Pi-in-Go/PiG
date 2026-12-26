package ai

import (
	"context"
	"net/http"
	"strings"
)

// Ports packages/ai/src/utils/headers.ts
// headersToRecord mirrors Headers.entries, including its last set-cookie value.
func headersToRecord(headers http.Header) map[string]string {
	out := make(map[string]string, len(headers))
	for name, values := range headers {
		key := strings.ToLower(name)
		if len(values) == 0 {
			continue
		}
		if key == "set-cookie" {
			out[key] = values[len(values)-1]
		} else {
			out[key] = strings.Join(values, ", ")
		}
	}
	return out
}

func observeProviderResponse(ctx context.Context, opts StreamOptions, response *http.Response, model *Model) error {
	return observeProviderResponseAttempt(ctx, opts, response, model, false)
}

func observeProviderResponseAttempt(ctx context.Context, opts StreamOptions, response *http.Response, model *Model, willRetry bool) error {
	if opts.OnResponse == nil {
		return nil
	}
	return opts.OnResponse(ctx, ProviderResponse{Status: response.StatusCode, Headers: headersToRecord(response.Header), WillRetry: willRetry}, model)
}

func withRetryOnResponse(ctx context.Context, req *http.Request, opts StreamOptions, model *Model) *http.Request {
	if onResp := opts.OnResponse; onResp != nil {
		return req.WithContext(withRetryErrorResponse(req.Context(), func(r *http.Response) error {
			return onResp(ctx, ProviderResponse{Status: r.StatusCode, Headers: headersToRecord(r.Header), WillRetry: true}, model)
		}))
	}
	return req
}
