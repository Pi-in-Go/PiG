package runtime

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// MaxSafeTaskID matches JS Number.MAX_SAFE_INTEGER so out-of-range task IDs are never rounded (upstream 1bef2bbfe).
	MaxSafeTaskID int64 = 9007199254740991
	// RequestsStateFileName persists Wave 19C request outcomes and wakes inside <dataDir>.
	RequestsStateFileName = "requests_w19c.json"
	// GenericWakePlacementError avoids persisting wire answers/results into retry error state (upstream 1bef2bbfe).
	GenericWakePlacementError = "request wake placement failed"
	// GenericQuestionPlacementError avoids persisting wire question replies into retry error state (upstream fd83addcb).
	GenericQuestionPlacementError = "Question reply placement failed"
)

// ErrInvalidRequest marks caller input validation errors (mapped to HTTP 400).
var ErrInvalidRequest = errors.New("invalid request")

// RequestOutcomeKind enumerates settled request outcomes (upstream 55973e8f1 / e2e2288af).
type RequestOutcomeKind string

const (
	OutcomeResolved  RequestOutcomeKind = "resolved"
	OutcomeDeclined  RequestOutcomeKind = "declined"
	OutcomeExpired   RequestOutcomeKind = "expired"
	OutcomeClosed    RequestOutcomeKind = "closed"
	OutcomeWithdrawn RequestOutcomeKind = "withdrawn"
)

// RequestAnswer captures one person's answer to a request.
type RequestAnswer struct {
	Person string          `json:"person"`
	Name   string          `json:"name,omitempty"`
	Answer json.RawMessage `json:"answer,omitempty"`
}

// RequestOutcome records how a request settled (stored permanently until its place is removed).
type RequestOutcome struct {
	Kind    RequestOutcomeKind `json:"kind"`
	Result  json.RawMessage    `json:"result,omitempty"`
	Answers []RequestAnswer    `json:"answers,omitempty"`
}

// RequestOutcomeState mirrors upstream RequestOutcomeOf: "open", "gone", or a settled RequestOutcome.
type RequestOutcomeState struct {
	Kind    string          `json:"kind"` // "open" | "gone" | "resolved" | "declined" | "expired" | "withdrawn"
	Result  json.RawMessage `json:"result,omitempty"`
	Answers []RequestAnswer `json:"answers,omitempty"`
}

// RequestSettlementBy names the single person who answered a request when visible.
type RequestSettlementBy struct {
	Person string `json:"person"`
	Name   string `json:"name"`
}

// RequestSettlement formats a settled request's outcome (upstream e2e2288af, 6893f6b06, 771b30b26).
type RequestSettlement struct {
	Kind   RequestOutcomeKind   `json:"kind"`
	By     *RequestSettlementBy `json:"by,omitempty"`
	Answer json.RawMessage      `json:"answer,omitempty"`
	// Label reads "Approved" for a resolved granted role or elevation request (upstream 771b30b26).
	Label string `json:"label,omitempty"`
}

// RequestRecord stores one raised request.
type RequestRecord struct {
	ID         string             `json:"id"`
	Key        string             `json:"key,omitempty"`
	Type       string             `json:"type"`
	PlaceID    string             `json:"placeId,omitempty"`
	SessionID  string             `json:"sessionId,omitempty"`
	TaskID     *int64             `json:"taskId,omitempty"`
	Notice     bool               `json:"notice"` // Decided at raise time (upstream 6893f6b06).
	CreatedAt  time.Time          `json:"createdAt"`
	UpdatedAt  time.Time          `json:"updatedAt"`
	Outcome    *RequestOutcome    `json:"outcome,omitempty"`
	Settlement *RequestSettlement `json:"settlement,omitempty"`
}

// IsGrantOrElevation reports whether a request type grants a role or elevation (upstream 771b30b26).
func IsGrantOrElevation(reqType string) bool {
	t := strings.ToLower(strings.TrimSpace(reqType))
	switch t {
	case "grant-role", "grant_role", "role-grant", "role_grant",
		"ask-role", "ask_role", "pi.things.ask-role", "p4.things.ask-role",
		"elevation", "elevate", "ask-elevation", "ask_elevation",
		"pi.things.ask-elevation", "p4.things.ask-elevation",
		"p4.things.grant-role", "p4.things.elevation":
		return true
	default:
		return strings.Contains(t, "elevation") ||
			strings.Contains(t, "grant-role") || strings.Contains(t, "grant_role") ||
			strings.Contains(t, "ask-role") || strings.Contains(t, "ask_role")
	}
}

// RequestWakeDelivery tracks a wake queued for a raising task when Notice is false (upstream b4b8ee3ae, 1bef2bbfe).
type RequestWakeDelivery struct {
	ID           string             `json:"id"`
	RequestID    string             `json:"requestId"`
	PlaceID      string             `json:"placeId,omitempty"`
	SessionID    string             `json:"sessionId,omitempty"`
	TaskID       int64              `json:"taskId"`
	OutcomeKind  RequestOutcomeKind `json:"outcomeKind"`
	Acknowledged bool               `json:"acknowledged"`
	Attempts     int                `json:"attempts"`
	LastError    string             `json:"lastError,omitempty"`
	CreatedAt    time.Time          `json:"createdAt"`
}

// InboxRevisionState splits newest request change from access revision (upstream fd83addcb inbox-revision.ts).
type InboxRevisionState struct {
	Revision string `json:"revision"`
	Newest   string `json:"newest"`
	Access   string `json:"access"`
}

// FormatInboxRevision matches upstream inboxRevision(newest, access).
func FormatInboxRevision(newest, access string) string {
	if newest == "" {
		return ""
	}
	return newest + ":" + access
}

// InboxRevisionAccess matches upstream accessOf(revision).
func InboxRevisionAccess(revision string) string {
	idx := strings.IndexByte(revision, ':')
	if idx < 0 {
		return revision
	}
	return revision[idx+1:]
}

// SettlementOf computes a RequestSettlement from a RequestRecord's outcome (upstream 6893f6b06, 771b30b26, e2e2288af).
func SettlementOf(reqType string, outcome *RequestOutcome) *RequestSettlement {
	if outcome == nil {
		return nil
	}
	s := &RequestSettlement{Kind: outcome.Kind}
	if outcome.Kind != OutcomeResolved && outcome.Kind != OutcomeDeclined {
		return s
	}
	if outcome.Kind == OutcomeResolved && IsGrantOrElevation(reqType) {
		s.Label = "Approved"
	}
	var nonNull []RequestAnswer
	var declinedBy *RequestSettlementBy
	for _, a := range outcome.Answers {
		if outcome.Kind == OutcomeDeclined && declinedBy == nil && strings.TrimSpace(a.Name) != "" {
			declinedBy = &RequestSettlementBy{
				Person: a.Person,
				Name:   a.Name,
			}
		}
		trimmed := strings.TrimSpace(string(a.Answer))
		if trimmed != "" && trimmed != "null" {
			nonNull = append(nonNull, a)
		}
	}
	if outcome.Kind == OutcomeDeclined {
		if len(outcome.Answers) == 1 && declinedBy != nil {
			s.By = declinedBy
		} else if len(nonNull) == 1 && strings.TrimSpace(nonNull[0].Name) != "" {
			s.By = &RequestSettlementBy{
				Person: nonNull[0].Person,
				Name:   nonNull[0].Name,
			}
		}
		return s
	}
	// One person answered: attribute their own answer directly (upstream 6893f6b06).
	if len(nonNull) == 1 && strings.TrimSpace(nonNull[0].Name) != "" {
		s.By = &RequestSettlementBy{
			Person: nonNull[0].Person,
			Name:   nonNull[0].Name,
		}
		if len(nonNull[0].Answer) > 0 {
			s.Answer = append(json.RawMessage(nil), nonNull[0].Answer...)
		}
		return s
	}
	if len(outcome.Result) > 0 {
		s.Answer = append(json.RawMessage(nil), outcome.Result...)
	}
	return s
}

// RaiseRequestInput configures RequestStore.Raise.
type RaiseRequestInput struct {
	ID        string
	Key       string
	Type      string
	PlaceID   string
	SessionID string
	TaskID    *int64
	// Notice defaults to true when nil; false suppresses conversation status entries and wakes TaskID on settlement.
	Notice *bool
}

type persistedRequestsState struct {
	Requests map[string]*RequestRecord       `json:"requests"`
	Wakes    map[string]*RequestWakeDelivery `json:"wakes"`
	Newest   string                          `json:"newest"`
	Access   string                          `json:"access"`
}

// RequestStore manages Wave 19C request lifecycle state, settlements, and task wakes.
type RequestStore struct {
	mu       sync.Mutex
	filePath string
	requests map[string]*RequestRecord
	wakes    map[string]*RequestWakeDelivery
	newest   string
	access   string
}

// OpenRequestStore loads or initializes a persisted RequestStore at filePath (or in-memory if empty).
func OpenRequestStore(filePath string) (*RequestStore, error) {
	st := &RequestStore{
		filePath: strings.TrimSpace(filePath),
		requests: make(map[string]*RequestRecord),
		wakes:    make(map[string]*RequestWakeDelivery),
		access:   newRequestToken("acc"),
	}
	if st.filePath == "" {
		return st, nil
	}
	raw, err := os.ReadFile(st.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return nil, fmt.Errorf("read requests store %s: %w", st.filePath, err)
	}
	var snap persistedRequestsState
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("parse requests store %s: %w", st.filePath, err)
	}
	if snap.Requests != nil {
		st.requests = snap.Requests
	}
	if snap.Wakes != nil {
		st.wakes = snap.Wakes
	}
	st.newest = snap.Newest
	if snap.Access != "" {
		st.access = snap.Access
	}
	return st, nil
}

func newRequestToken(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

func (s *RequestStore) persistLocked() error {
	if s.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(persistedRequestsState{
		Requests: s.requests,
		Wakes:    s.wakes,
		Newest:   s.newest,
		Access:   s.access,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func cloneRecord(r *RequestRecord) *RequestRecord {
	if r == nil {
		return nil
	}
	out := *r
	if r.TaskID != nil {
		v := *r.TaskID
		out.TaskID = &v
	}
	if r.Outcome != nil {
		oc := *r.Outcome
		if len(r.Outcome.Result) > 0 {
			oc.Result = append(json.RawMessage(nil), r.Outcome.Result...)
		}
		if len(r.Outcome.Answers) > 0 {
			oc.Answers = append([]RequestAnswer(nil), r.Outcome.Answers...)
		}
		out.Outcome = &oc
	}
	if r.Settlement != nil {
		st := *r.Settlement
		if r.Settlement.By != nil {
			by := *r.Settlement.By
			st.By = &by
		}
		if len(r.Settlement.Answer) > 0 {
			st.Answer = append(json.RawMessage(nil), r.Settlement.Answer...)
		}
		out.Settlement = &st
	}
	return &out
}

// Raise inserts or returns an existing keyed request, deciding Notice at raise time (upstream 6893f6b06).
func (s *RequestStore) Raise(in RaiseRequestInput) (*RequestRecord, error) {
	reqType := strings.TrimSpace(in.Type)
	if reqType == "" {
		return nil, fmt.Errorf("%w: request type is required", ErrInvalidRequest)
	}
	if in.TaskID != nil {
		if *in.TaskID < 0 || *in.TaskID > MaxSafeTaskID {
			return nil, fmt.Errorf("%w: taskId %d out of safe integer range", ErrInvalidRequest, *in.TaskID)
		}
	}
	notice := true
	if in.Notice != nil {
		notice = *in.Notice
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if key := strings.TrimSpace(in.Key); key != "" {
		for _, existing := range s.requests {
			if existing.Key == key && existing.PlaceID == strings.TrimSpace(in.PlaceID) {
				return cloneRecord(existing), nil
			}
		}
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = newRequestToken("req")
	}
	if existing, ok := s.requests[id]; ok {
		return cloneRecord(existing), nil
	}
	now := time.Now().UTC()
	rec := &RequestRecord{
		ID:        id,
		Key:       strings.TrimSpace(in.Key),
		Type:      reqType,
		PlaceID:   strings.TrimSpace(in.PlaceID),
		SessionID: strings.TrimSpace(in.SessionID),
		Notice:    notice,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if in.TaskID != nil {
		v := *in.TaskID
		rec.TaskID = &v
	}
	prevNewest := s.newest
	s.requests[id] = rec
	s.newest = newRequestToken("rev")
	if err := s.persistLocked(); err != nil {
		delete(s.requests, id)
		s.newest = prevNewest
		return nil, err
	}
	return cloneRecord(rec), nil
}

// Settle resolves, declines, expires, closes, or withdraws an open request.
// Closed requests remain stored until their workspace or session is removed (upstream fd83addcb).
// When Notice is false and TaskID is present, a task wake is queued instead of a status entry (upstream b4b8ee3ae).
func (s *RequestStore) Settle(requestID string, outcome RequestOutcome) (*RequestRecord, *RequestWakeDelivery, error) {
	id := strings.TrimSpace(requestID)
	if id == "" {
		return nil, nil, fmt.Errorf("%w: request id is required", ErrInvalidRequest)
	}
	switch outcome.Kind {
	case OutcomeResolved, OutcomeDeclined, OutcomeExpired, OutcomeClosed, OutcomeWithdrawn:
	default:
		return nil, nil, fmt.Errorf("%w: invalid outcome kind %q", ErrInvalidRequest, outcome.Kind)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.requests[id]
	if !ok {
		return nil, nil, os.ErrNotExist
	}
	if rec.Outcome != nil {
		return cloneRecord(rec), nil, nil
	}
	prevUpdatedAt := rec.UpdatedAt
	prevNewest := s.newest
	ocCopy := outcome
	if len(outcome.Result) > 0 {
		ocCopy.Result = append(json.RawMessage(nil), outcome.Result...)
	}
	if len(outcome.Answers) > 0 {
		ocCopy.Answers = append([]RequestAnswer(nil), outcome.Answers...)
	}
	rec.Outcome = &ocCopy
	rec.Settlement = SettlementOf(rec.Type, rec.Outcome)
	rec.UpdatedAt = time.Now().UTC()
	s.newest = newRequestToken("rev")

	var wake *RequestWakeDelivery
	if !rec.Notice && rec.TaskID != nil {
		w := &RequestWakeDelivery{
			ID:          newRequestToken("wake"),
			RequestID:   rec.ID,
			PlaceID:     rec.PlaceID,
			SessionID:   rec.SessionID,
			TaskID:      *rec.TaskID,
			OutcomeKind: rec.Outcome.Kind,
			CreatedAt:   rec.UpdatedAt,
		}
		s.wakes[w.ID] = w
		cp := *w
		wake = &cp
	}
	if err := s.persistLocked(); err != nil {
		rec.Outcome = nil
		rec.Settlement = nil
		rec.UpdatedAt = prevUpdatedAt
		s.newest = prevNewest
		if wake != nil {
			delete(s.wakes, wake.ID)
		}
		return nil, nil, err
	}
	return cloneRecord(rec), wake, nil
}

// OutcomeOf returns the live outcome state of requestID: "open", settled RequestOutcome, or "gone" (upstream 55973e8f1).
func (s *RequestStore) OutcomeOf(requestID string) (RequestOutcomeState, *RequestSettlement) {
	id := strings.TrimSpace(requestID)
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.requests[id]
	if !ok {
		return RequestOutcomeState{Kind: "gone"}, nil
	}
	if rec.Outcome == nil {
		return RequestOutcomeState{Kind: "open"}, nil
	}
	state := RequestOutcomeState{
		Kind: string(rec.Outcome.Kind),
	}
	if len(rec.Outcome.Result) > 0 {
		state.Result = append(json.RawMessage(nil), rec.Outcome.Result...)
	}
	if len(rec.Outcome.Answers) > 0 {
		state.Answers = append([]RequestAnswer(nil), rec.Outcome.Answers...)
	}
	var settlement *RequestSettlement
	if rec.Settlement != nil {
		st := *rec.Settlement
		if rec.Settlement.By != nil {
			by := *rec.Settlement.By
			st.By = &by
		}
		if len(rec.Settlement.Answer) > 0 {
			st.Answer = append(json.RawMessage(nil), rec.Settlement.Answer...)
		}
		settlement = &st
	}
	return state, settlement
}

// InboxRevision returns the combined newest:access revision (upstream fd83addcb).
func (s *RequestStore) InboxRevision() InboxRevisionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return InboxRevisionState{
		Revision: FormatInboxRevision(s.newest, s.access),
		Newest:   s.newest,
		Access:   s.access,
	}
}

// BumpAccessRevision rotates the access revision part so clients discard stale reads immediately.
func (s *RequestStore) BumpAccessRevision() (InboxRevisionState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = newRequestToken("acc")
	if err := s.persistLocked(); err != nil {
		return InboxRevisionState{}, err
	}
	return InboxRevisionState{
		Revision: FormatInboxRevision(s.newest, s.access),
		Newest:   s.newest,
		Access:   s.access,
	}, nil
}

// PendingWakes lists unacknowledged notice: false task wake deliveries.
func (s *RequestStore) PendingWakes() []RequestWakeDelivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RequestWakeDelivery, 0)
	for _, w := range s.wakes {
		if !w.Acknowledged {
			out = append(out, *w)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// AcknowledgeWake marks a wake delivered, or records a redacted retry error without leaking results (upstream 1bef2bbfe).
func (s *RequestStore) AcknowledgeWake(wakeID string, failed bool) (*RequestWakeDelivery, error) {
	id := strings.TrimSpace(wakeID)
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.wakes[id]
	if !ok {
		return nil, os.ErrNotExist
	}
	prevAttempts := w.Attempts
	prevAck := w.Acknowledged
	prevLastErr := w.LastError
	w.Attempts++
	if failed {
		w.LastError = GenericWakePlacementError
	} else {
		w.Acknowledged = true
		w.LastError = ""
	}
	if err := s.persistLocked(); err != nil {
		w.Attempts = prevAttempts
		w.Acknowledged = prevAck
		w.LastError = prevLastErr
		return nil, err
	}
	cp := *w
	return &cp, nil
}

// RemovePlace deletes all requests and wakes associated with a removed workspace or asking session (upstream fd83addcb).
func (s *RequestStore) RemovePlace(placeOrSessionID string) (int, error) {
	target := strings.TrimSpace(placeOrSessionID)
	if target == "" {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	removedReqs := make(map[string]*RequestRecord)
	for id, rec := range s.requests {
		if rec.PlaceID == target || rec.SessionID == target {
			removedReqs[id] = rec
		}
	}
	removedWakes := make(map[string]*RequestWakeDelivery)
	for id, w := range s.wakes {
		if w.PlaceID == target || w.SessionID == target {
			removedWakes[id] = w
		}
	}
	if len(removedReqs) == 0 {
		return 0, nil
	}
	prevNewest := s.newest
	for id := range removedReqs {
		delete(s.requests, id)
	}
	for id := range removedWakes {
		delete(s.wakes, id)
	}
	s.newest = newRequestToken("rev")
	if err := s.persistLocked(); err != nil {
		for id, rec := range removedReqs {
			s.requests[id] = rec
		}
		for id, w := range removedWakes {
			s.wakes[id] = w
		}
		s.newest = prevNewest
		return 0, err
	}
	return len(removedReqs), nil
}

// Requests returns the runtime's persisted Wave 19C RequestStore, lazily opening <dataDir>/requests_w19c.json.
func (r *Runtime) Requests() (*RequestStore, error) {
	r.mu.Lock()
	if r.requestStore != nil {
		st := r.requestStore
		r.mu.Unlock()
		return st, nil
	}
	filePath := ""
	if r.dataDir != "" {
		filePath = filepath.Join(r.dataDir, RequestsStateFileName)
	}
	r.mu.Unlock()

	st, err := OpenRequestStore(filePath)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.requestStore == nil {
		r.requestStore = st
	} else {
		st = r.requestStore
	}
	r.mu.Unlock()
	return st, nil
}
