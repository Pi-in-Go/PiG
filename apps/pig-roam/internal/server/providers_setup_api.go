// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

// providerView is one model provider here, as its page in Settings shows it
// (upstream apps/p4/plugins/providers/model-provider-settings.tsx).
type providerView struct {
	providers.Setup
	// Kind is what the provider is: "Compatible endpoint", or the built-in's name.
	Kind string `json:"kind"`
	// Status is signedIn or signInAgain, Method how: apiKey or oauth.
	Status string `json:"status"`
	Method string `json:"method"`
	// SignIn and Disconnect say what this server can do: a key that comes from a file or a variable is not its to change.
	SignIn     bool `json:"signIn"`
	Disconnect bool `json:"disconnect"`
	// Offered are the models chats can choose now.
	Offered []offeredModel `json:"offered"`
}

type offeredModel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	MaxOut        string `json:"maxOut,omitempty"`
	Thinking      bool   `json:"thinking"`
	Images        bool   `json:"images"`
}

func (s *Server) providerSetup() *providers.SetupStore {
	return providers.OpenSetup(s.agentDir(), s.cfg.Runtime.DataDir())
}

func (s *Server) loadVaultKeys() (map[string]bool, error) {
	held := map[string]bool{}
	if s.cfg.Runtime == nil {
		return held, nil
	}
	list, err := s.cfg.Runtime.ListSecrets()
	if err != nil {
		return nil, err
	}
	for _, item := range list {
		if item.Source == "vault" {
			held[item.Key] = true
		}
	}
	return held, nil
}

// vaultKeys are the names the server's vault holds.
func (s *Server) vaultKeys() map[string]bool {
	held, err := s.loadVaultKeys()
	if err != nil {
		s.recordLog("error", "server", "the vault could not be read: "+err.Error())
		return map[string]bool{}
	}
	return held
}

// agentKeys are the providers' keys the vault holds, as the environment of the agent, which reads each from its
// variable. The vault's other secrets are not given to it.
func (s *Server) agentKeys() []string {
	dir := strings.TrimSpace(s.agentDir())
	if s.cfg.Runtime == nil || dir == "" {
		return nil
	}
	wanted := map[string]bool{}
	for _, p := range providers.BuiltInProviders {
		for _, name := range loginimport.APIKeyVariables(p.ProviderType) {
			wanted[name] = true
		}
	}
	if list, err := s.providerSetup().List(); err == nil {
		for _, setup := range list {
			wanted[providers.KeyVariable(setup.ID)] = true
		}
	}
	env := []string{
		"PIG_CODING_AGENT_DIR=" + dir,
		"PI_CODING_AGENT_DIR=" + dir,
	}
	for name := range s.vaultKeys() {
		if !wanted[name] {
			continue
		}
		if value, ok, err := s.cfg.Runtime.ResolveSecret(name); err == nil && ok && !strings.ContainsRune(value, 0) {
			env = append(env, name+"="+value)
		}
	}
	slices.Sort(env)
	return env
}

func (s *Server) discoverModels() []fleet.ModelOption {
	if models := s.discoverInProcessModels(); len(models) > 0 {
		return models
	}
	return fleet.DiscoverModelsWith(s.agentKeys(), s.cfg.BinDirs...)
}

type catalogModel struct {
	Provider      string
	ProviderName  string
	DisplayName   string
	Model         string
	Name          string
	ContextWindow int
	MaxOutTokens  int
	Thinking      bool
	Images        bool
}

// visitInProcessCatalog enumerates eligible models from PiG's built-in ai catalog
// and configured models.json setups in a single pass using caller-supplied vault
// key names and environment variables. It never shells out, provisions the vault,
// or reads secret values.
func (s *Server) visitInProcessCatalog(held map[string]bool, visit func(catalogModel)) error {
	var setups []providers.Setup
	var setupErr error
	if s.cfg.Runtime != nil && strings.TrimSpace(s.agentDir()) != "" {
		setups, setupErr = s.providerSetup().List()
	}

	setupNames := make(map[string]string, len(setups))
	for _, setup := range setups {
		if setup.Revision != "none" && setup.Name != "" {
			setupNames[setup.ID] = setup.Name
		}
	}

	type modelKey struct {
		provider string
		model    string
	}
	seen := make(map[modelKey]bool)
	emit := func(cm catalogModel) {
		if cm.Provider == "" || cm.Model == "" {
			return
		}
		key := modelKey{provider: cm.Provider, model: cm.Model}
		if seen[key] {
			return
		}
		seen[key] = true
		if cm.ProviderName == "" {
			cm.ProviderName = cm.Provider
		}
		if cm.DisplayName == "" {
			cm.DisplayName = cm.ProviderName
		}
		if cm.Name == "" {
			cm.Name = cm.Model
		}
		visit(cm)
	}

	builtInNames := make(map[string]string, len(providers.BuiltInProviders))
	for _, p := range providers.BuiltInProviders {
		builtInNames[p.ProviderType] = p.Name
		authed := held[oauthCredVaultKey(p.ProviderType)]
		if !authed {
			for _, envKey := range loginimport.APIKeyVariables(p.ProviderType) {
				if held[envKey] || strings.TrimSpace(os.Getenv(envKey)) != "" {
					authed = true
					break
				}
			}
		}
		if !authed {
			continue
		}
		displayName := setupNames[p.ProviderType]
		if displayName == "" {
			displayName = p.Name
		}
		for _, m := range ai.ListModels(p.ProviderType) {
			if m.ID == "" {
				continue
			}
			emit(catalogModel{
				Provider:      p.ProviderType,
				ProviderName:  p.Name,
				DisplayName:   displayName,
				Model:         m.ID,
				Name:          m.DisplayName,
				ContextWindow: m.ContextWindow,
				MaxOutTokens:  m.MaxOutputTokens,
				Thinking:      m.Reasoning,
				Images:        slices.Contains(m.Capabilities, "image"),
			})
		}
	}

	if setupErr != nil {
		return setupErr
	}

	for _, setup := range setups {
		if setup.Revision == "none" || len(setup.Models) == 0 {
			continue
		}
		hasKey := setup.Key.Kind != "none" || held[providers.KeyVariable(setup.ID)]
		if !hasKey {
			continue
		}
		providerName := builtInNames[setup.ID]
		if providerName == "" {
			providerName = setup.Name
		}
		displayName := setup.Name
		if displayName == "" {
			displayName = providerName
		}
		for _, m := range setup.Models {
			if m.ID == "" {
				continue
			}
			emit(catalogModel{
				Provider:      setup.ID,
				ProviderName:  providerName,
				DisplayName:   displayName,
				Model:         m.ID,
				Name:          m.Name,
				ContextWindow: int(m.ContextWindow),
				MaxOutTokens:  int(m.MaxTokens),
				Thinking:      m.Reasoning,
				Images:        slices.Contains(m.Input, "image"),
			})
		}
	}

	return nil
}

// discoverInProcessModels lists available models directly from PiG's built-in ai catalog
// and configured models.json entries using only the encrypted vault and environment variables.
func (s *Server) discoverInProcessModels() []fleet.ModelOption {
	models := make([]fleet.ModelOption, 0)
	_ = s.visitInProcessCatalog(s.vaultKeys(), func(cm catalogModel) {
		models = append(models, fleet.ModelOption{
			ID:            cm.Provider + "/" + cm.Model,
			Provider:      cm.Provider,
			Model:         cm.Model,
			Context:       formatModelTokenCount(cm.ContextWindow),
			ContextWindow: cm.ContextWindow,
			MaxOut:        formatModelTokenCount(cm.MaxOutTokens),
			Thinking:      cm.Thinking,
			Images:        cm.Images,
		})
	})
	slices.SortFunc(models, func(a, b fleet.ModelOption) int {
		if c := strings.Compare(a.Provider, b.Provider); c != 0 {
			return c
		}
		return strings.Compare(a.Model, b.Model)
	})
	return models
}

func formatModelTokenCount(count int) string {
	switch {
	case count >= 1_000_000:
		if count%1_000_000 == 0 {
			return fmt.Sprintf("%dM", count/1_000_000)
		}
		return fmt.Sprintf("%.1fM", float64(count)/1_000_000)
	case count >= 1_000:
		if count%1_000 == 0 {
			return fmt.Sprintf("%dK", count/1_000)
		}
		return fmt.Sprintf("%.1fK", float64(count)/1_000)
	case count > 0:
		return fmt.Sprintf("%d", count)
	default:
		return ""
	}
}

// modelWait is how long a new session waits for the agent's list of models. Without one it starts with the agent's own.
const modelWait = 3 * time.Second

func (s *Server) modelsInTime(ctx context.Context) []fleet.ModelOption {
	found := make(chan []fleet.ModelOption, 1)
	go func() { found <- s.discoverModels() }()
	select {
	case models := <-found:
		return models
	case <-time.After(modelWait):
	case <-ctx.Done():
	}
	return nil
}

// providerViews are the providers here: those with a configuration, a sign-in, or models chats can choose.
func (s *Server) providerViews() ([]providerView, error) {
	setups, err := s.providerSetup().List()
	if err != nil {
		return nil, err
	}
	byID := map[string]providers.Setup{}
	for _, setup := range setups {
		byID[setup.ID] = setup
	}
	offered := map[string][]offeredModel{}
	for _, m := range s.discoverModels() {
		offered[m.Provider] = append(offered[m.Provider], offeredModel{
			ID: m.Model, Name: m.Model, ContextWindow: m.ContextWindow, MaxOut: m.MaxOut, Thinking: m.Thinking, Images: m.Images,
		})
	}
	held := s.vaultKeys()
	views := []providerView{}
	add := func(setup providers.Setup, kind string, status, method string, signIn, disconnect bool) {
		models := offered[setup.ID]
		delete(offered, setup.ID)
		for i, m := range models {
			for _, custom := range setup.Models {
				if custom.ID == m.ID {
					models[i].Name = custom.Name
				}
			}
		}
		if models == nil {
			models = []offeredModel{}
		}
		views = append(views, providerView{
			Setup: setup, Kind: kind, Status: status, Method: method, SignIn: signIn, Disconnect: disconnect, Offered: models,
		})
	}
	for _, p := range providers.BuiltInProviders {
		setup, configured := byID[p.ProviderType]
		delete(byID, p.ProviderType)
		if !configured || setup.Revision == "none" {
			name := setup.Name
			setup, err = s.providerSetup().Of(p.ProviderType)
			if err != nil {
				return nil, err
			}
			if name != "" {
				setup.Name = name
			}
		}
		oauth := held[oauthCredVaultKey(p.ProviderType)]
		inAuthFile := s.hasProviderInAuthFile(p.ProviderType)
		stored, from := oauth || inAuthFile, []string(nil)
		for _, name := range loginimport.APIKeyVariables(p.ProviderType) {
			switch {
			case held[name]:
				stored = true
			case strings.TrimSpace(os.Getenv(name)) != "" && from == nil:
				from = []string{name}
			}
		}
		if !configured && !stored && from == nil && len(offered[p.ProviderType]) == 0 {
			continue
		}
		if setup.Key.Kind == "none" {
			switch {
			case stored:
				setup.Key = providers.KeySource{Kind: "stored"}
			case from != nil:
				setup.Key = providers.KeySource{Kind: "config-value", Where: "app", Variables: from}
			}
		}
		status, method := "signedIn", "apiKey"
		if oauth {
			method = "oauth"
		}
		if setup.Key.Kind == "none" && len(offered[p.ProviderType]) == 0 {
			status = "signInAgain"
		}
		add(setup, p.Name, status, method, !setup.Kept, stored || setup.Revision != "none" && !setup.Kept)
	}
	for _, setup := range setups {
		if _, left := byID[setup.ID]; !left || setup.Revision == "none" {
			continue
		}
		status := "signedIn"
		if !setup.Kept && (setup.Key.Kind == "none" || setup.Key.Kind == "stored" && !held[providers.KeyVariable(setup.ID)]) {
			setup.Key, status = providers.KeySource{Kind: "none"}, "signInAgain"
		}
		add(setup, providers.CompatibleName, status, "apiKey", !setup.Kept, !setup.Kept)
	}
	// A provider the agent alone knows, from an extension of its own say.
	for id := range offered {
		setup, err := s.providerSetup().Of(id)
		if err != nil {
			return nil, err
		}
		setup.Kept = true
		add(setup, id, "signedIn", "apiKey", false, false)
	}
	slices.SortStableFunc(views, func(a, b providerView) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return views, nil
}

func (s *Server) writeSetupError(w http.ResponseWriter, err error) {
	var refusal *providers.SetupError
	switch {
	case errors.Is(err, providers.ErrSetupChanged):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.As(err, &refusal):
		writeJSONError(w, http.StatusBadRequest, refusal.Text)
	default:
		s.writeError(w, http.StatusInternalServerError, err)
	}
}

// handleProviderSetup serves GET /api/providers/setup: the model providers here and how each is set up. No key, and no
// header a file sets, is in the answer.
func (s *Server) handleProviderSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil || s.agentDir() == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	views, err := s.providerViews()
	if err != nil {
		s.writeSetupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": views, "apis": providers.CompatibleAPIs, "file": filepath.Base("models.json")})
}

type providerChange struct {
	Provider   string            `json:"provider"`
	Revision   string            `json:"revision"`
	Name       string            `json:"name"`
	Address    string            `json:"address"`
	API        string            `json:"api"`
	Key        string            `json:"key"`
	Value      *string           `json:"value"`
	Reference  bool              `json:"reference"`
	Patch      json.RawMessage   `json:"patch"`
	Model      string            `json:"model"`
	Definition *delta.JsonObject `json:"definition"`
	Config     *delta.JsonObject `json:"config"`
}

// handleProviderSetupChange serves POST /api/providers/setup/<change>: make, rename, sign-in, key, header, connection,
// model, override, replace, values and disconnect.
func (s *Server) handleProviderSetupChange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil || s.agentDir() == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	var req providerChange
	if status, msg := decodeLimitedJSON(r, 256*1024, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	change, id := strings.TrimPrefix(r.URL.Path, "/api/providers/setup/"), strings.TrimSpace(req.Provider)
	if id == "" && change != "make" {
		writeJSONError(w, http.StatusBadRequest, "provider is required")
		return
	}
	store := s.providerSetup()
	if change == "values" {
		key, headers, err := store.References(id)
		if err != nil {
			s.writeSetupError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"key": key, "headers": headers})
		return
	}
	id, err := s.changeProvider(r.Context(), store, change, id, req)
	if err != nil {
		s.writeSetupError(w, err)
		return
	}
	fleet.ResetModelCache()
	views, err := s.providerViews()
	if err != nil {
		s.writeSetupError(w, err)
		return
	}
	for _, view := range views {
		if view.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": view})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "provider": nil})
}

var errNoSetupChange = &providers.SetupError{Text: "There is no such change."}

func (s *Server) changeProvider(_ context.Context, store *providers.SetupStore, change, id string, req providerChange) (string, error) {
	saveKey := func(name string) error {
		_, err := s.cfg.Runtime.SetSecret(name, req.Key)
		return err
	}
	text := func() string {
		if req.Value == nil {
			return ""
		}
		return *req.Value
	}
	edit := func(revision string, fn func(*delta.JsonObject) error) (string, error) {
		_, err := store.Change(id, revision, fn)
		return id, err
	}
	switch change {
	case "make", "sign-in":
		// A local server takes any key: what is typed is stored as it is, but something must be.
		if strings.TrimSpace(req.Key) == "" || strings.ContainsAny(req.Key, "\x00\r\n") {
			return id, &providers.SetupError{Text: "Type a key: one line. A local server takes any key."}
		}
		if change == "make" {
			made, err := store.Make(req.Address, req.API, req.Name, saveKey)
			return made.ID, err
		}
		setup, err := store.Of(id)
		if err != nil {
			return id, err
		}
		if !setup.Compatible || setup.Kept || setup.Revision == "none" {
			return id, errNoSetupChange
		}
		// The key takes the old one's place only once the change is accepted.
		return edit(req.Revision, func(entry *delta.JsonObject) error {
			if err := providers.UseStoredKey(id)(entry); err != nil {
				return err
			}
			return saveKey(providers.KeyVariable(id))
		})
	case "rename":
		return id, store.Rename(id, req.Name)
	case "key":
		return edit(req.Revision, providers.SetKeyReference(strings.TrimSpace(text())))
	case "header":
		return edit(req.Revision, providers.SetHeader(strings.TrimSpace(req.Name), req.Value, req.Reference))
	case "connection":
		var patch map[string]any
		if json.Unmarshal(req.Patch, &patch) != nil || len(patch) == 0 {
			return id, errNoSetupChange
		}
		return edit("", providers.SetConnection(patch))
	case "model":
		return edit("", providers.SetModel(strings.TrimSpace(req.Model), req.Definition))
	case "override":
		patch := delta.NewJsonObject(4)
		if json.Unmarshal(req.Patch, patch) != nil || patch.Len() == 0 || req.Model == "" {
			return id, errNoSetupChange
		}
		return edit("", providers.SetOverride(req.Model, patch))
	case "replace":
		if req.Config == nil {
			return id, &providers.SetupError{Text: "Not a provider entry: an object of its fields."}
		}
		return edit(req.Revision, providers.ReplaceEntry(req.Config))
	case "disconnect":
		return id, s.disconnectProvider(store, id)
	}
	return id, errNoSetupChange
}

func providerFallbackAPIKeyVar(providerID string) string {
	upper := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(providerID), "-", "_"))
	if upper == "" {
		return ""
	}
	return upper + "_API_KEY"
}

func providerVaultCandidateKeys(id string) []string {
	raw := append([]string(nil), loginimport.APIKeyVariables(id)...)
	if fallback := providerFallbackAPIKeyVar(id); fallback != "" {
		raw = append(raw, fallback)
	}
	raw = append(raw, oauthCredVaultKey(id), providers.KeyVariable(id))
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func providerActiveEnvVars(id string) []string {
	candidates := append([]string(nil), loginimport.APIKeyVariables(id)...)
	if fallback := providerFallbackAPIKeyVar(id); fallback != "" {
		candidates = append(candidates, fallback)
	}
	seen := make(map[string]bool, len(candidates))
	var active []string
	for _, name := range candidates {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if strings.TrimSpace(os.Getenv(name)) != "" {
			active = append(active, name)
		}
	}
	return active
}

// disconnectProvider takes out the provider's configuration and the keys the vault holds for it. A configuration that a
// file of the agent's sets stays: only a key of it is taken out, and without one it is refused. A provider whose key
// comes only from the process environment is refused with an actionable message naming the variable(s).
func (s *Server) disconnectProvider(store *providers.SetupStore, id string) error {
	setup, err := store.Of(id)
	if err != nil {
		return err
	}
	held, err := s.loadVaultKeys()
	if err != nil {
		return err
	}
	names := slices.DeleteFunc(providerVaultCandidateKeys(id), func(name string) bool { return !held[name] })
	inAuthFile, err := s.checkProviderInAuthFile(id)
	if err != nil {
		return err
	}
	if len(names) == 0 && !inAuthFile && setup.Revision == "none" {
		if envVars := providerActiveEnvVars(id); len(envVars) > 0 {
			joined := strings.Join(envVars, ", ")
			return &providers.SetupError{
				Text: fmt.Sprintf("This provider is configured by the environment (%s). Unset %s in your shell or service environment to remove it.", joined, joined),
			}
		}
	}
	if !setup.Kept || (len(names) == 0 && !inAuthFile) {
		if err := store.Remove(id); err != nil {
			return err
		}
	}
	if inAuthFile {
		if err := s.removeProviderFromAuthFile(id); err != nil {
			return err
		}
	}
	for _, name := range names {
		if err := s.cfg.Runtime.DeleteSecret(name); err != nil {
			return err
		}
	}
	return nil
}
