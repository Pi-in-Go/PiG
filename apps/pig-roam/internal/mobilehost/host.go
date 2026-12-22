// Package mobilehost serves the private on-device UI. It deliberately does not
// mount the desktop router, worker launcher, plugin manager, or shell handlers.
package mobilehost

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mobilechat"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/terminals"
)

//go:embed web/*
var assets embed.FS

type connection struct {
	Origin string `json:"origin"`
	Mode   string `json:"mode"`
}

type Host struct {
	URL               string
	addr, prefix, dir string
	logo              []byte
	server            *http.Server
	mu                sync.Mutex
	state             connection
	chat              *mobilechat.Chat
	closed            bool
}

// Start binds only loopback. Other applications share that interface on a
// phone, so every path additionally requires a fresh unguessable capability.
func Start(dir string, logo []byte) (*Host, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	h := &Host{dir: dir, logo: logo, prefix: "/" + rand.Text() + "/"}
	raw, err := os.ReadFile(h.settingsPath())
	if err == nil {
		if err = json.Unmarshal(raw, &h.state); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h.addr = ln.Addr().String()
	h.URL = "http://" + h.addr + h.prefix
	h.server = &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	go h.server.Serve(ln)
	return h, nil
}

func (h *Host) Close() {
	_ = h.server.Close()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.chat != nil {
		_ = h.chat.Close()
		h.chat = nil
	}
}

func (h *Host) settingsPath() string { return filepath.Join(h.dir, "connection.json") }

// Credentials never pass through the launcher. The remote page redeems
// the pasted owner link and keeps its session in origin-isolated storage.
func (h *Host) save(next connection) error {
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	file := h.settingsPath()
	tmp := file + ".tmp"
	if err = os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, file); err != nil {
		return err
	}
	h.state = next
	return nil
}

func remote(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, "\\%") || strings.HasSuffix(u.Host, ":") {
		return nil, false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return nil, false
		}
	}
	return u, true
}

func (h *Host) CanNavigate(raw string) bool {
	if raw == h.URL || raw == "about:blank" {
		return true
	}
	u, ok := remote(raw)
	if !ok {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state.Mode == "remote" && strings.EqualFold("https://"+u.Host, h.state.Origin)
}

func respond(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}

func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	fail := func(code int, msg string) { respond(w, code, map[string]string{"error": msg}) }
	if r.Host != h.addr || !strings.HasPrefix(r.URL.Path, h.prefix) {
		http.NotFound(w, r)
		return
	}
	origin := r.Header.Get("Origin")
	if (origin != "" || r.Method == "POST") && origin != "http://"+h.addr {
		fail(403, "Invalid origin")
		return
	}
	route := strings.TrimPrefix(r.URL.Path, h.prefix)
	if r.Method == "GET" {
		switch route {
		case "", "app.css", "app.js":
			if route == "" {
				route = "index.html"
			}
			b, err := assets.ReadFile("web/" + route)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(route)))
			_, _ = w.Write(b)
		case "logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(h.logo)
		case "state":
			h.mu.Lock()
			state := h.state
			h.mu.Unlock()
			respond(w, 200, state)
		case "history":
			c := h.activeChat()
			if c == nil {
				fail(409, "Select embedded mode")
				return
			}
			messages, err := c.History(r.Context())
			if err != nil {
				fail(500, "Could not load history")
				return
			}
			respond(w, 200, messages)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "POST" {
		fail(405, "Method not allowed")
		return
	}
	var input struct{ URL, Provider, Model, Key, Text string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	d.DisallowUnknownFields()
	if r.Header.Get("Content-Type") != "application/json" || d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		fail(400, "Expected a JSON request up to 256 KiB")
		return
	}
	switch route {
	case "connect", "embedded", "forget":
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.closed {
			return
		}
		next := h.state
		result := map[string]any{"ok": true}
		switch route {
		case "connect":
			u, ok := remote(strings.TrimSpace(input.URL))
			if !ok || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
				fail(400, "Enter the HTTPS server root. Paste the owner link on the sign-in page.")
				return
			}
			if u.Port() == "443" {
				u.Host = strings.TrimSuffix(u.Host, ":443")
			}
			next = connection{Origin: "https://" + u.Host, Mode: "remote"}
			result = map[string]any{"url": u.String()}
		case "embedded":
			if h.chat == nil {
				chat, err := mobilechat.Open(h.dir)
				if err != nil {
					fail(500, "Could not open private chat storage")
					return
				}
				h.chat = chat
			}
			next.Mode = "embedded"
		case "forget":
			next = connection{}
		}
		if err := h.save(next); err != nil {
			fail(500, "Could not save connection")
			return
		}
		respond(w, 200, result)
	case "chat":
		c := h.activeChat()
		if c == nil {
			fail(409, "Select embedded mode")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		reply, err := c.Send(ctx, input.Provider, input.Model, input.Key, input.Text)
		if err != nil {
			fail(400, "Check the provider, model, API key and connection")
			return
		}
		respond(w, 200, reply)
	case "render":
		if h.activeChat() == nil {
			fail(409, "Select embedded mode")
			return
		}
		vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{Cols: 80, Rows: 24, Scrollback: 1000})
		defer vt.Free()
		vt.Write([]byte(input.Text))
		text := vt.Text()
		if vt.Err() != nil {
			fail(500, "Terminal preview failed")
			return
		}
		engine := "pure-go"
		if terminals.UsesWazero(vt) {
			engine = "ghostty-vt"
		}
		respond(w, 200, map[string]string{"text": text, "engine": engine})
	default:
		http.NotFound(w, r)
	}
}

func (h *Host) activeChat() *mobilechat.Chat {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state.Mode != "embedded" {
		return nil
	}
	return h.chat
}
