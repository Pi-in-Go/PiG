package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

const (
	providerOAuthAttemptDeadline = 10 * time.Minute
	providerOAuthKeptDuration    = 15 * time.Minute
	providerOAuthStartSettleWait = 35 * time.Millisecond
	providerOAuthAnswerWait      = 50 * time.Millisecond
	providerOAuthCancelWait      = 250 * time.Millisecond
	providerOAuthMaxBodyBytes    = 64 * 1024
)

// providerOAuthFlowFactory constructs a CredentialFlow for a built-in provider.
// Overridden only in package-internal tests for deterministic device-code/prompt runs.
type providerOAuthFlowFactory func(spec providers.BuiltInProvider) providers.CredentialFlow

type oauthFlowMethodView struct {
	Method string `json:"method"`
	Label  string `json:"label"`
}

type oauthProviderFlowView struct {
	ID       string                `json:"id"`
	Name     string                `json:"name"`
	Methods  []oauthFlowMethodView `json:"methods"`
	SignedIn bool                  `json:"signedIn"`
	Source   string                `json:"source"`
}

type oauthNoticeLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}

type oauthNotice struct {
	Type             string            `json:"type"`
	Message          string            `json:"message,omitempty"`
	Links            []oauthNoticeLink `json:"links,omitempty"`
	URL              string            `json:"url,omitempty"`
	Instructions     string            `json:"instructions,omitempty"`
	UserCode         string            `json:"userCode,omitempty"`
	VerificationURI  string            `json:"verificationUri,omitempty"`
	IntervalSeconds  *float64          `json:"intervalSeconds,omitempty"`
	ExpiresInSeconds *float64          `json:"expiresInSeconds,omitempty"`
}

type oauthSelectOption struct {
	Option      string `json:"option"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type oauthPrompt struct {
	Prompt      string              `json:"prompt"`
	Type        string              `json:"type"`
	Message     string              `json:"message"`
	Placeholder string              `json:"placeholder,omitempty"`
	Options     []oauthSelectOption `json:"options,omitempty"`
}

type oauthAttemptSnapshot struct {
	Attempt string        `json:"attempt"`
	Flow    string        `json:"flow"`
	Method  string        `json:"method"`
	Status  string        `json:"status"`
	Notices []oauthNotice `json:"notices"`
	Prompt  *oauthPrompt  `json:"prompt"`
	Message string        `json:"message,omitempty"`
}

type oauthPendingPrompt struct {
	prompt  oauthPrompt
	answerC chan string
}

type oauthAttempt struct {
	id       string
	flow     string
	method   string
	provider providers.BuiltInProvider
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}

	mu         sync.Mutex
	status     string
	notices    []oauthNotice
	rawNotes   []string
	prompt     *oauthPendingPrompt
	message    string
	cancelled  bool
	finishedAt time.Time
	changed    chan struct{}
}

type providerOAuthManager struct {
	mu          sync.Mutex
	attempts    map[string]*oauthAttempt
	flowFactory providerOAuthFlowFactory
	deviceID    string
}

var (
	providerOAuthManagersMu sync.Mutex
	providerOAuthManagers   = make(map[*Server]*providerOAuthManager)
)

func (s *Server) oauthManager() *providerOAuthManager {
	providerOAuthManagersMu.Lock()
	defer providerOAuthManagersMu.Unlock()
	if mgr, ok := providerOAuthManagers[s]; ok {
		return mgr
	}
	mgr := &providerOAuthManager{
		attempts: make(map[string]*oauthAttempt),
	}
	providerOAuthManagers[s] = mgr
	return mgr
}

// closeOAuthManager cancels all in-flight OAuth attempt contexts and removes s
// from providerOAuthManagers during Server.Shutdown.
func (s *Server) closeOAuthManager() {
	providerOAuthManagersMu.Lock()
	mgr, ok := providerOAuthManagers[s]
	if ok {
		delete(providerOAuthManagers, s)
	}
	providerOAuthManagersMu.Unlock()
	if !ok || mgr == nil {
		return
	}

	mgr.mu.Lock()
	active := make([]*oauthAttempt, 0, len(mgr.attempts))
	for id, att := range mgr.attempts {
		active = append(active, att)
		delete(mgr.attempts, id)
	}
	mgr.mu.Unlock()

	for _, att := range active {
		att.mu.Lock()
		att.cancelled = true
		if att.status == "working" {
			att.status = "ended"
			att.prompt = nil
			att.message = roamauth.Messages.Render(roamauth.Message("cancelled"))
			att.finishedAt = time.Now()
			att.markChangedLocked()
		}
		att.mu.Unlock()
		att.cancel()
	}
}

// setProviderOAuthFlowFactoryForTest injects a deterministic flow factory for tests.
func (s *Server) setProviderOAuthFlowFactoryForTest(fn providerOAuthFlowFactory) {
	mgr := s.oauthManager()
	mgr.mu.Lock()
	mgr.flowFactory = fn
	mgr.mu.Unlock()
}

func (s *Server) oauthDeviceIDFunc() func(context.Context) (string, error) {
	return func(_ context.Context) (string, error) {
		if s.cfg.Runtime != nil && strings.TrimSpace(s.cfg.Runtime.DataDir()) != "" {
			id, err := backup.ReadOrCreateDeviceID(s.cfg.Runtime.DataDir())
			if err == nil && strings.TrimSpace(string(id)) != "" {
				return string(id), nil
			}
		}
		mgr := s.oauthManager()
		mgr.mu.Lock()
		defer mgr.mu.Unlock()
		if mgr.deviceID == "" {
			mgr.deviceID = uuid.NewString()
		}
		return mgr.deviceID, nil
	}
}

func findBuiltInProvider(id string) (providers.BuiltInProvider, bool) {
	clean := strings.TrimSpace(id)
	for _, p := range providers.BuiltInProviders {
		if p.ProviderType == clean {
			return p, true
		}
	}
	return providers.BuiltInProvider{}, false
}

func oauthCredVaultKey(providerID string) string {
	upper := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(providerID), "-", "_"))
	return "OAUTH_CRED_" + upper
}

func resolveOAuthStartMethod(spec providers.BuiltInProvider, rawMethod string) (runMethod string, displayMethod string, ok bool) {
	trimmed := strings.TrimSpace(rawMethod)
	if trimmed == "" {
		if spec.OAuth != "" {
			return string(providers.SignInMethodOAuth), "oauth", true
		}
		if spec.APIKey != "" {
			return string(providers.SignInMethodAPIKey), "apiKey", true
		}
		return "", "", false
	}
	switch trimmed {
	case "oauth":
		if spec.OAuth == "" {
			return "", "", false
		}
		return string(providers.SignInMethodOAuth), "oauth", true
	case "apiKey", "api_key", "api-key":
		if spec.APIKey == "" {
			return "", "", false
		}
		return string(providers.SignInMethodAPIKey), trimmed, true
	default:
		return "", "", false
	}
}

func (a *oauthAttempt) markChangedLocked() {
	close(a.changed)
	a.changed = make(chan struct{})
}

func (a *oauthAttempt) currentChangeChan() chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.changed
}

func (a *oauthAttempt) waitForChange(ctx context.Context, prevCh chan struct{}, timeout time.Duration) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ch := prevCh
	for {
		a.mu.Lock()
		settled := a.status != "working" || a.prompt != nil
		curCh := a.changed
		a.mu.Unlock()
		if settled {
			return
		}
		if curCh != ch {
			ch = curCh
			continue
		}
		select {
		case <-ch:
		case <-deadline.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (a *oauthAttempt) snapshot() oauthAttemptSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	notices := make([]oauthNotice, len(a.notices))
	for i, n := range a.notices {
		cp := n
		if len(n.Links) > 0 {
			cp.Links = append([]oauthNoticeLink(nil), n.Links...)
		}
		notices[i] = cp
	}
	var promptCopy *oauthPrompt
	if a.status == "working" && a.prompt != nil {
		p := a.prompt.prompt
		if len(p.Options) > 0 {
			p.Options = append([]oauthSelectOption(nil), p.Options...)
		}
		promptCopy = &p
	}
	return oauthAttemptSnapshot{
		Attempt: a.id,
		Flow:    a.flow,
		Method:  a.method,
		Status:  a.status,
		Notices: notices,
		Prompt:  promptCopy,
		Message: a.message,
	}
}

func (a *oauthAttempt) ask(promptCtx context.Context, input ai.AuthPrompt) (string, error) {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	if promptCtx != nil && promptCtx != a.ctx {
		stop := context.AfterFunc(promptCtx, cancel)
		defer stop()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	p := convertAuthPrompt(input, a.provider.Name)
	q := &oauthPendingPrompt{
		prompt:  p,
		answerC: make(chan string, 1),
	}

	a.mu.Lock()
	if a.status != "working" {
		a.mu.Unlock()
		return "", context.Canceled
	}
	a.prompt = q
	a.markChangedLocked()
	a.mu.Unlock()

	select {
	case val := <-q.answerC:
		a.mu.Lock()
		if a.prompt == q {
			a.prompt = nil
			a.markChangedLocked()
		}
		a.mu.Unlock()
		return val, nil
	case <-ctx.Done():
		a.mu.Lock()
		if a.prompt == q {
			a.prompt = nil
			a.markChangedLocked()
		}
		a.mu.Unlock()
		return "", ctx.Err()
	}
}

func (a *oauthAttempt) answer(promptID, value string) (int, string) {
	a.mu.Lock()
	if a.status != "working" {
		a.mu.Unlock()
		return http.StatusConflict, "sign-in attempt is no longer running"
	}
	q := a.prompt
	if q == nil || q.prompt.Prompt != promptID {
		a.mu.Unlock()
		return http.StatusBadRequest, "that prompt is no longer active"
	}
	if q.prompt.Type == "select" {
		valid := false
		for _, opt := range q.prompt.Options {
			if opt.Option == value {
				valid = true
				break
			}
		}
		if !valid {
			a.mu.Unlock()
			return http.StatusBadRequest, "selected option is invalid"
		}
	}
	a.prompt = nil
	a.markChangedLocked()
	a.mu.Unlock()

	select {
	case q.answerC <- value:
		return 0, ""
	case <-a.ctx.Done():
		return http.StatusConflict, "sign-in attempt ended"
	}
}

func (a *oauthAttempt) notify(ev ai.AuthEvent) {
	if a.ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status != "working" {
		return
	}
	if raw := rawNoteText(ev); raw != "" {
		a.rawNotes = append(a.rawNotes, raw)
	}
	notice, hidden := convertAuthNotice(ev, a.provider.Name)
	if hidden {
		return
	}
	a.notices = append(a.notices, notice)
	a.markChangedLocked()
}

func rawNoteText(ev ai.AuthEvent) string {
	switch e := ev.(type) {
	case ai.AuthURLEvent:
		return e.Instructions
	case ai.AuthInfoEvent:
		return e.Message
	case ai.AuthProgressEvent:
		return e.Message
	default:
		return ""
	}
}

func convertAuthPrompt(input ai.AuthPrompt, providerName string) oauthPrompt {
	id := uuid.NewString()
	renderMsg := func(raw string) string {
		if m, ok := roamauth.QuestionOf(raw, providerName); ok {
			return roamauth.Messages.Render(m)
		}
		return raw
	}
	switch p := input.(type) {
	case ai.AuthSelectPrompt:
		opts := make([]oauthSelectOption, len(p.Options))
		for i, o := range p.Options {
			label := o.Label
			if m, ok := roamauth.OptionOf(o.Label); ok {
				label = roamauth.Messages.Render(m)
			}
			opts[i] = oauthSelectOption{
				Option:      o.ID,
				Label:       label,
				Description: o.Description,
			}
		}
		return oauthPrompt{
			Prompt:  id,
			Type:    "select",
			Message: renderMsg(p.Message),
			Options: opts,
		}
	case ai.AuthTextPrompt:
		return oauthPrompt{
			Prompt:      id,
			Type:        "text",
			Message:     renderMsg(p.Message),
			Placeholder: roamauth.PlaceholderOf(p.Message, p.Placeholder),
		}
	case ai.AuthSecretPrompt:
		return oauthPrompt{
			Prompt:      id,
			Type:        "secret",
			Message:     renderMsg(p.Message),
			Placeholder: roamauth.PlaceholderOf(p.Message, p.Placeholder),
		}
	case ai.AuthManualCodePrompt:
		return oauthPrompt{
			Prompt:      id,
			Type:        "code",
			Message:     renderMsg(p.Message),
			Placeholder: roamauth.PlaceholderOf(p.Message, p.Placeholder),
		}
	default:
		return oauthPrompt{
			Prompt: id,
			Type:   input.Type(),
		}
	}
}

func convertAuthNotice(ev ai.AuthEvent, providerName string) (oauthNotice, bool) {
	switch e := ev.(type) {
	case ai.AuthDeviceCodeEvent:
		return oauthNotice{
			Type:             "device_code",
			UserCode:         e.UserCode,
			VerificationURI:  e.VerificationURI,
			IntervalSeconds:  e.IntervalSeconds,
			ExpiresInSeconds: e.ExpiresInSeconds,
		}, false
	case ai.AuthURLEvent:
		instructions := e.Instructions
		if instructions != "" {
			if nr := roamauth.NoteOf(instructions, providerName); nr.Matched {
				if nr.Hidden {
					instructions = ""
				} else {
					instructions = roamauth.Messages.Render(nr.Message)
				}
			}
		}
		return oauthNotice{
			Type:         "auth_url",
			URL:          e.URL,
			Instructions: instructions,
		}, false
	case ai.AuthProgressEvent:
		msg := e.Message
		if nr := roamauth.NoteOf(msg, providerName); nr.Matched {
			if nr.Hidden {
				return oauthNotice{}, true
			}
			msg = roamauth.Messages.Render(nr.Message)
		}
		return oauthNotice{
			Type:    "progress",
			Message: msg,
		}, false
	case ai.AuthInfoEvent:
		msg := e.Message
		if nr := roamauth.NoteOf(msg, providerName); nr.Matched {
			if nr.Hidden && len(e.Links) == 0 {
				return oauthNotice{}, true
			}
			if !nr.Hidden {
				msg = roamauth.Messages.Render(nr.Message)
			}
		}
		var links []oauthNoticeLink
		if len(e.Links) > 0 {
			links = make([]oauthNoticeLink, len(e.Links))
			for i, l := range e.Links {
				links[i] = oauthNoticeLink{URL: l.URL, Label: l.Label}
			}
		}
		return oauthNotice{
			Type:    "info",
			Message: msg,
			Links:   links,
		}, false
	default:
		return oauthNotice{Type: ev.Type()}, false
	}
}

func scrubOAuthFailure(providerName string, rawNotes []string, rawErr string) string {
	pasted := roamauth.PastedOf(rawNotes)
	if failure, ok := roamauth.FailureOf(rawErr, providerName, pasted); ok {
		rendered := strings.TrimSpace(roamauth.Messages.Render(failure.Message))
		if rendered != "" {
			return rendered
		}
	}
	notice := providers.RewriteAuthProviderError(providerName, rawErr)
	if notice.Message != "" {
		return notice.Message
	}
	return roamauth.Messages.Render(roamauth.Message("failedTo", providerName))
}

func deltaToPlainJSON(v delta.JsonValue) any {
	switch x := v.(type) {
	case *delta.JsonObject:
		if x == nil {
			return nil
		}
		out := make(map[string]any, x.Len())
		for _, k := range x.Keys() {
			out[k] = deltaToPlainJSON(x.Value(k))
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deltaToPlainJSON(item)
		}
		return out
	default:
		return v
	}
}

func preferredAPIKeyVaultVar(providerID string) string {
	envVars := loginimport.APIKeyVariables(providerID)
	for _, k := range envVars {
		if strings.HasSuffix(k, "_API_KEY") {
			return k
		}
	}
	if len(envVars) > 0 {
		return envVars[0]
	}
	return ""
}

func (s *Server) providerAuthJSONPath() string {
	dir := strings.TrimSpace(s.agentDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "auth.json")
}

// syncOAuthCredentialToAuthFile mirrors an OAuth credential stored in the
// encrypted vault into <agentDir>/auth.json so `pig --list-models` and `pig`
// chat turns (which read OAuth credentials from auth.json via ai.AuthStorage)
// immediately discover and use subscription models.
func (s *Server) syncOAuthCredentialToAuthFile(providerID string, cred ai.Credential) error {
	authPath := s.providerAuthJSONPath()
	if authPath == "" || cred.Type != ai.CredentialOAuth {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		return err
	}
	storage, err := ai.NewAuthStorage(authPath)
	if err != nil {
		return err
	}
	return storage.Set(providerID, cred)
}

// syncVaultOAuthCredentialsToAuthFile ensures any built-in provider OAuth
// credential already saved in the vault (e.g. from before auth.json syncing)
// is present in <agentDir>/auth.json. Missing entries are written once;
// existing entries are left untouched to avoid clobbering tokens refreshed by
// the pig CLI.
func (s *Server) syncVaultOAuthCredentialsToAuthFile() {
	if s.cfg.Runtime == nil {
		return
	}
	authPath := s.providerAuthJSONPath()
	if authPath == "" {
		return
	}
	held := s.vaultKeys()
	var missing []string
	for _, p := range providers.BuiltInProviders {
		if held[oauthCredVaultKey(p.ProviderType)] {
			missing = append(missing, p.ProviderType)
		}
	}
	if len(missing) == 0 {
		return
	}
	var existing map[string]ai.Credential
	if _, err := os.Stat(authPath); err == nil {
		if storage, err := ai.NewAuthStorage(authPath); err == nil {
			existing, _ = storage.Load()
		}
	}
	for _, providerID := range missing {
		if cur, ok := existing[providerID]; ok && cur.Type == ai.CredentialOAuth {
			continue
		}
		raw, ok, err := s.cfg.Runtime.ResolveSecret(oauthCredVaultKey(providerID))
		if err != nil || !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		var cred ai.Credential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil || cred.Type != ai.CredentialOAuth {
			continue
		}
		if err := s.syncOAuthCredentialToAuthFile(providerID, cred); err != nil {
			s.recordLog("error", "server", "failed to sync OAuth credential to auth.json for "+providerID+": "+err.Error())
		}
	}
}

func (s *Server) hasProviderInAuthFile(providerID string) bool {
	authPath := s.providerAuthJSONPath()
	if authPath == "" {
		return false
	}
	if _, err := os.Stat(authPath); err != nil {
		return false
	}
	storage, err := ai.NewAuthStorage(authPath)
	if err != nil {
		return false
	}
	creds, err := storage.Load()
	if err != nil {
		return false
	}
	cred, ok := creds[providerID]
	if !ok {
		return false
	}
	switch cred.Type {
	case ai.CredentialOAuth:
		return strings.TrimSpace(cred.Access) != "" || strings.TrimSpace(cred.Refresh) != ""
	case ai.CredentialAPIKey:
		return strings.TrimSpace(cred.Key) != "" || len(cred.Env) > 0
	default:
		return true
	}
}

func (s *Server) removeProviderFromAuthFile(providerID string) error {
	authPath := s.providerAuthJSONPath()
	if authPath == "" {
		return nil
	}
	if _, err := os.Stat(authPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	storage, err := ai.NewAuthStorage(authPath)
	if err != nil {
		return err
	}
	return storage.Delete(context.Background(), providerID)
}

func (s *Server) persistProviderCredential(providerID string, credVal delta.JsonValue) error {
	if s.cfg.Runtime == nil {
		return errors.New("runtime not initialized")
	}
	rawBytes, err := json.Marshal(deltaToPlainJSON(credVal))
	if err != nil {
		return errors.New("failed to encode credential")
	}
	var cred ai.Credential
	_ = json.Unmarshal(rawBytes, &cred)

	vaultKey := oauthCredVaultKey(providerID)
	vaultVal := string(rawBytes)
	isAPIKey := (cred.Type == ai.CredentialAPIKey || cred.Type == "api_key" || cred.Type == "api") &&
		strings.TrimSpace(cred.Key) != "" && len(cred.Env) == 0
	if isAPIKey {
		if apiKeyVar := preferredAPIKeyVaultVar(providerID); apiKeyVar != "" {
			vaultKey = apiKeyVar
			vaultVal = cred.Key
		}
	}

	if _, err := s.cfg.Runtime.SetSecret(vaultKey, vaultVal); err != nil {
		return err
	}
	if !isAPIKey && cred.Type == ai.CredentialOAuth {
		if err := s.syncOAuthCredentialToAuthFile(providerID, cred); err != nil {
			s.recordLog("error", "server", "failed to sync OAuth credential to auth.json for "+providerID+": "+err.Error())
		}
	}
	fleet.ResetModelCache()
	return nil
}

func (mgr *providerOAuthManager) pruneFinishedLocked(now time.Time) {
	for id, att := range mgr.attempts {
		att.mu.Lock()
		finished := att.status != "working" && !att.finishedAt.IsZero() && now.Sub(att.finishedAt) > providerOAuthKeptDuration
		att.mu.Unlock()
		if finished {
			delete(mgr.attempts, id)
		}
	}
}

// handleProviderOAuthFlows serves GET /api/providers/oauth/flows (AudienceOwner).
// Returns built-in providers, available auth methods, and vault/env signed-in status without secret values.
func (s *Server) handleProviderOAuthFlows(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	vaultKeys := make(map[string]bool)
	if s.cfg.Runtime != nil {
		if secretsList, err := s.cfg.Runtime.ListSecrets(); err == nil {
			for _, item := range secretsList {
				if item.Source == "vault" && item.Key != "" {
					vaultKeys[item.Key] = true
				}
			}
		}
	}

	out := make([]oauthProviderFlowView, 0, len(providers.BuiltInProviders))
	for _, p := range providers.BuiltInProviders {
		methods := make([]oauthFlowMethodView, 0, 2)
		if p.OAuth != "" {
			methods = append(methods, oauthFlowMethodView{
				Method: "oauth",
				Label:  p.OAuth,
			})
		}
		if p.APIKey != "" {
			methods = append(methods, oauthFlowMethodView{
				Method: "apiKey",
				Label:  p.APIKey,
			})
		}

		source := "none"
		signedIn := false
		if vaultKeys[oauthCredVaultKey(p.ProviderType)] {
			signedIn = true
			source = "vault"
		} else {
			envVars := loginimport.APIKeyVariables(p.ProviderType)
			for _, envKey := range envVars {
				if vaultKeys[envKey] {
					signedIn = true
					source = "vault"
					break
				}
			}
			if !signedIn {
				for _, envKey := range envVars {
					if strings.TrimSpace(os.Getenv(envKey)) != "" {
						signedIn = true
						source = "env"
						break
					}
				}
			}
		}

		out = append(out, oauthProviderFlowView{
			ID:       p.ProviderType,
			Name:     p.Name,
			Methods:  methods,
			SignedIn: signedIn,
			Source:   source,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"providers": out,
	})
}

// handleProviderOAuthStart serves POST /api/providers/oauth/start (AudienceOwner, guardMutation).
func (s *Server) handleProviderOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}

	var req struct {
		Provider string `json:"provider"`
		Flow     string `json:"flow"`
		Method   string `json:"method"`
	}
	if status, msg := decodeLimitedJSON(r, providerOAuthMaxBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	providerID := strings.TrimSpace(req.Provider)
	if providerID == "" {
		providerID = strings.TrimSpace(req.Flow)
	}
	if providerID == "" {
		writeJSONError(w, http.StatusBadRequest, "provider is required")
		return
	}
	spec, ok := findBuiltInProvider(providerID)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "unknown provider")
		return
	}
	runMethod, displayMethod, methodOK := resolveOAuthStartMethod(spec, req.Method)
	if !methodOK {
		writeJSONError(w, http.StatusBadRequest, "unsupported sign-in method for provider")
		return
	}

	mgr := s.oauthManager()
	mgr.mu.Lock()
	mgr.pruneFinishedLocked(time.Now())
	factory := mgr.flowFactory
	mgr.mu.Unlock()

	var flow providers.CredentialFlow
	if factory != nil {
		flow = factory(spec)
	} else {
		flow = providers.ModelProviderFlow(
			providers.FlowName(spec.ProviderType),
			providers.SignInLabels{OAuth: spec.OAuth, APIKey: spec.APIKey},
			providers.BuiltInLoader(providers.ProviderTypeID(spec.ProviderType)),
			s.oauthDeviceIDFunc(),
		)
	}

	ctx, cancel := context.WithTimeout(context.Background(), providerOAuthAttemptDeadline)
	att := &oauthAttempt{
		id:       uuid.NewString(),
		flow:     spec.ProviderType,
		method:   displayMethod,
		provider: spec,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		status:   "working",
		notices:  []oauthNotice{},
		changed:  make(chan struct{}),
	}

	mgr.mu.Lock()
	mgr.attempts[att.id] = att
	mgr.mu.Unlock()

	initialCh := att.currentChangeChan()

	go func() {
		defer close(att.done)
		defer cancel()

		interaction := providers.CredentialInteraction{
			Prompt: func(pctx context.Context, p ai.AuthPrompt) (string, error) {
				return att.ask(pctx, p)
			},
			Notify: func(ev ai.AuthEvent) {
				att.notify(ev)
			},
		}

		credVal, runErr := flow.Run(ctx, interaction, runMethod)
		if runErr != nil {
			att.mu.Lock()
			if !att.cancelled && att.status == "working" {
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					att.message = roamauth.Messages.Render(roamauth.Message("expired"))
				} else if errors.Is(ctx.Err(), context.Canceled) {
					att.message = roamauth.Messages.Render(roamauth.Message("cancelled"))
				} else {
					att.message = scrubOAuthFailure(spec.Name, att.rawNotes, runErr.Error())
				}
				att.status = "ended"
				att.prompt = nil
				att.finishedAt = time.Now()
				att.markChangedLocked()
			}
			att.mu.Unlock()
			return
		}

		att.mu.Lock()
		cancelled := att.cancelled || ctx.Err() != nil
		att.mu.Unlock()
		if cancelled {
			return
		}

		if err := s.persistProviderCredential(spec.ProviderType, credVal); err != nil {
			att.mu.Lock()
			if !att.cancelled && att.status == "working" {
				att.status = "ended"
				att.prompt = nil
				att.message = "Failed to save credential to encrypted vault."
				att.finishedAt = time.Now()
				att.markChangedLocked()
			}
			att.mu.Unlock()
			return
		}

		att.mu.Lock()
		if !att.cancelled && att.status == "working" {
			att.status = "done"
			att.prompt = nil
			att.finishedAt = time.Now()
			att.markChangedLocked()
		}
		att.mu.Unlock()
	}()

	att.waitForChange(r.Context(), initialCh, providerOAuthStartSettleWait)
	writeJSON(w, http.StatusOK, att.snapshot())
}

// handleProviderOAuthAttempt serves:
//   - GET /api/providers/oauth/attempts/{id}
//   - DELETE /api/providers/oauth/attempts/{id}
//   - POST /api/providers/oauth/attempts/{id}/answer
func (s *Server) handleProviderOAuthAttempt(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/providers/oauth/attempts/")
	rest = strings.Trim(rest, "/")
	if rest == "" {
		writeJSONError(w, http.StatusNotFound, "attempt not found")
		return
	}
	parts := strings.Split(rest, "/")
	switch len(parts) {
	case 1:
		id := strings.TrimSpace(parts[0])
		if id == "" {
			writeJSONError(w, http.StatusNotFound, "attempt not found")
			return
		}
		switch r.Method {
		case http.MethodGet:
			s.handleProviderOAuthGetAttempt(w, id)
		case http.MethodDelete:
			s.handleProviderOAuthCancelAttempt(w, r, id)
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 2:
		if parts[1] != "answer" {
			writeJSONError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleProviderOAuthAnswerAttempt(w, r, strings.TrimSpace(parts[0]))
	default:
		writeJSONError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) getOAuthAttempt(id string) (*oauthAttempt, bool) {
	mgr := s.oauthManager()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	att, ok := mgr.attempts[id]
	return att, ok
}

func (s *Server) handleProviderOAuthGetAttempt(w http.ResponseWriter, id string) {
	att, ok := s.getOAuthAttempt(id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "attempt not found")
		return
	}
	writeJSON(w, http.StatusOK, att.snapshot())
}

func (s *Server) handleProviderOAuthAnswerAttempt(w http.ResponseWriter, r *http.Request, id string) {
	att, ok := s.getOAuthAttempt(id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "attempt not found")
		return
	}
	var req struct {
		Prompt string `json:"prompt"`
		Value  string `json:"value"`
	}
	if status, msg := decodeLimitedJSON(r, providerOAuthMaxBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	promptID := strings.TrimSpace(req.Prompt)
	if promptID == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	prevCh := att.currentChangeChan()
	if status, errMsg := att.answer(promptID, req.Value); status != 0 {
		writeJSONError(w, status, errMsg)
		return
	}
	att.waitForChange(r.Context(), prevCh, providerOAuthAnswerWait)
	writeJSON(w, http.StatusOK, att.snapshot())
}

func (s *Server) handleProviderOAuthCancelAttempt(w http.ResponseWriter, r *http.Request, id string) {
	mgr := s.oauthManager()
	mgr.mu.Lock()
	att, ok := mgr.attempts[id]
	if ok {
		delete(mgr.attempts, id)
	}
	mgr.mu.Unlock()

	if !ok {
		writeJSONError(w, http.StatusNotFound, "attempt not found")
		return
	}

	att.mu.Lock()
	att.cancelled = true
	if att.status == "working" {
		att.status = "ended"
		att.prompt = nil
		att.message = roamauth.Messages.Render(roamauth.Message("cancelled"))
		att.finishedAt = time.Now()
		att.markChangedLocked()
	}
	att.mu.Unlock()

	att.cancel()

	timer := time.NewTimer(providerOAuthCancelWait)
	defer timer.Stop()
	select {
	case <-att.done:
	case <-timer.C:
	case <-r.Context().Done():
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"cancelled": true,
		"attempt":   id,
		"status":    "ended",
		"message":   roamauth.Messages.Render(roamauth.Message("cancelled")),
	})
}
