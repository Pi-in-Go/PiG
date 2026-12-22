package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
)

func TestViewerLoadSwitchAndRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := &ViewedFile{Path: "/same"}, &ViewedFile{Path: "/same"}
		var started, released [3]int
		var firstCtx context.Context
		complete := make(chan struct{})
		load := func(ctx context.Context, file *ViewedFile) (Loaded[int], error) {
			index := 1
			if file == first {
				index = 0
				if firstCtx != nil {
					index = 2
				}
			}
			started[index]++
			if index == 0 {
				firstCtx = ctx
				<-complete
			}
			return Loaded[int]{Value: index, Release: func() { released[index]++ }}, nil
		}
		viewer := NewViewerLoad(load, func(_ *ViewedFile, s ViewerStatus) { t.Errorf("unexpected status: %+v", s) }, nil)
		late := viewer.Show(t.Context(), first)
		synctest.Wait()
		if _, ok := viewer.Value(first); ok {
			t.Fatal("pending file already visible")
		}
		<-viewer.Show(t.Context(), second)
		if firstCtx.Err() != context.Canceled {
			t.Fatal("old file not canceled")
		}
		<-viewer.Show(t.Context(), second)
		if got, ok := viewer.Value(second); !ok || got != 1 || started[1] != 1 {
			t.Fatalf("second value %d, %t; starts %v", got, ok, started)
		}
		if _, ok := viewer.Value(first); ok {
			t.Fatal("same path leaked a different file's value")
		}
		<-viewer.Show(t.Context(), first)
		close(complete)
		<-late
		if got, ok := viewer.Value(first); !ok || got != 2 || released != [3]int{1, 1, 0} {
			t.Fatalf("late answer replaced current value: %d, %t; released %v", got, ok, released)
		}
		viewer.Close()
		viewer.Close()
		if _, ok := viewer.Value(first); ok || released != [3]int{1, 1, 1} {
			t.Fatalf("closed viewer still showing: %t, releases %v", ok, released)
		}
	})
}

func TestViewerLoadFailuresAndParentCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var statuses []ViewerStatus
		failed, pending, ready := &ViewedFile{}, &ViewedFile{}, &ViewedFile{}
		released := 0
		viewer := NewViewerLoad(func(ctx context.Context, f *ViewedFile) (Loaded[string], error) {
			switch f {
			case pending:
				<-ctx.Done()
				return Loaded[string]{}, errors.New("late refusal")
			case failed:
				return Loaded[string]{}, errors.New("denied")
			default:
				return Loaded[string]{Value: "shown", Release: func() { released++ }}, nil
			}
		}, func(file *ViewedFile, s ViewerStatus) {
			if file != failed {
				t.Error("status sent to wrong file")
			}
			statuses = append(statuses, s)
		}, func(err error) string { return "reader: " + err.Error() })
		defer viewer.Close()
		late := viewer.Show(t.Context(), pending)
		synctest.Wait()
		<-viewer.Show(t.Context(), failed)
		<-late
		if _, ok := viewer.Value(failed); ok || len(statuses) != 1 || statuses[0] != (ViewerStatus{Kind: "failed", Text: "reader: denied"}) {
			t.Fatalf("failure reporting: %t, %+v", ok, statuses)
		}
		ctx, cancel := context.WithCancel(t.Context())
		<-viewer.Show(ctx, ready)
		cancel()
		synctest.Wait()
		if _, ok := viewer.Value(ready); ok || released != 1 {
			t.Fatalf("parent cancellation: shown %t, released %d", ok, released)
		}
	})
}

type viewerTransport func(*http.Request) (*http.Response, error)

func (f viewerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type viewerBody struct {
	io.Reader
	closed bool
}

func (b *viewerBody) Close() error {
	b.closed = true
	return nil
}

func TestBytesOfSingleUseAndRouteRefusals(t *testing.T) {
	origin := &url.URL{Scheme: "https", Host: "page.test"}
	address := DownloadRoutePath("s", "m", "/a b.png") + "?signature=a%2Fb"
	for _, code := range []int{200, 206, 302, 403, 404} {
		ctx := t.Context()
		signed, fetched := 0, 0
		file := &ViewedFile{Size: 3, URL: func(c context.Context, lasts DownloadLasts) (string, error) {
			signed++
			if c != ctx || lasts != LastsOnce {
				t.Fatalf("download requested with wrong context or lifetime %q", lasts)
			}
			return address, nil
		}}
		body := &viewerBody{Reader: strings.NewReader("a\x00b")}
		transport := viewerTransport(func(r *http.Request) (*http.Response, error) {
			fetched++
			if r.Context() != ctx || r.Method != http.MethodGet || r.URL.String() != origin.String()+address {
				t.Fatalf("wrong download request: %+v", r)
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"image/png"}, "Location": {"https://other.test/"}}, Body: body}, nil
		})
		blob, err := BytesOf(ctx, file, origin, transport)
		if err != nil || !body.closed || signed != 1 || fetched != 1 {
			t.Fatalf("status %d: closed=%t signed=%d fetched=%d err=%v", code, body.closed, signed, fetched, err)
		}
		if code >= 300 {
			if blob != nil {
				t.Fatalf("status %d returned refusal body", code)
			}
		} else if blob == nil || string(blob.Bytes) != "a\x00b" || blob.Type != "image/png" {
			t.Fatalf("status %d: %+v", code, blob)
		}
	}
}

func TestBytesOfRejectsGrowingStream(t *testing.T) {
	file := &ViewedFile{Size: 3, URL: func(context.Context, DownloadLasts) (string, error) {
		return DownloadRoutePath("s", "m", "/image"), nil
	}}
	body := &viewerBody{Reader: strings.NewReader("more than three")}
	transport := viewerTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: body}, nil
	})
	blob, err := BytesOf(t.Context(), file, &url.URL{Scheme: "https", Host: "page.test"}, transport)
	if err == nil || blob != nil || !body.closed {
		t.Fatalf("oversized preview: blob=%v err=%v closed=%t", blob, err, body.closed)
	}
}

func TestBytesOfRejectsForeignOrCanceledRequests(t *testing.T) {
	origin := &url.URL{Scheme: "https", Host: "page.test"}
	address := DownloadRoutePath("s", "m", "/asset")
	transport := viewerTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("untrusted or canceled address reached transport")
		return nil, nil
	})
	for _, raw := range []string{"https://other.test" + address, "//other.test" + address, "http://page.test" + address, "https://user@page.test" + address, "/admin", DownloadRoutePrefix + "/%2e%2e/admin"} {
		file := &ViewedFile{URL: func(context.Context, DownloadLasts) (string, error) { return raw, nil }}
		if blob, err := BytesOf(t.Context(), file, origin, transport); err == nil || blob != nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	file := &ViewedFile{URL: func(context.Context, DownloadLasts) (string, error) {
		cancel()
		return address, nil
	}}
	if blob, err := BytesOf(ctx, file, origin, transport); !errors.Is(err, context.Canceled) || blob != nil {
		t.Fatalf("canceled signing: %+v, %v", blob, err)
	}
}
