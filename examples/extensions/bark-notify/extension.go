// SPDX-License-Identifier: MIT

// Package bark_notify pushes a Bark notification to an iPhone when a PiG run
// settles: the agent has answered and has no more work queued.
//
// Every setting is an extension flag, overridable per run (`pig --bark-sound=chime`)
// or in the environment. The device key is the only secret; it is read from the
// flag, then PIG_BARK_KEY, then BARK_KEY, then a key file.
package bark_notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
)

const defaultURL = "https://api.day.app"

// config is the resolved per-run configuration.
type config struct {
	Key           string
	URL           string
	Sound         string
	Level         string
	Group         string
	Volume        string
	MinSeconds    float64
	Call          bool
	NotifyAborted bool
	DryRun        bool
	Quiet         bool
}

// payload is the JSON body Bark accepts.
func (c config) payload(title, body string) map[string]any {
	out := map[string]any{"title": title, "body": body, "group": c.Group}
	if c.Sound != "" {
		out["sound"] = c.Sound
	}
	if c.Level != "" {
		out["level"] = c.Level
	}
	if c.Volume != "" {
		if vol, err := strconv.Atoi(c.Volume); err == nil {
			out["volume"] = vol
		}
	}
	if c.Call {
		out["call"] = "1"
	}
	return out
}

type notifier struct {
	mu       sync.Mutex
	runStart time.Time
	lastText string
}

func Extension() *sdk.Extension {
	e := sdk.New("bark-notify")
	n := &notifier{}

	e.Flag("bark-key", sdk.FlagOptions{Description: "Bark device key (default: $PIG_BARK_KEY, $BARK_KEY, then a key file)", Type: sdk.FlagString})
	e.Flag("bark-key-file", sdk.FlagOptions{Description: "File holding BARK_KEY=<key>", Type: sdk.FlagString})
	e.Flag("bark-url", sdk.FlagOptions{Description: "Bark server", Type: sdk.FlagString, Default: defaultURL})
	e.Flag("bark-sound", sdk.FlagOptions{Description: "Bark sound name", Type: sdk.FlagString, Default: "minuet"})
	e.Flag("bark-level", sdk.FlagOptions{Description: "active, timeSensitive or critical", Type: sdk.FlagString, Default: "critical"})
	e.Flag("bark-volume", sdk.FlagOptions{Description: "Alert volume 0-10 (critical alerts)", Type: sdk.FlagString, Default: "10"})
	e.Flag("bark-group", sdk.FlagOptions{Description: "Bark group", Type: sdk.FlagString, Default: "pig"})
	e.Flag("bark-min-seconds", sdk.FlagOptions{Description: "Skip runs shorter than this many seconds", Type: sdk.FlagString, Default: "0"})
	e.Flag("bark-call", sdk.FlagOptions{Description: "Repeat the ringtone for 30 s", Type: sdk.FlagBoolean, Default: false})
	e.Flag("bark-notify-aborted", sdk.FlagOptions{Description: "Also push runs that ended aborted", Type: sdk.FlagBoolean, Default: false})
	e.Flag("bark-quiet", sdk.FlagOptions{Description: "Silent banner: level active, no sound, no volume", Type: sdk.FlagBoolean, Default: false})
	e.Flag("bark-dry-run", sdk.FlagOptions{Description: "Log to stderr instead of sending", Type: sdk.FlagBoolean, Default: false})

	// agent_start/turn_end track the run so the push carries a summary of the
	// final answer. agent_settled is the "turn finished" signal: it fires once,
	// after retries and queued follow-ups.
	e.OnEvent("agent_start", func(_ sdk.Context, _ map[string]any) (any, error) {
		n.mu.Lock()
		n.runStart = time.Now()
		n.lastText = ""
		n.mu.Unlock()
		return nil, nil
	})

	e.OnEvent("turn_end", func(_ sdk.Context, data map[string]any) (any, error) {
		if text := messageText(data["message"]); text != "" {
			n.mu.Lock()
			n.lastText = text
			n.mu.Unlock()
		}
		return nil, nil
	})

	e.OnEvent("agent_settled", func(ctx sdk.Context, data map[string]any) (any, error) {
		cfg := loadConfig(ctx)
		aborted, _ := data["aborted"].(bool)
		if aborted && !cfg.NotifyAborted {
			return nil, nil
		}

		n.mu.Lock()
		started, text := n.runStart, n.lastText
		n.mu.Unlock()

		elapsed := time.Duration(0)
		if !started.IsZero() {
			elapsed = time.Since(started)
			if elapsed.Seconds() < cfg.MinSeconds {
				return nil, nil
			}
		}

		if err := notify(cfg, titleFor(ctx, aborted), summarise(text, elapsed, aborted)); err != nil {
			ctx.Notify("bark-notify: "+err.Error(), "warn")
			return nil, nil // a push failure never fails the run
		}
		return nil, nil
	})

	e.Command("bark-notify", "Send a test Bark push.", func(ctx sdk.Context, args string) error {
		body := strings.TrimSpace(args)
		if body == "" {
			body = "bark-notify test push"
		}
		cfg := loadConfig(ctx)
		if err := notify(cfg, titleFor(ctx, false), body); err != nil {
			ctx.Notify("bark-notify: "+err.Error(), "error")
			return err
		}
		ctx.Notify("bark-notify: push sent", "info")
		return nil
	})

	e.OnSessionStart(func(ctx sdk.Context, _ map[string]any) (any, error) {
		if loadConfig(ctx).Key == "" {
			ctx.SetStatus("bark-notify", "bark-notify: no Bark key")
		}
		return nil, nil
	})

	return e
}

// loadConfig resolves flags, then environment, then defaults.
func loadConfig(ctx sdk.Context) config {
	cfg := config{
		Key:           strings.TrimSpace(flagString(ctx, "bark-key", "")),
		URL:           flagString(ctx, "bark-url", defaultURL),
		Sound:         flagString(ctx, "bark-sound", "minuet"),
		Level:         flagString(ctx, "bark-level", "critical"),
		Group:         flagString(ctx, "bark-group", "pig"),
		Volume:        flagString(ctx, "bark-volume", "10"),
		Call:          flagBool(ctx, "bark-call", false),
		DryRun:        flagBool(ctx, "bark-dry-run", false),
		Quiet:         flagBool(ctx, "bark-quiet", false),
		NotifyAborted: flagBool(ctx, "bark-notify-aborted", false),
	}
	if raw := flagString(ctx, "bark-min-seconds", ""); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			cfg.MinSeconds = v
		}
	}
	if cfg.Quiet {
		cfg.Sound, cfg.Level, cfg.Volume = "", "active", ""
	}
	if cfg.Key == "" {
		cfg.Key = resolveKey(flagString(ctx, "bark-key-file", ""))
	}
	return cfg
}

// flagString prefers the flag, then its environment variable, then fallback.
func flagString(ctx sdk.Context, name, fallback string) string {
	if v, err := ctx.GetFlag(name); err == nil {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return envOr(envName(name), fallback)
}

// flagBool prefers the flag, then its environment variable (1/true/yes/on).
func flagBool(ctx sdk.Context, name string, fallback bool) bool {
	if v, err := ctx.GetFlag(name); err == nil {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	if raw, ok := os.LookupEnv(envName(name)); ok {
		return truthy(raw, fallback)
	}
	return fallback
}

// envName maps a flag name to its environment variable: bark-url -> PIG_BARK_URL.
func envName(flag string) string {
	return "PIG_" + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
}

func truthy(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// resolveKey finds the device key: environment, then an optional key file.
func resolveKey(keyFile string) string {
	for _, name := range []string{"PIG_BARK_KEY", "BARK_KEY"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
	}
	if keyFile != "" {
		if key := keyFromFile(keyFile); key != "" {
			return key
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return keyFromFile(filepath.Join(home, ".bark.env"))
	}
	return ""
}

// keyFromFile reads the first BARK_KEY/PIG_BARK_KEY line of a KEY=VALUE file.
func keyFromFile(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "BARK_KEY", "PIG_BARK_KEY":
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return ""
}

// notify posts one push.
func notify(cfg config, title, body string) error {
	encoded, err := json.Marshal(cfg.payload(title, body))
	if err != nil {
		return err
	}
	if cfg.DryRun {
		keyState := "set"
		if cfg.Key == "" {
			keyState = "missing"
		}
		fmt.Fprintf(os.Stderr, "bark-notify: dry run key=%s %s\n%s\n", keyState, title, encoded)
		return nil
	}
	if cfg.Key == "" {
		return fmt.Errorf("no Bark key: pass --bark-key, export BARK_KEY, or set --bark-key-file")
	}

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.URL, "/")+"/"+cfg.Key, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("bark request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("bark HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var reply struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &reply) == nil && reply.Code != 0 && reply.Code != 200 {
		return fmt.Errorf("bark code %d: %s", reply.Code, reply.Message)
	}
	return nil
}

// titleFor builds "<prefix>: <session name or cwd base>".
func titleFor(ctx sdk.Context, aborted bool) string {
	prefix := "PiG"
	if aborted {
		prefix += " (aborted)"
	}
	name := ""
	if n, err := ctx.GetSessionName(); err == nil && n != nil {
		name = strings.TrimSpace(*n)
	}
	if name == "" {
		name = filepath.Base(strings.TrimRight(ctx.Cwd(), "/"))
	}
	if name == "" || name == "." || name == string(filepath.Separator) {
		return prefix
	}
	return prefix + ": " + name
}

// summarise flattens the last assistant message into one notification line.
func summarise(text string, elapsed time.Duration, aborted bool) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		if aborted {
			text = "run aborted"
		} else {
			text = "run finished"
		}
	}
	const max = 280
	if r := []rune(text); len(r) > max {
		text = strings.TrimSpace(string(r[:max])) + "…"
	}
	if elapsed >= time.Second {
		text = fmt.Sprintf("%s (%s)", text, elapsed.Round(time.Second))
	}
	return text
}

// messageText pulls plain text out of an assistant message map.
func messageText(raw any) string {
	msg, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	if role, _ := msg["role"].(string); role != "" && role != "assistant" {
		return ""
	}
	switch content := msg["content"].(type) {
	case string:
		return strings.TrimSpace(content)
	case []any:
		var b strings.Builder
		for _, block := range content {
			m, ok := block.(map[string]any)
			if !ok {
				continue
			}
			if kind, _ := m["type"].(string); kind != "text" {
				continue
			}
			if t, _ := m["text"].(string); t != "" {
				if b.Len() > 0 {
					b.WriteString(" ")
				}
				b.WriteString(t)
			}
		}
		return strings.TrimSpace(b.String())
	}
	return ""
}
