package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A plugin's files must be removable while one of its assets is still being
// sent to a slow client. On Windows that fails if the handler keeps the file open.
func TestPluginAssetIsNotHeldOpenWhileServed(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "font.woff2")
	// Larger than the socket buffers, so the handler is still writing when the test removes the file.
	payload := make([]byte, 8<<20)
	for i := range payload {
		payload[i] = byte(i)
	}
	if err := os.WriteFile(asset, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		servePluginAsset(w, r, asset)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// Headers are in: the handler has read the file and is blocked sending the body.
	if err := os.Remove(asset); err != nil {
		t.Fatalf("remove the asset while it is being served: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil || len(got) != len(payload) || got[len(got)-1] != payload[len(payload)-1] {
		t.Fatalf("body after removal: %d bytes, err %v; want %d", len(got), err, len(payload))
	}
}

func TestPluginAssetRangeAndDirectory(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "a.css")
	if err := os.WriteFile(asset, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := asset
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		servePluginAsset(w, r, target)
	}))
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL, nil)
	req.Header.Set("Range", "bytes=2-5")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "2345" {
		t.Fatalf("range request = %d %q, want 206 \"2345\"", resp.StatusCode, body)
	}

	// A directory is not an asset: no listing, no redirect.
	target = dir
	resp, err = http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("directory = %d, want 404", resp.StatusCode)
	}
}
