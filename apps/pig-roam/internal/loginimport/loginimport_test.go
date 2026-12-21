package loginimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/shellenv"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ---------------------------------------------------------------------------
// env-variables tests (ports test/env-variables.test.ts + PiG ai.FindEnvKeys parity)
// ---------------------------------------------------------------------------

func TestAPIKeyVariables(t *testing.T) {
	if got := APIKeyVariables("openai"); !slices.Equal(got, []string{"OPENAI_API_KEY"}) {
		t.Fatalf("openai = %+v", got)
	}
	if got := APIKeyVariables("qwen-token-plan"); !slices.Equal(got, []string{"QWEN_TOKEN_PLAN_TEAM_API_KEY", "QWEN_TOKEN_PLAN_API_KEY"}) {
		t.Fatalf("qwen-token-plan = %+v", got)
	}
	if got := APIKeyVariables("anthropic"); !slices.Equal(got, []string{"ANTHROPIC_OAUTH_TOKEN", "ANTHROPIC_API_KEY"}) {
		t.Fatalf("anthropic = %+v", got)
	}
	if got := APIKeyVariables("amazon-bedrock"); len(got) != 0 {
		t.Fatalf("amazon-bedrock = %+v, want empty", got)
	}

	// Verify 100% parity with PiG ai.FindEnvKeys across all 43 built-in providers.
	allSetEnv := make(map[string]string)
	for _, vars := range providerAPIKeyVars {
		for _, v := range vars {
			allSetEnv[v] = "set"
		}
	}
	allSetEnv["ANTHROPIC_AUTH_TOKEN"] = "set"

	for _, bp := range providers.BuiltInProviders {
		pt := string(providers.ProviderTypeOf(bp))
		aiKeys := ai.FindEnvKeys(pt, allSetEnv)
		if pt == "anthropic" {
			var filtered []string
			for _, k := range aiKeys {
				if k != "ANTHROPIC_AUTH_TOKEN" {
					filtered = append(filtered, k)
				}
			}
			aiKeys = filtered
		}
		got := APIKeyVariables(pt)
		if !slices.Equal(got, aiKeys) {
			t.Fatalf("provider %q: APIKeyVariables=%+v, ai.FindEnvKeys=%+v", pt, got, aiKeys)
		}
	}
}

// ---------------------------------------------------------------------------
// found tests (ports test/found.test.ts)
// ---------------------------------------------------------------------------

func TestDedupe(t *testing.T) {
	inEnv := func(id, key, variable string) Candidate {
		return Candidate{
			ProviderType: providers.ProviderTypeID(id),
			Source:       FoundSource{Kind: FoundSourceEnv, Variable: variable},
			Secret:       key,
			Credential:   map[string]any{"type": "api_key", "key": key},
		}
	}
	inPi := func(id, key string) Candidate {
		return Candidate{
			ProviderType: providers.ProviderTypeID(id),
			Source:       FoundSource{Kind: FoundSourcePi},
			Secret:       key,
			Credential:   map[string]any{"type": "api_key", "key": key},
		}
	}

	t.Run("merges same key across places with env source first", func(t *testing.T) {
		res := Dedupe([]Candidate{
			inPi("anthropic", "sk-ant-1234"),
			inEnv("anthropic", "sk-ant-1234", "ANTHROPIC_API_KEY"),
		})
		if len(res.Rows) != 1 {
			t.Fatalf("len(rows) = %d, want 1", len(res.Rows))
		}
		wantSources := []FoundSource{
			{Kind: FoundSourceEnv, Variable: "ANTHROPIC_API_KEY"},
			{Kind: FoundSourcePi},
		}
		if !reflect.DeepEqual(res.Rows[0].Sources, wantSources) || res.Rows[0].Last4 != "1234" {
			t.Fatalf("row[0] = %+v", res.Rows[0])
		}
	})

	t.Run("deduplicates identical env variable from login shell and process env", func(t *testing.T) {
		res := Dedupe([]Candidate{
			inEnv("anthropic", "sk-ant-1234", "ANTHROPIC_API_KEY"),
			inEnv("anthropic", "sk-ant-1234", "ANTHROPIC_API_KEY"),
			inPi("anthropic", "sk-ant-1234"),
		})
		wantSources := []FoundSource{
			{Kind: FoundSourceEnv, Variable: "ANTHROPIC_API_KEY"},
			{Kind: FoundSourcePi},
		}
		if !reflect.DeepEqual(res.Rows[0].Sources, wantSources) {
			t.Fatalf("sources = %+v", res.Rows[0].Sources)
		}
	})

	t.Run("separates distinct keys for same provider with env first", func(t *testing.T) {
		res := Dedupe([]Candidate{
			inPi("openai", "sk-pi-aaaa"),
			inEnv("openai", "sk-env-bbbb", "OPENAI_API_KEY"),
		})
		if len(res.Rows) != 2 || res.Rows[0].Last4 != "bbbb" || res.Rows[1].Last4 != "aaaa" {
			t.Fatalf("rows = %+v", res.Rows)
		}
	})

	t.Run("keeps credentials by row ID and never leaks secrets into rows", func(t *testing.T) {
		res := Dedupe([]Candidate{
			inPi("anthropic", "sk-ant-1234"),
			inEnv("openai", "sk-oai-9999", "OPENAI_API_KEY"),
		})
		if !reflect.DeepEqual(res.Credentials[res.Rows[0].Row], map[string]any{"type": "api_key", "key": "sk-oai-9999"}) {
			t.Fatalf("cred[0] = %+v", res.Credentials[res.Rows[0].Row])
		}
		if !reflect.DeepEqual(res.Credentials[res.Rows[1].Row], map[string]any{"type": "api_key", "key": "sk-ant-1234"}) {
			t.Fatalf("cred[1] = %+v", res.Credentials[res.Rows[1].Row])
		}
		raw, err := json.Marshal(res.Rows)
		if err != nil {
			t.Fatalf("marshal rows: %v", err)
		}
		if strings.Contains(string(raw), "sk-ant-1234") || strings.Contains(string(raw), "sk-oai-9999") {
			t.Fatalf("secret leaked into serialized rows: %s", string(raw))
		}
		if Redact("sk-ant-1234") != "…1234" {
			t.Fatalf("Redact = %q", Redact("sk-ant-1234"))
		}
	})
}

// ---------------------------------------------------------------------------
// messages tests (ports test/messages.test.ts)
// ---------------------------------------------------------------------------

func TestMessagesCatalog(t *testing.T) {
	if Messages.Namespace != PluginName {
		t.Fatalf("namespace = %q", Messages.Namespace)
	}
	textKeys := []string{
		MsgPlugin, MsgTitle, MsgWhy, MsgLook, MsgLooking, MsgNothing,
		MsgAPIKey, MsgFollows, MsgCopy, MsgFromPi, MsgImport, MsgGone,
	}
	for _, k := range textKeys {
		got, err := Messages.T(k)
		if err != nil || got == "" {
			t.Fatalf("Messages.T(%q) = %q, err=%v", k, got, err)
		}
	}
	if got, err := Messages.T(MsgFromVariable, "OPENAI_API_KEY"); err != nil || got != "From OPENAI_API_KEY" {
		t.Fatalf("fromVariable = %q, err=%v", got, err)
	}
	if got, err := Messages.T(MsgFromPi); err != nil || got != "Pi / PiG auth.json" {
		t.Fatalf("fromPi = %q, err=%v", got, err)
	}
	if got, err := Messages.T(MsgAlsoIn, "Pi / PiG auth.json"); err != nil || got != "Also in Pi / PiG auth.json" {
		t.Fatalf("alsoIn = %q, err=%v", got, err)
	}
	if got, err := Messages.T(MsgKeyEnding, "1234"); err != nil || got != "…1234" {
		t.Fatalf("keyEnding = %q, err=%v", got, err)
	}
	if got, err := Messages.T(MsgImported, 1); err != nil || got != "1 login imported." {
		t.Fatalf("imported(1) = %q, err=%v", got, err)
	}
	if got, err := Messages.T(MsgImported, 3); err != nil || got != "3 logins imported." {
		t.Fatalf("imported(3) = %q, err=%v", got, err)
	}
	if msg := Message(MsgLook); msg.Namespace != PluginName || msg.Key != MsgLook {
		t.Fatalf("Message = %+v", msg)
	}
}

// ---------------------------------------------------------------------------
// sources tests (ports test/sources.test.ts using t.TempDir() only)
// ---------------------------------------------------------------------------

func TestReadLoginsSources(t *testing.T) {
	pts := []providers.ProviderTypeID{"anthropic", "openai", "google"}

	writeAuth := func(t *testing.T, dir string, body any) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal auth: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), raw, 0o600); err != nil {
			t.Fatalf("write auth.json: %v", err)
		}
	}

	t.Run("login shell keys, asked only by pi-ai names", func(t *testing.T) {
		home := t.TempDir()
		var asked [][]string
		shellHas := map[string]string{"ANTHROPIC_API_KEY": "sk-ant-env-1234", "UNRELATED_TOKEN": "nope"}
		readShell := func(_ context.Context, names []string) (map[string]string, error) {
			asked = append(asked, append([]string(nil), names...))
			out := make(map[string]string)
			for _, n := range names {
				if v, ok := shellHas[n]; ok {
					out[n] = v
				}
			}
			return out, nil
		}
		got := ReadLogins(context.Background(), pts, readShell, SourcesConfig{
			ProcessEnv: map[string]string{},
			HomeDir:    home,
		})
		if len(got) != 1 || got[0].ProviderType != "anthropic" || got[0].Secret != "sk-ant-env-1234" || got[0].Source.Variable != "ANTHROPIC_API_KEY" {
			t.Fatalf("got = %+v", got)
		}
		if len(asked) != 1 || slices.Contains(asked[0], "UNRELATED_TOKEN") || !slices.Contains(asked[0], "OPENAI_API_KEY") {
			t.Fatalf("asked = %+v", asked)
		}
	})

	t.Run("process env after login shell, resilient to broken login shell, skips ANTHROPIC_AUTH_TOKEN", func(t *testing.T) {
		home := t.TempDir()
		shellHas := map[string]string{"ANTHROPIC_API_KEY": "sk-ant-env-1234", "ANTHROPIC_AUTH_TOKEN": "proxy-bearer"}
		readShell := func(_ context.Context, names []string) (map[string]string, error) {
			out := make(map[string]string)
			for _, n := range names {
				if v, ok := shellHas[n]; ok {
					out[n] = v
				}
			}
			return out, nil
		}
		got := ReadLogins(context.Background(), pts, readShell, SourcesConfig{
			ProcessEnv: map[string]string{"OPENAI_API_KEY": "sk-oai-server-5555", "ANTHROPIC_AUTH_TOKEN": "proxy-bearer"},
			HomeDir:    home,
		})
		if len(got) != 2 || got[0].Secret != "sk-ant-env-1234" || got[1].Secret != "sk-oai-server-5555" {
			t.Fatalf("got = %+v", got)
		}

		brokenShell := func(_ context.Context, _ []string) (map[string]string, error) {
			return nil, errors.New("shell-env: failed")
		}
		got2 := ReadLogins(context.Background(), pts, brokenShell, SourcesConfig{
			ProcessEnv: map[string]string{"OPENAI_API_KEY": "sk-oai-server-5555"},
			HomeDir:    home,
		})
		if len(got2) != 1 || got2[0].Secret != "sk-oai-server-5555" {
			t.Fatalf("got2 = %+v", got2)
		}

		got3 := ReadLogins(context.Background(), pts, func(_ context.Context, _ []string) (map[string]string, error) {
			return map[string]string{"ANTHROPIC_AUTH_TOKEN": "proxy-bearer"}, nil
		}, SourcesConfig{
			ProcessEnv: map[string]string{"ANTHROPIC_AUTH_TOKEN": "proxy-bearer"},
			HomeDir:    home,
		})
		if len(got3) != 0 {
			t.Fatalf("ANTHROPIC_AUTH_TOKEN alone yielded %+v", got3)
		}
	})

	t.Run("reads auth.json API keys only, respects PI_CODING_AGENT_DIR and tilde, ignores malformed", func(t *testing.T) {
		home := t.TempDir()
		writeAuth(t, filepath.Join(home, ".pi", "agent"), map[string]any{
			"openai":    map[string]any{"type": "api_key", "key": "sk-openai-5678"},
			"anthropic": map[string]any{"type": "oauth", "access": "access", "refresh": "refresh-9999", "expires": 1},
			"google":    map[string]any{"type": "api_key", "env": map[string]any{"GEMINI_API_KEY": "GEMINI_API_KEY"}},
			"unknown":   map[string]any{"type": "api_key", "key": "sk-other"},
		})
		got := ReadLogins(context.Background(), pts, nil, SourcesConfig{ProcessEnv: map[string]string{}, HomeDir: home})
		if len(got) != 1 || got[0].ProviderType != "openai" || got[0].Source.Kind != FoundSourcePi || got[0].Secret != "sk-openai-5678" {
			t.Fatalf("auth.json got = %+v", got)
		}

		moved := filepath.Join(t.TempDir(), "elsewhere")
		writeAuth(t, moved, map[string]any{"openai": map[string]any{"type": "api_key", "key": "sk-moved-0000"}})
		gotMoved := ReadLogins(context.Background(), pts, nil, SourcesConfig{
			ProcessEnv: map[string]string{"PI_CODING_AGENT_DIR": moved},
			HomeDir:    home,
		})
		if len(gotMoved) != 1 || gotMoved[0].Secret != "sk-moved-0000" {
			t.Fatalf("moved got = %+v", gotMoved)
		}

		writeAuth(t, filepath.Join(home, "elsewhere"), map[string]any{"openai": map[string]any{"type": "api_key", "key": "sk-tilde-0000"}})
		gotTilde := ReadLogins(context.Background(), pts, nil, SourcesConfig{
			ProcessEnv: map[string]string{"PI_CODING_AGENT_DIR": "~/elsewhere"},
			HomeDir:    home,
		})
		if len(gotTilde) != 1 || gotTilde[0].Secret != "sk-tilde-0000" {
			t.Fatalf("tilde got = %+v", gotTilde)
		}

		// Malformed auth.json gives nothing.
		if err := os.WriteFile(filepath.Join(home, ".pi", "agent", "auth.json"), []byte("{ not json"), 0o600); err != nil {
			t.Fatalf("write malformed: %v", err)
		}
		gotMalformed := ReadLogins(context.Background(), pts, nil, SourcesConfig{
			ProcessEnv: map[string]string{"PI_CODING_AGENT_DIR": ""},
			HomeDir:    home,
		})
		if len(gotMalformed) != 0 {
			t.Fatalf("malformed got = %+v", gotMalformed)
		}
	})
}

// ---------------------------------------------------------------------------
// env-follow & server Chord host tests (ports test/env-follow.test.ts & test/server.test.ts)
// ---------------------------------------------------------------------------

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition")
}

func TestEnvFollowWithStandIns(t *testing.T) {
	ctx := context.Background()

	var mu sync.Mutex
	shellHeld := map[string]string{"OPENAI_API_KEY": "sk-1"}
	shellFollowed := map[string][]string{}
	shellStopped := false

	envVariables := []string{"OPENAI_API_KEY"}
	type keyChange struct {
		variable string
		key      string
	}
	var handed []keyChange
	var notFollowed [][]string
	var logged []string

	// Stand-in ShellEnv + Registry
	standInShellFacet := func() host.Facet {
		return host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			if err := fh.Serve(
				base.EraseRegistry(shellenv.ShellVariableFollowers),
				registries.RegistryProvider[[]shellenv.ShellVariableFollower, *shellenv.OrderedMap[string, shellenv.TableItem[shellenv.ShellVariableFollower]]]{
					Compose: shellenv.ComposeFollowers,
				}.Erase(),
				host.ServeOptions{},
			); err != nil {
				return err
			}
			return fh.Serve(
				shellenv.ShellEnv,
				host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
					reg := self.Registry(base.EraseRegistry(shellenv.ShellVariableFollowers))
					var liveMu sync.Mutex
					var liveCtx host.Ctx
					self.OnLive(func(c host.Ctx) *host.Handled {
						liveMu.Lock()
						liveCtx = c
						liveMu.Unlock()
						return nil
					})
					_ = reg
					_ = liveCtx
					return contracts.MembersImplementation{
						Methods: map[string]contracts.MethodFunction{
							"read": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
								obj, _ := args.(*delta.JsonObject)
								raw, _ := obj.Value("names").([]any)
								out := delta.NewJsonObject(len(raw))
								mu.Lock()
								for _, r := range raw {
									if name, ok := r.(string); ok {
										if v, has := shellHeld[name]; has {
											out.Set(name, v)
										}
									}
								}
								mu.Unlock()
								return out, nil
							},
							"follow": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
								obj, _ := args.(*delta.JsonObject)
								follower, _ := obj.Value("follower").(string)
								raw, _ := obj.Value("names").([]any)
								list := make([]string, 0, len(raw))
								for _, r := range raw {
									if s, ok := r.(string); ok {
										list = append(list, s)
									}
								}
								sort.Strings(list)
								mu.Lock()
								if len(list) == 0 {
									delete(shellFollowed, follower)
								} else {
									shellFollowed[follower] = list
								}
								mu.Unlock()
								return nil, nil
							},
						},
					}, nil
				}),
				host.ServeOptions{},
			)
		})
	}

	standInEnvLoginsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(
			EnvLogins,
			host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
				return contracts.MembersImplementation{
					Methods: map[string]contracts.MethodFunction{
						"variables": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							mu.Lock()
							out := make([]any, len(envVariables))
							for i, v := range envVariables {
								out[i] = v
							}
							mu.Unlock()
							return out, nil
						},
						"keyChanged": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := args.(*delta.JsonObject)
							v, _ := obj.Value("variable").(string)
							k, _ := obj.Value("key").(string)
							mu.Lock()
							handed = append(handed, keyChange{variable: v, key: k})
							mu.Unlock()
							return true, nil
						},
						"notFollowed": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							obj, _ := args.(*delta.JsonObject)
							raw, _ := obj.Value("variables").([]any)
							list := make([]string, 0, len(raw))
							for _, r := range raw {
								if s, ok := r.(string); ok {
									list = append(list, s)
								}
							}
							mu.Lock()
							notFollowed = append(notFollowed, list)
							mu.Unlock()
							return nil, nil
						},
					},
				}, nil
			}),
			host.ServeOptions{},
		)
	})

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: delta.JsonObjectOf("kind", "server"),
		OnError:   func(e host.HostError) { t.Errorf("host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	logFn := func(line string) {
		mu.Lock()
		logged = append(logged, line)
		mu.Unlock()
	}

	loginFacet := ServerFacet(ServerFacetOptions{
		IsOwner: func(p string) bool { return p == "owner-1" },
		Log:     logFn,
	})
	report, err := h.Load([]host.HostFacet{
		{Name: shellenv.PluginName, Facet: standInShellFacet()},
		{Name: providers.PluginName, Facet: standInEnvLoginsFacet},
		{Name: PluginName, Facet: loginFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	// 1. Follows every variable a login follows from its start.
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(shellFollowed[EnvFollower], []string{"OPENAI_API_KEY"})
	})

	// 2. changed delivers new value to EnvLogins.keyChanged, refresh replays last value & follows new vars.
	efRef, err := h.Get(ctx, EnvFollow, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get EnvFollow: %v", err)
	}
	defer efRef.Release()

	if _, err := efRef.Call("changed", delta.JsonObjectOf("variable", "OPENAI_API_KEY", "value", "sk-2"), ctx); err != nil {
		t.Fatalf("changed sk-2: %v", err)
	}
	mu.Lock()
	if len(handed) == 0 || handed[len(handed)-1] != (keyChange{variable: "OPENAI_API_KEY", key: "sk-2"}) {
		t.Fatalf("handed = %+v", handed)
	}
	envVariables = []string{"OPENAI_API_KEY", "GEMINI_API_KEY"}
	beforeRefresh := len(handed)
	mu.Unlock()

	if _, err := efRef.Call("refresh", delta.NewJsonObject(0), ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(shellFollowed[EnvFollower], []string{"GEMINI_API_KEY", "OPENAI_API_KEY"})
	})
	mu.Lock()
	if !slices.Equal(handed[beforeRefresh:], []keyChange{{variable: "OPENAI_API_KEY", key: "sk-2"}}) {
		t.Fatalf("replayed after refresh = %+v", handed[beforeRefresh:])
	}
	beforeUnset := len(handed)
	mu.Unlock()

	// 3. Unset variable changes nothing, logs once, and never logs any key value.
	if _, err := efRef.Call("changed", delta.JsonObjectOf("variable", "OPENAI_API_KEY", "value", nil), ctx); err != nil {
		t.Fatalf("changed nil 1: %v", err)
	}
	if _, err := efRef.Call("changed", delta.JsonObjectOf("variable", "OPENAI_API_KEY", "value", nil), ctx); err != nil {
		t.Fatalf("changed nil 2: %v", err)
	}
	mu.Lock()
	if len(handed) != beforeUnset {
		t.Fatalf("unset variable handed key change: %+v", handed[beforeUnset:])
	}
	unsetCount := 0
	for _, l := range logged {
		if strings.Contains(l, "OPENAI_API_KEY is not set") {
			unsetCount++
		}
		if strings.Contains(l, "sk-") {
			t.Fatalf("secret leaked in log: %s", l)
		}
	}
	if unsetCount != 1 {
		t.Fatalf("unsetCount = %d, want 1", unsetCount)
	}
	mu.Unlock()

	// 4. notFollowed propagates to EnvLogins.notFollowed and repeats on refresh.
	if _, err := efRef.Call("notFollowed", delta.JsonObjectOf("variables", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("notFollowed: %v", err)
	}
	_ = shellStopped
	mu.Lock()
	if len(notFollowed) != 1 || !slices.Equal(notFollowed[0], []string{"OPENAI_API_KEY"}) {
		t.Fatalf("notFollowed = %+v", notFollowed)
	}
	mu.Unlock()
	if _, err := efRef.Call("refresh", delta.NewJsonObject(0), ctx); err != nil {
		t.Fatalf("refresh after notFollowed: %v", err)
	}
	mu.Lock()
	if len(notFollowed) != 2 || !slices.Equal(notFollowed[1], []string{"OPENAI_API_KEY"}) {
		t.Fatalf("notFollowed after refresh = %+v", notFollowed)
	}
	envVariables = []string{"OPENAI_API_KEY", "XAI_API_KEY"}
	mu.Unlock()

	// 5. Reload follows new variables again.
	efRef.Release()
	if _, err := h.Reload([]host.HostFacet{
		{Name: shellenv.PluginName, Facet: standInShellFacet()},
		{Name: providers.PluginName, Facet: standInEnvLoginsFacet},
		{Name: PluginName, Facet: ServerFacet(ServerFacetOptions{IsOwner: func(p string) bool { return p == "owner-1" }, Log: logFn})},
	}, ctx, host.ReloadOptions{}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(shellFollowed[EnvFollower], []string{"OPENAI_API_KEY", "XAI_API_KEY"})
	})
}

func TestLoginImportServerEndToEnd(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	// Write synthetic auth.json with OpenAI API key + Anthropic OAuth subscription.
	agentDir := filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatalf("mkdir agentDir: %v", err)
	}
	authBytes, err := json.Marshal(map[string]any{
		"openai":    map[string]any{"type": "api_key", "key": "sk-openai-5678"},
		"anthropic": map[string]any{"type": "oauth", "access": "access", "refresh": "refresh-7777", "expires": 1},
	})
	if err != nil {
		t.Fatalf("marshal auth.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "auth.json"), authBytes, 0o600); err != nil {
		t.Fatalf("write auth.json: %v", err)
	}
	var mu sync.Mutex
	var registryKey string
	var registryChanged func()
	setShellKey := func(key string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			mu.Lock()
			registryKey = key
			changed := registryChanged
			mu.Unlock()
			if changed != nil {
				changed()
			}
			return
		}
		profile := filepath.Join(home, ".profile")
		if err := os.WriteFile(profile, []byte("export ANTHROPIC_API_KEY="+key+"\n"), 0o600); err != nil {
			t.Fatalf("write .profile: %v", err)
		}
	}
	setShellKey("sk-ant-env-1234")

	type heldRecord struct {
		person     string
		flow       string
		credential any
		source     *FoundSource
	}
	heldRecords := map[string]heldRecord{}
	attemptSeq := 0
	var envVars []string
	var followedKey string
	waitForKey := func(key string) {
		t.Helper()
		waitUntil(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return followedKey == key
		})
	}

	setup := func() shellenv.ShellSetup {
		if runtime.GOOS == "windows" {
			// Exercise the registry reader without querying or changing the user's registry.
			return shellenv.ShellSetup{
				Platform: "windows",
				Home:     home,
				Env:      map[string]string{"USERPROFILE": home},
				Run: func(_ context.Context, file string, args []string, _ map[string]string, _ string) (shellenv.ShellOutput, error) {
					if file != "reg" || !slices.Equal(args, []string{"query", `HKCU\Environment`}) {
						return shellenv.ShellOutput{}, nil
					}
					mu.Lock()
					key := registryKey
					mu.Unlock()
					return shellenv.ShellOutput{Stdout: []byte("    ANTHROPIC_API_KEY    REG_SZ    " + key + "\r\n")}, nil
				},
			}
		}
		return shellenv.ShellSetup{
			Platform: "darwin",
			Shell:    "/bin/sh",
			Home:     home,
			Env:      map[string]string{"PATH": os.Getenv("PATH"), "HOME": home},
			Run:      shellenv.RunShellOS,
		}
	}

	openHost := func(t *testing.T) host.Host {
		t.Helper()
		srvAddr := base.ServerAddress()
		h, err := host.CreateHost(host.HostOptions{
			Address:   &srvAddr,
			Principal: delta.JsonObjectOf("kind", "server"),
			OnError:   func(e host.HostError) { t.Errorf("host error: %+v", e) },
		})
		if err != nil {
			t.Fatalf("CreateHost: %v", err)
		}

		shellFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return shellenv.ServeShellEnv(fh, setup, func() shellenv.WatchDeps {
				d := shellenv.SystemWatchDeps(setup())
				if runtime.GOOS == "windows" {
					d.WatchRegistry = func(handlers shellenv.RegistryHandlers) shellenv.RegistryWatch {
						mu.Lock()
						registryChanged = handlers.Line
						mu.Unlock()
						return fakeWatch{}
					}
					return d
				}
				origWatch := d.WatchFolder
				d.WatchFolder = func(folder string, onEvent func(shellenv.FolderEvent)) shellenv.WatchStart {
					res := origWatch(folder, onEvent)
					if (folder == "/etc" || folder == "/private/etc") && res.Kind == shellenv.WatchStartFailed && res.Code == "EACCES" {
						return shellenv.WatchStart{Kind: shellenv.WatchStartWatching, Watch: fakeWatch{}}
					}
					return res
				}
				return d
			})
		})

		envLoginsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			return fh.Serve(
				EnvLogins,
				host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
					return contracts.MembersImplementation{
						Methods: map[string]contracts.MethodFunction{
							"variables": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
								mu.Lock()
								out := make([]any, len(envVars))
								for i, v := range envVars {
									out[i] = v
								}
								mu.Unlock()
								return out, nil
							},
							"keyChanged": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
								obj, _ := args.(*delta.JsonObject)
								v, _ := obj.Value("variable").(string)
								if v == "ANTHROPIC_API_KEY" {
									mu.Lock()
									followedKey, _ = obj.Value("key").(string)
									mu.Unlock()
								}
								return true, nil
							},
							"notFollowed": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
								return nil, nil
							},
						},
					}, nil
				}),
				host.ServeOptions{},
			)
		})

		loginFacet := ServerFacet(ServerFacetOptions{
			IsOwner: func(p string) bool { return p == "owner-1" },
			SourcesConfig: &SourcesConfig{
				ProcessEnv: map[string]string{},
				HomeDir:    home,
			},
			HoldSignIn: func(_ context.Context, person, flow string, credential any, source *FoundSource) (string, error) {
				mu.Lock()
				attemptSeq++
				id := "attempt-" + string(rune('0'+attemptSeq))
				var srcCopy *FoundSource
				if source != nil {
					s := *source
					srcCopy = &s
				}
				heldRecords[id] = heldRecord{person: person, flow: flow, credential: credential, source: srcCopy}
				mu.Unlock()
				return id, nil
			},
		})

		report, err := h.Load([]host.HostFacet{
			{Name: shellenv.PluginName, Facet: shellFacet},
			{Name: providers.PluginName, Facet: envLoginsFacet},
			{Name: PluginName, Facet: loginFacet},
		}, ctx)
		if err != nil || len(report.Failed) > 0 {
			_ = h.Close(ctx)
			t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
		}
		return h
	}

	h := openHost(t)
	closeHost := sync.OnceFunc(func() { _ = h.Close(ctx) })
	defer closeHost()
	ownerPrincipal := delta.JsonObjectOf("kind", "person", "person", "owner-1", "name", "Owner")
	otherPrincipal := delta.JsonObjectOf("kind", "person", "person", "ann", "name", "Ann")
	workerPrincipal := delta.JsonObjectOf("kind", "worker", "session", "s1")

	// 1. Non-owner person and worker are refused.
	for _, p := range []data.Principal{otherPrincipal, workerPrincipal} {
		_, err := h.Root(func(rc host.Ctx) (any, error) {
			return rc.Get(LoginImport, delta.NewJsonObject(0), host.GetOptions{})
		}, ctx, host.RootOptions{Principal: p})
		if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok {
			t.Fatalf("expected forbidden for %v, got %v", p, err)
		}
	}

	// 2. Owner find returns redacted rows without subscription or secrets, hold works once.
	// Root runs on Chord's loop. Return failures to the test goroutine; Fatal would exit the loop.
	_, err = h.Root(func(rc host.Ctx) (any, error) {
		imp, err := rc.Get(LoginImport, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get LoginImport: %w", err)
		}
		res, err := imp.Call("find", delta.NewJsonObject(0), rc)
		if err != nil {
			return nil, fmt.Errorf("find: %w", err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			return nil, fmt.Errorf("marshal find result: %w", err)
		}
		output := string(raw)
		if strings.Contains(output, "sk-ant-env-1234") || strings.Contains(output, "sk-openai-5678") || strings.Contains(output, "refresh-7777") {
			return nil, errors.New("secret leaked in find output")
		}
		arr, _ := res.([]any)
		if len(arr) != 2 {
			return nil, fmt.Errorf("len(found) = %d, want 2 (%v)", len(arr), arr)
		}
		var anthropicRow, openaiRow string
		for _, item := range arr {
			obj := item.(*delta.JsonObject)
			pt, _ := obj.Value("providerType").(string)
			rowID, _ := obj.Value("row").(string)
			last4, _ := obj.Value("last4").(string)
			if pt == "anthropic" && last4 == "1234" {
				anthropicRow = rowID
			}
			if pt == "openai" && last4 == "5678" {
				openaiRow = rowID
			}
		}
		if anthropicRow == "" || openaiRow == "" {
			return nil, fmt.Errorf("missing expected rows: %v", arr)
		}

		heldRes, err := imp.Call("hold", delta.JsonObjectOf("rows", []any{anthropicRow, openaiRow}), rc)
		if err != nil {
			return nil, fmt.Errorf("hold: %w", err)
		}
		heldArr := heldRes.([]any)
		if len(heldArr) != 2 {
			return nil, fmt.Errorf("len(held) = %d, want 2", len(heldArr))
		}
		h0 := heldArr[0].(*delta.JsonObject)
		h1 := heldArr[1].(*delta.JsonObject)
		if h0.Value("kind") != "held" || h1.Value("kind") != "held" {
			return nil, fmt.Errorf("held = %v", heldArr)
		}

		// Verify held records: anthropic has env source, openai has nil source (copy).
		mu.Lock()
		rec0 := heldRecords[h0.Value("attempt").(string)]
		rec1 := heldRecords[h1.Value("attempt").(string)]
		mu.Unlock()
		if rec0.flow != "p4.providers.anthropic" || rec0.source == nil || rec0.source.Variable != "ANTHROPIC_API_KEY" {
			return nil, fmt.Errorf("anthropic flow = %q, source = %+v", rec0.flow, rec0.source)
		}
		if rec1.flow != "p4.providers.openai" || rec1.source != nil {
			return nil, fmt.Errorf("openai flow = %q, source = %+v", rec1.flow, rec1.source)
		}

		// Second hold on same rows refuses with reason "gone".
		secondRes, err := imp.Call("hold", delta.JsonObjectOf("rows", []any{anthropicRow}), rc)
		if err != nil {
			return nil, fmt.Errorf("second hold: %w", err)
		}
		secondArr := secondRes.([]any)
		if len(secondArr) != 1 {
			return nil, fmt.Errorf("second hold = %v, want one refusal", secondArr)
		}
		s0 := secondArr[0].(*delta.JsonObject)
		if s0.Value("kind") != "refused" || s0.Value("reason") != "gone" {
			return nil, fmt.Errorf("second hold = %v", s0)
		}

		// Mark the variable login made so refresh starts following ANTHROPIC_API_KEY.
		mu.Lock()
		envVars = []string{"ANTHROPIC_API_KEY"}
		mu.Unlock()
		if _, err := imp.Call("made", delta.NewJsonObject(0), rc); err != nil {
			return nil, fmt.Errorf("made: %w", err)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerPrincipal})
	if err != nil {
		t.Fatalf("owner Root: %v", err)
	}

	// The initial notification means the watch is active; it must not count as the update.
	waitForKey("sk-ant-env-1234")
	setShellKey("sk-ant-env-9999")
	waitForKey("sk-ant-env-9999")

	// 3. After restart, previously found rows are gone (kept in memory only).
	var foundRowBeforeRestart string
	_, err = h.Root(func(rc host.Ctx) (any, error) {
		imp, err := rc.Get(LoginImport, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		res, err := imp.Call("find", delta.NewJsonObject(0), rc)
		if err != nil {
			return nil, err
		}
		arr := res.([]any)
		if len(arr) != 2 {
			return nil, fmt.Errorf("len(found before restart) = %d, want 2", len(arr))
		}
		foundRowBeforeRestart = arr[0].(*delta.JsonObject).Value("row").(string)
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerPrincipal})
	if err != nil {
		t.Fatalf("find before restart: %v", err)
	}
	closeHost()

	h2 := openHost(t)
	defer func() { _ = h2.Close(ctx) }()
	_, err = h2.Root(func(rc host.Ctx) (any, error) {
		imp, err := rc.Get(LoginImport, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		res, err := imp.Call("hold", delta.JsonObjectOf("rows", []any{foundRowBeforeRestart}), rc)
		if err != nil {
			return nil, err
		}
		arr := res.([]any)
		if len(arr) != 1 || arr[0].(*delta.JsonObject).Value("kind") != "refused" || arr[0].(*delta.JsonObject).Value("reason") != "gone" {
			return nil, fmt.Errorf("after restart hold = %v, want one gone refusal", arr)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerPrincipal})
	if err != nil {
		t.Fatalf("hold after restart: %v", err)
	}
}

type fakeWatch struct{}

func (fakeWatch) Stop()  {}
func (fakeWatch) Close() {}
