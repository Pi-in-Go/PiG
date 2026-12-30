package httpdefaultclient

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func badCalls(u string) {
	_, _ = http.Get(u)                                    // want `http.Get uses http.DefaultClient without timeout or context`
	_, _ = http.Post(u, "text/plain", strings.NewReader("a")) // want `http.Post uses http.DefaultClient without timeout or context`
	_, _ = http.PostForm(u, url.Values{"k": {"v"}})       // want `http.PostForm uses http.DefaultClient without timeout or context`
	_, _ = http.Head(u)                                   // want `http.Head uses http.DefaultClient without timeout or context`
	_ = http.DefaultClient                                // want `http.DefaultClient has no timeout`
}

func badDefaultClientDo(req *http.Request) {
	_, _ = http.DefaultClient.Do(req) // want `http.DefaultClient has no timeout`
}

func goodExplicitClient(ctx context.Context, u string) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	c := &http.Client{Timeout: 5 * time.Second}
	_, _ = c.Do(req)
	_, _ = (&http.Client{Timeout: 5 * time.Second}).Do(req)
	_, _ = c.Get(u)
}

func goodAllowed(u string) {
	//portlint:allow httpdefaultclient legacy shim with external deadline
	_, _ = http.Get(u)
}
