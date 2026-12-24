package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	a2aStoreFilename   = "agent_to_agent.json"
	a2aStoreVersion    = 1
	a2aMaxBodyBytes    = 32 * 1024
	a2aMaxMessageRunes = 8000
	a2aMaxMessages     = 500
	a2aMaxIDRunes      = 128

	a2aInboxOpen    = "open"
	a2aInboxReplies = "replies"

	a2aModeFollowUp = "followUp"
	a2aModeSteer    = "steer"

	a2aStatusOpen     = "open"
	a2aStatusAnswered = "answered"
	a2aStatusStopped  = "stopped"

	a2aAsMessage = "message"
	a2aAsReply   = "reply"

	a2aDefaultSender = "owner"
)

// agentToAgentStoreMu guards atomic read-modify-write cycles on agent_to_agent.json.
var agentToAgentStoreMu sync.Mutex

// AgentToAgentInboxSetting persists a session's configured inbox policy.
// Private sessions always resolve to "replies" regardless of any prior open setting.
type AgentToAgentInboxSetting struct {
	Mode         string `json:"mode"`
	WhilePrivate bool   `json:"whilePrivate"`
	Private      bool   `json:"private"`
	UpdatedAt    string `json:"updatedAt"`
}

// AgentToAgentInboxView is the effective inbox policy returned to API clients.
type AgentToAgentInboxView struct {
	Session   string `json:"session"`
	Inbox     string `json:"inbox"`
	Mode      string `json:"mode"`
	Set       bool   `json:"set"`
	Private   bool   `json:"private"`
	Locked    bool   `json:"locked"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Note      string `json:"note,omitempty"`
}

// AgentToAgentSession summarizes a known session and its effective inbox posture.
type AgentToAgentSession struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	CWD            string `json:"cwd,omitempty"`
	Active         bool   `json:"active"`
	Archived       bool   `json:"archived,omitempty"`
	Private        bool   `json:"private"`
	Inbox          string `json:"inbox"`
	InboxSet       bool   `json:"inboxSet"`
	CanStart       bool   `json:"canStart"`
	PendingReplies int    `json:"pendingReplies,omitempty"`
	UpdatedAt      int64  `json:"updatedAt,omitempty"`
}

// AgentToAgentMessage represents one persisted inter-session message or reply.
type AgentToAgentMessage struct {
	ID         string `json:"id"`
	ExchangeID string `json:"exchangeId"`
	From       string `json:"from"`
	To         string `json:"to"`
	Body       string `json:"body"`
	Mode       string `json:"mode"`
	As         string `json:"as"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
	StoppedAt  string `json:"stoppedAt,omitempty"`
	StoppedBy  string `json:"stoppedBy,omitempty"`
	// Delivery says how far the message got on its way into the receiving chat; none: there is no chat to put it in.
	Delivery string `json:"delivery,omitempty"`
	Error    string `json:"error,omitempty"` // why it could not be delivered
}

// AgentToAgentExchange summarizes one exchange thread grouped by ExchangeID.
type AgentToAgentExchange struct {
	ExchangeID   string `json:"exchangeId"`
	From         string `json:"from"`
	To           string `json:"to"`
	Status       string `json:"status"`
	MessageCount int    `json:"messageCount"`
	LastBody     string `json:"lastBody"`
	UpdatedAt    string `json:"updatedAt"`
}

type agentToAgentStore struct {
	Version  int                                 `json:"version"`
	Messages []AgentToAgentMessage               `json:"messages"`
	Inboxes  map[string]AgentToAgentInboxSetting `json:"inboxes"`
}

// registerAgentToAgentRoutes mounts the AudienceOwner agent-to-agent endpoints.
func (s *Server) registerAgentToAgentRoutes() {
	s.registerRoute("/api/agent-to-agent/list", AudienceOwner, s.guardMutation(s.handleAgentToAgentList))
	s.registerRoute("/api/agent-to-agent/send", AudienceOwner, s.guardMutation(s.handleAgentToAgentSend))
	s.registerRoute("/api/agent-to-agent/answer", AudienceOwner, s.guardMutation(s.handleAgentToAgentAnswer))
	s.registerRoute("/api/agent-to-agent/stop", AudienceOwner, s.guardMutation(s.handleAgentToAgentStop))
	s.registerRoute("/api/agent-to-agent/inbox", AudienceOwner, s.guardMutation(s.handleAgentToAgentInbox))
}

func decodeStrictJSON(r *http.Request, limit int64, dst any) (int, string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return http.StatusBadRequest, "failed to read request body"
	}
	if int64(len(body)) > limit {
		return http.StatusRequestEntityTooLarge, "request body too large"
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return http.StatusBadRequest, "request body is required"
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return http.StatusBadRequest, "invalid json request body: " + err.Error()
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return http.StatusBadRequest, "invalid json request body: unexpected trailing data"
	}
	return 0, ""
}

func validateA2AIdentifier(raw string, label string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", errors.New(label + " is required")
	}
	if utf8.RuneCountInString(id) > a2aMaxIDRunes {
		return "", errors.New(label + " exceeds maximum length")
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return "", errors.New(label + " contains invalid control characters")
		}
	}
	return id, nil
}

func validateA2ABody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", errors.New("body is required")
	}
	if utf8.RuneCountInString(body) > a2aMaxMessageRunes {
		return "", errors.New("body exceeds maximum length")
	}
	return body, nil
}

func validateA2AMode(raw string) (string, error) {
	if raw == "" {
		return a2aModeFollowUp, nil
	}
	switch raw {
	case a2aModeFollowUp, a2aModeSteer:
		return raw, nil
	default:
		return "", errors.New(`mode must be "followUp" or "steer"`)
	}
}

func validateA2AInboxMode(raw string) (string, error) {
	switch raw {
	case a2aInboxOpen, a2aInboxReplies:
		return raw, nil
	default:
		return "", errors.New(`inbox mode must be "open" or "replies"`)
	}
}

func resolveA2AInboxView(session string, setting AgentToAgentInboxSetting, exists bool) AgentToAgentInboxView {
	if !exists {
		return AgentToAgentInboxView{
			Session: session,
			Inbox:   a2aInboxOpen,
			Mode:    a2aInboxOpen,
			Set:     false,
			Private: false,
			Locked:  false,
		}
	}
	if setting.Private {
		return AgentToAgentInboxView{
			Session:   session,
			Inbox:     a2aInboxReplies,
			Mode:      a2aInboxReplies,
			Set:       setting.WhilePrivate && setting.Mode == a2aInboxReplies,
			Private:   true,
			Locked:    true,
			UpdatedAt: setting.UpdatedAt,
		}
	}
	mode := setting.Mode
	set := true
	if setting.WhilePrivate || (mode != a2aInboxOpen && mode != a2aInboxReplies) {
		mode = a2aInboxOpen
		set = false
	}
	return AgentToAgentInboxView{
		Session:   session,
		Inbox:     mode,
		Mode:      mode,
		Set:       set,
		Private:   false,
		Locked:    false,
		UpdatedAt: setting.UpdatedAt,
	}
}

func (s *Server) loadA2AStoreLocked() (string, agentToAgentStore, error) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		return "", agentToAgentStore{}, err
	}
	fullPath := filepath.Join(dataDir, a2aStoreFilename)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return dataDir, agentToAgentStore{
				Version:  a2aStoreVersion,
				Messages: []AgentToAgentMessage{},
				Inboxes:  map[string]AgentToAgentInboxSetting{},
			}, nil
		}
		return "", agentToAgentStore{}, err
	}
	var st agentToAgentStore
	if err := json.Unmarshal(raw, &st); err != nil {
		return dataDir, agentToAgentStore{
			Version:  a2aStoreVersion,
			Messages: []AgentToAgentMessage{},
			Inboxes:  map[string]AgentToAgentInboxSetting{},
		}, nil
	}
	if st.Version == 0 {
		st.Version = a2aStoreVersion
	}
	if st.Messages == nil {
		st.Messages = []AgentToAgentMessage{}
	}
	if st.Inboxes == nil {
		st.Inboxes = map[string]AgentToAgentInboxSetting{}
	}
	return dataDir, st, nil
}

func (s *Server) saveA2AStoreLocked(dataDir string, st agentToAgentStore) error {
	st.Version = a2aStoreVersion
	if st.Messages == nil {
		st.Messages = []AgentToAgentMessage{}
	}
	if st.Inboxes == nil {
		st.Inboxes = map[string]AgentToAgentInboxSetting{}
	}
	if len(st.Messages) > a2aMaxMessages {
		st.Messages = append([]AgentToAgentMessage(nil), st.Messages[len(st.Messages)-a2aMaxMessages:]...)
	}
	return writeJSONViaTempAtomic(dataDir, a2aStoreFilename, st)
}

func hasReplyGrant(messages []AgentToAgentMessage, from, to string) bool {
	// A message sent by `to` to `from` with status "open" grants `from` one reply back.
	grants := 0
	for _, m := range messages {
		if m.Delivery == a2aFailed {
			continue // it reached nobody: it neither grants a reply nor spends one
		}
		if m.From == to && m.To == from && m.As == a2aAsMessage && m.Status != a2aStatusStopped {
			grants++
		} else if m.From == from && m.To == to && m.As == a2aAsReply {
			if grants > 0 {
				grants--
			}
		}
	}
	return grants > 0
}

func buildA2AExchanges(messages []AgentToAgentMessage) []AgentToAgentExchange {
	byID := make(map[string]*AgentToAgentExchange)
	order := make([]string, 0)
	for _, m := range messages {
		ex, ok := byID[m.ExchangeID]
		if !ok {
			ex = &AgentToAgentExchange{
				ExchangeID: m.ExchangeID,
				From:       m.From,
				To:         m.To,
				Status:     m.Status,
			}
			byID[m.ExchangeID] = ex
			order = append(order, m.ExchangeID)
		}
		ex.MessageCount++
		ex.LastBody = m.Body
		ex.UpdatedAt = m.UpdatedAt
		if m.Status == a2aStatusStopped {
			ex.Status = a2aStatusStopped
		} else if ex.Status != a2aStatusStopped {
			ex.Status = m.Status
		}
	}
	out := make([]AgentToAgentExchange, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

func (s *Server) buildA2ASessions(ctx context.Context, st agentToAgentStore, caller string) []AgentToAgentSession {
	byID := make(map[string]*AgentToAgentSession)
	ensure := func(id, name string) *AgentToAgentSession {
		if existing, ok := byID[id]; ok {
			if existing.Name == "" && name != "" {
				existing.Name = name
			}
			return existing
		}
		setting, hasSetting := st.Inboxes[id]
		view := resolveA2AInboxView(id, setting, hasSetting)
		sess := &AgentToAgentSession{
			ID:       id,
			Name:     name,
			Private:  view.Private,
			Inbox:    view.Inbox,
			InboxSet: view.Set,
			CanStart: view.Inbox == a2aInboxOpen && !view.Private,
		}
		if sess.Name == "" {
			sess.Name = id
		}
		byID[id] = sess
		return sess
	}

	if s.cfg.Runtime != nil {
		listCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if convs, err := s.cfg.Runtime.ListDurableConversations(listCtx); err == nil {
			for _, c := range convs {
				id := strings.TrimSpace(c.ID)
				if id == "" {
					continue
				}
				sess := ensure(id, strings.TrimSpace(c.Title))
				sess.CWD = c.CWD
				sess.Active = c.Active
				sess.Archived = c.Archived
				sess.UpdatedAt = c.UpdatedAt
			}
		}
	}

	for id := range st.Inboxes {
		if strings.TrimSpace(id) == "" {
			continue
		}
		ensure(id, id)
	}
	for _, m := range st.Messages {
		if m.From != "" && m.From != a2aDefaultSender {
			ensure(m.From, m.From)
		}
		if m.To != "" && m.To != a2aDefaultSender {
			ensure(m.To, m.To)
		}
	}

	out := make([]AgentToAgentSession, 0, len(byID))
	for _, sess := range byID {
		if caller != "" && sess.ID != caller && hasReplyGrant(st.Messages, caller, sess.ID) {
			sess.PendingReplies = 1
		}
		out = append(out, *sess)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// handleAgentToAgentList serves GET /api/agent-to-agent/list (AudienceOwner).
func (s *Server) handleAgentToAgentList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	caller := strings.TrimSpace(r.URL.Query().Get("session"))
	agentToAgentStoreMu.Lock()
	_, st, err := s.loadA2AStoreLocked()
	var messagesCopy []AgentToAgentMessage
	inboxesCopy := make(map[string]AgentToAgentInboxSetting, len(st.Inboxes))
	if err == nil {
		messagesCopy = append([]AgentToAgentMessage(nil), st.Messages...)
		for k, v := range st.Inboxes {
			inboxesCopy[k] = v
		}
	}
	agentToAgentStoreMu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	snapshot := agentToAgentStore{
		Version:  st.Version,
		Messages: messagesCopy,
		Inboxes:  inboxesCopy,
	}
	sessions := s.buildA2ASessions(r.Context(), snapshot, caller)
	inboxes := make(map[string]AgentToAgentInboxView, len(sessions)+len(inboxesCopy))
	for id, setting := range inboxesCopy {
		inboxes[id] = resolveA2AInboxView(id, setting, true)
	}
	for _, sess := range sessions {
		if _, ok := inboxes[sess.ID]; !ok {
			inboxes[sess.ID] = resolveA2AInboxView(sess.ID, AgentToAgentInboxSetting{}, false)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions":  sessions,
		"messages":  messagesCopy,
		"exchanges": buildA2AExchanges(messagesCopy),
		"inboxes":   inboxes,
	})
}

// handleAgentToAgentSend serves POST /api/agent-to-agent/send (AudienceOwner).
func (s *Server) handleAgentToAgentSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		From       string `json:"from"`
		To         string `json:"to"`
		Body       string `json:"body"`
		Mode       string `json:"mode"`
		ExchangeID string `json:"exchangeId"`
	}
	if status, msg := decodeStrictJSON(r, a2aMaxBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	to, err := validateA2AIdentifier(req.To, "to")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	body, err := validateA2ABody(req.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode, err := validateA2AMode(req.Mode)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	from := a2aDefaultSender
	if strings.TrimSpace(req.From) != "" {
		from, err = validateA2AIdentifier(req.From, "from")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	from, to = canonicalConversationID(from), canonicalConversationID(to)
	if from == to {
		writeJSONError(w, http.StatusBadRequest, "agent-to-agent: cannot send a message to the same session")
		return
	}
	if status, msg := s.a2aUnreachable(r.Context(), from, to); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	exchangeID := strings.TrimSpace(req.ExchangeID)
	if exchangeID != "" {
		exchangeID, err = validateA2AIdentifier(exchangeID, "exchangeId")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	agentToAgentStoreMu.Lock()
	defer agentToAgentStoreMu.Unlock()

	dataDir, st, err := s.loadA2AStoreLocked()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	setting, exists := st.Inboxes[to]
	inboxView := resolveA2AInboxView(to, setting, exists)

	as := a2aAsMessage
	if inboxView.Inbox == a2aInboxReplies {
		if hasReplyGrant(st.Messages, from, to) {
			as = a2aAsReply
		} else {
			writeJSONError(w, http.StatusForbidden, a2aRepliesOnly(to))
			return
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if exchangeID == "" {
		exchangeID = randomHexID("a2a_ex_")
	} else {
		for _, m := range st.Messages {
			if m.ExchangeID == exchangeID && m.Status == a2aStatusStopped {
				writeJSONError(w, http.StatusConflict, "agent-to-agent exchange is stopped")
				return
			}
		}
	}
	msg := AgentToAgentMessage{
		ID:         randomHexID("a2a_"),
		ExchangeID: exchangeID,
		From:       from,
		To:         to,
		Body:       body,
		Mode:       mode,
		As:         as,
		Status:     a2aStatusOpen,
		CreatedAt:  now,
		UpdatedAt:  now,
		Delivery:   s.a2aDeliveryTo(to),
	}
	st.Messages = append(st.Messages, msg)
	if err := s.saveA2AStoreLocked(dataDir, st); err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.deliverA2A(msg)
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":    msg,
		"exchangeId": msg.ExchangeID,
		"as":         msg.As,
		"mode":       msg.Mode,
		"inbox":      inboxView,
	})
}

// handleAgentToAgentAnswer serves POST /api/agent-to-agent/answer (AudienceOwner).
func (s *Server) handleAgentToAgentAnswer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		ExchangeID string `json:"exchangeId"`
		MessageID  string `json:"messageId"`
		From       string `json:"from"`
		Body       string `json:"body"`
		Mode       string `json:"mode"`
	}
	if status, msg := decodeStrictJSON(r, a2aMaxBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	exchangeID := strings.TrimSpace(req.ExchangeID)
	messageID := strings.TrimSpace(req.MessageID)
	if exchangeID == "" && messageID == "" {
		writeJSONError(w, http.StatusBadRequest, "exchangeId or messageId is required")
		return
	}
	body, err := validateA2ABody(req.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode, err := validateA2AMode(req.Mode)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	agentToAgentStoreMu.Lock()
	defer agentToAgentStoreMu.Unlock()

	dataDir, st, err := s.loadA2AStoreLocked()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	targetIdx := -1
	for i := len(st.Messages) - 1; i >= 0; i-- {
		m := st.Messages[i]
		if (messageID != "" && m.ID == messageID) || (exchangeID != "" && m.ExchangeID == exchangeID) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		writeJSONError(w, http.StatusNotFound, "agent-to-agent exchange not found")
		return
	}
	target := st.Messages[targetIdx]
	for _, m := range st.Messages {
		if m.ExchangeID == target.ExchangeID && m.Status == a2aStatusStopped {
			writeJSONError(w, http.StatusConflict, "agent-to-agent exchange is stopped")
			return
		}
	}

	from := target.To
	if strings.TrimSpace(req.From) != "" {
		from, err = validateA2AIdentifier(req.From, "from")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		from = canonicalConversationID(from)
		if from == target.From {
			writeJSONError(w, http.StatusBadRequest, "agent-to-agent: reply cannot share sender with target message")
			return
		}
	}
	if status, msg := s.a2aUnreachable(r.Context(), from, target.From); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	// A reply lets nobody answer it: only a message does, or an open inbox.
	setting, exists := st.Inboxes[target.From]
	if target.As == a2aAsReply && resolveA2AInboxView(target.From, setting, exists).Inbox == a2aInboxReplies && !hasReplyGrant(st.Messages, from, target.From) {
		writeJSONError(w, http.StatusForbidden, a2aRepliesOnly(target.From))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	st.Messages[targetIdx].Status = a2aStatusAnswered
	st.Messages[targetIdx].UpdatedAt = now
	reply := AgentToAgentMessage{
		ID:         randomHexID("a2a_"),
		ExchangeID: target.ExchangeID,
		From:       from,
		To:         target.From,
		Body:       body,
		Mode:       mode,
		As:         a2aAsReply,
		Status:     a2aStatusAnswered,
		CreatedAt:  now,
		UpdatedAt:  now,
		Delivery:   s.a2aDeliveryTo(target.From),
	}
	st.Messages = append(st.Messages, reply)
	if err := s.saveA2AStoreLocked(dataDir, st); err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.deliverA2A(reply)
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":    reply,
		"exchangeId": reply.ExchangeID,
		"status":     reply.Status,
	})
}

// handleAgentToAgentStop serves POST /api/agent-to-agent/stop (AudienceOwner).
func (s *Server) handleAgentToAgentStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		ExchangeID string `json:"exchangeId"`
		MessageID  string `json:"messageId"`
		By         string `json:"by"`
	}
	if status, msg := decodeStrictJSON(r, a2aMaxBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	exchangeID := strings.TrimSpace(req.ExchangeID)
	messageID := strings.TrimSpace(req.MessageID)
	if exchangeID == "" && messageID == "" {
		writeJSONError(w, http.StatusBadRequest, "exchangeId or messageId is required")
		return
	}
	stoppedBy := a2aDefaultSender
	if strings.TrimSpace(req.By) != "" {
		var err error
		stoppedBy, err = validateA2AIdentifier(req.By, "by")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	agentToAgentStoreMu.Lock()
	defer agentToAgentStoreMu.Unlock()

	dataDir, st, err := s.loadA2AStoreLocked()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	resolvedExchange := exchangeID
	if resolvedExchange == "" && messageID != "" {
		for _, m := range st.Messages {
			if m.ID == messageID {
				resolvedExchange = m.ExchangeID
				break
			}
		}
	}
	if resolvedExchange == "" {
		writeJSONError(w, http.StatusNotFound, "agent-to-agent exchange not found")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var stopped []string
	for i := range st.Messages {
		if st.Messages[i].ExchangeID == resolvedExchange {
			st.Messages[i].Status = a2aStatusStopped
			st.Messages[i].StoppedAt = now
			st.Messages[i].StoppedBy = stoppedBy
			st.Messages[i].UpdatedAt = now
			stopped = append(stopped, st.Messages[i].ID)
		}
	}
	if len(stopped) == 0 {
		writeJSONError(w, http.StatusNotFound, "agent-to-agent exchange not found")
		return
	}
	if err := s.saveA2AStoreLocked(dataDir, st); err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.a2aRuns.cancel(stopped...)
	writeJSON(w, http.StatusOK, map[string]any{
		"stopped":    true,
		"exchangeId": resolvedExchange,
		"affected":   len(stopped),
		"status":     a2aStatusStopped,
	})
}

// handleAgentToAgentInbox serves GET/PUT /api/agent-to-agent/inbox (AudienceOwner).
func (s *Server) handleAgentToAgentInbox(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		session, err := validateA2AIdentifier(r.URL.Query().Get("session"), "session")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		agentToAgentStoreMu.Lock()
		_, st, err := s.loadA2AStoreLocked()
		setting, exists := st.Inboxes[session]
		agentToAgentStoreMu.Unlock()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resolveA2AInboxView(session, setting, exists))

	case http.MethodPut:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			Session string `json:"session"`
			Inbox   string `json:"inbox"`
			Mode    string `json:"mode"`
			Private *bool  `json:"private"`
		}
		if status, msg := decodeStrictJSON(r, a2aMaxBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		session, err := validateA2AIdentifier(req.Session, "session")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		rawInbox := strings.TrimSpace(req.Inbox)
		rawMode := strings.TrimSpace(req.Mode)
		if rawInbox != "" && rawMode != "" && rawInbox != rawMode {
			writeJSONError(w, http.StatusBadRequest, "inbox and mode must match when both are provided")
			return
		}
		requested := rawInbox
		if requested == "" {
			requested = rawMode
		}
		if requested == "" && req.Private == nil {
			writeJSONError(w, http.StatusBadRequest, "inbox mode is required")
			return
		}
		if requested != "" {
			if _, err := validateA2AInboxMode(requested); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		agentToAgentStoreMu.Lock()
		defer agentToAgentStoreMu.Unlock()

		dataDir, st, err := s.loadA2AStoreLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}

		existing, hadExisting := st.Inboxes[session]
		isPrivate := hadExisting && existing.Private
		if req.Private != nil {
			isPrivate = *req.Private
		}

		now := time.Now().UTC().Format(time.RFC3339)
		next := AgentToAgentInboxSetting{
			Private:   isPrivate,
			UpdatedAt: now,
		}
		note := ""
		if isPrivate {
			next.Mode = a2aInboxReplies
			next.WhilePrivate = true
			if requested == a2aInboxOpen {
				note = "Private sessions remain locked to replies"
			}
		} else if requested != "" {
			next.Mode = requested
			next.WhilePrivate = false
		} else if hadExisting && !existing.WhilePrivate && (existing.Mode == a2aInboxOpen || existing.Mode == a2aInboxReplies) {
			next.Mode = existing.Mode
			next.WhilePrivate = false
		} else {
			next.Mode = a2aInboxOpen
			next.WhilePrivate = false
		}

		st.Inboxes[session] = next
		if err := s.saveA2AStoreLocked(dataDir, st); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		view := resolveA2AInboxView(session, next, true)
		view.Note = note
		writeJSON(w, http.StatusOK, view)

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
