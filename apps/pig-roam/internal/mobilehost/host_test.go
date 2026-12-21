package mobilehost

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLauncherIsolation(t *testing.T) {
	dir := t.TempDir()
	start := func() *Host {
		h, err := Start(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	h := start()
	request := func(path, origin, body string, code int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequest(method, h.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if origin == "self" {
			origin = "http://" + req.Host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != code {
			t.Fatalf("%s: %d %s %v", path, resp.StatusCode, got, err)
		}
		if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "style-src 'self'") {
			t.Fatal("missing CSP")
		}
		return string(got)
	}
	request("state", "https://other.invalid", "", 403)
	request("connect", "", `{}`, 403)
	request("connect", "https://other.invalid", `{}`, 403)
	for _, raw := range []string{"http://host", "https://owner:pass@host", "https://host/?token=key", "https://host/#token", "https://host/other", "https://host:99999", "file:///private", "javascript:alert(1)", "https://host\\@other.invalid"} {
		b, _ := json.Marshal(map[string]string{"url": raw})
		request("connect", "self", string(b), 400)
	}
	link := "https://host.example:8799/_p4/sign-in/owner/#one-time-token"
	request("connect", "self", `{"url":"`+link+`"}`, 400)
	request("connect", "self", `{"url":"https://host.example:8799"}`, 200)
	if !h.CanNavigate(link) || h.CanNavigate("https://host.example:8799.evil.invalid") || h.CanNavigate("https://other.invalid/") {
		t.Fatal("navigation escaped selected origin")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "connection.json"))
	if err != nil || bytes.Contains(raw, []byte("one-time-token")) {
		t.Fatalf("unsafe saved connection: %v", err)
	}
	old := h.URL
	h.Close()
	h = start()
	if old == h.URL || !strings.Contains(request("state", "", "", 200), "https://host.example:8799") {
		t.Fatal("expected restored origin with fresh launcher capability")
	}
	request("forget", "self", `{}`, 200)
	if strings.Contains(request("state", "", "", 200), "host.example") {
		t.Fatal("server not forgotten")
	}
	request("embedded", "self", `{}`, 200)
	request("history", "", "", 200)
	request("chat", "self", `{"provider":"unknown","model":"bad","text":"hello","key":"fake"}`, 400)
	for _, route := range []string{"api/chat/shell", "api/terminals", "api/fleet", "api/plugins/apply"} {
		request(route, "self", `{}`, 404)
	}
	rendered := request("render", "self", `{"text":"\u001b[32mGreen\u001b[0m"}`, 200)
	if !strings.Contains(rendered, "Green") || !strings.Contains(rendered, "ghostty-vt") || strings.Contains(rendered, "[32m") {
		t.Fatal(rendered)
	}
}
