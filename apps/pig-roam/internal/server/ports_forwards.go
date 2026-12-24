package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxPortForwardsCount = 100
	maxPortForwardName   = 40
	maxPortsBodyBytes    = 16 * 1024
	portProbeTimeout     = 1 * time.Second
)

// PortForwardRecord describes one managed port-forward entry persisted by PiG Roam.
type PortForwardRecord struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	LocalHost  string `json:"localHost"`
	LocalPort  int    `json:"localPort"`
	TargetPort int    `json:"targetPort"`
	URL        string `json:"url"`
	Public     bool   `json:"public"`
	OpenedBy   string `json:"openedBy"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// PortForwardView adds optional loopback TCP health probe status to PortForwardRecord.
type PortForwardView struct {
	PortForwardRecord
	Probed     bool   `json:"probed"`
	Healthy    bool   `json:"healthy"`
	LatencyMs  int64  `json:"latencyMs,omitempty"`
	ProbeError string `json:"probeError,omitempty"`
}

var portForwardIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

func validateLoopbackBindHost(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if host == "" {
		return "127.0.0.1", nil
	}
	switch host {
	case "127.0.0.1", "::1":
		return host, nil
	default:
		return "", errors.New("localHost must be loopback (127.0.0.1 or ::1)")
	}
}

func validatePortNumber(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	return nil
}

func validateForwardName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", nil
	}
	if utf8.RuneCountInString(name) > maxPortForwardName {
		return "", errors.New("forward name must be at most 40 characters")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("forward name contains invalid control characters")
		}
	}
	return name, nil
}

func forwardURL(localHost string, localPort int) string {
	return fmt.Sprintf("http://%s", net.JoinHostPort(localHost, strconv.Itoa(localPort)))
}

func probeLoopbackPort(ctx context.Context, localHost string, localPort int) (bool, int64, string) {
	host, err := validateLoopbackBindHost(localHost)
	if err != nil {
		return false, 0, err.Error()
	}
	if err := validatePortNumber(localPort); err != nil {
		return false, 0, err.Error()
	}
	start := time.Now()
	dialer := net.Dialer{Timeout: portProbeTimeout}
	conn, dialErr := dialer.DialContext(ctx, "tcp", forwardAddress(host, localPort))
	latencyMs := time.Since(start).Milliseconds()
	if conn != nil {
		_ = conn.Close()
	}
	if dialErr != nil {
		return false, latencyMs, dialErr.Error()
	}
	return true, latencyMs, ""
}

type portForwardsFile struct {
	Version  int                 `json:"version"`
	Forwards []PortForwardRecord `json:"forwards"`
}

func (s *Server) loadPortForwardsLocked() (string, string, []PortForwardRecord, error) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		return "", "", nil, err
	}
	fileName := "port-forwards.json"
	fullPath := filepath.Join(dataDir, fileName)
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return dataDir, fileName, []PortForwardRecord{}, nil
		}
		return "", "", nil, err
	}
	var doc portForwardsFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return dataDir, fileName, []PortForwardRecord{}, nil
	}
	if doc.Forwards == nil {
		doc.Forwards = []PortForwardRecord{}
	}
	return dataDir, fileName, doc.Forwards, nil
}

func (s *Server) portForwardViews(ctx context.Context, forwards []PortForwardRecord, doProbe bool) []PortForwardView {
	out := make([]PortForwardView, 0, len(forwards))
	for _, rec := range forwards {
		v := PortForwardView{PortForwardRecord: rec}
		if doProbe {
			healthy, lat, errMsg := s.probeForward(ctx, rec)
			v.Probed = true
			v.Healthy = healthy
			v.LatencyMs = lat
			v.ProbeError = errMsg
		}
		out = append(out, v)
	}
	return out
}

// handlePortsForwards serves GET/POST/DELETE /api/ports/forwards (AudienceOwner).
func (s *Server) handlePortsForwards(w http.ResponseWriter, r *http.Request) {
	b := s.ensureBatchState()

	switch r.Method {
	case http.MethodGet:
		b.portsMu.Lock()
		_, _, forwards, err := s.loadPortForwardsLocked()
		var copied []PortForwardRecord
		if err == nil {
			copied = append([]PortForwardRecord(nil), forwards...)
		}
		b.portsMu.Unlock()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		probeQ := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("probe")))
		doProbe := probeQ == "1" || probeQ == "true"
		views := s.portForwardViews(r.Context(), copied, doProbe)
		writeJSON(w, http.StatusOK, map[string]any{
			"forwards": views,
			"count":    len(views),
		})
	case http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			LocalHost  string `json:"localHost"`
			LocalPort  int    `json:"localPort"`
			Port       int    `json:"port"`
			TargetPort int    `json:"targetPort"`
			Public     bool   `json:"public"`
			OpenedBy   string `json:"openedBy"`
			Probe      bool   `json:"probe"`
		}
		if status, msg := decodeLimitedJSON(r, maxPortsBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		localHost, err := validateLoopbackBindHost(req.LocalHost)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		localPort := req.LocalPort
		if localPort == 0 {
			localPort = req.Port
		}
		if err := validatePortNumber(localPort); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		targetPort := req.TargetPort
		if targetPort == 0 {
			targetPort = localPort
		}
		if err := validatePortNumber(targetPort); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		name, err := validateForwardName(req.Name)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		openedBy := strings.ToLower(strings.TrimSpace(req.OpenedBy))
		if openedBy == "" {
			openedBy = "person"
		}
		if openedBy != "person" && openedBy != "agent" {
			writeJSONError(w, http.StatusBadRequest, "openedBy must be person or agent")
			return
		}
		id := strings.TrimSpace(req.ID)
		if id != "" && !portForwardIDPattern.MatchString(id) {
			writeJSONError(w, http.StatusBadRequest, "invalid forward id")
			return
		}

		b.portsMu.Lock()
		defer b.portsMu.Unlock()
		dataDir, fileName, forwards, err := s.loadPortForwardsLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if id == "" {
			id = randomHexID("pf_")
		}
		updatedIdx := -1
		for i, f := range forwards {
			if f.ID == id {
				updatedIdx = i
				break
			}
		}
		if updatedIdx < 0 && len(forwards) >= maxPortForwardsCount {
			writeJSONError(w, http.StatusBadRequest, "maximum port forwards limit reached")
			return
		}

		var rec PortForwardRecord
		statusCode := http.StatusCreated
		if updatedIdx >= 0 {
			rec = forwards[updatedIdx]
			rec.Name = name
			rec.LocalHost = localHost
			rec.LocalPort = localPort
			rec.TargetPort = targetPort
			rec.URL = forwardURL(localHost, localPort)
			rec.Public = req.Public
			rec.OpenedBy = openedBy
			rec.UpdatedAt = now
			forwards[updatedIdx] = rec
			statusCode = http.StatusOK
		} else {
			rec = PortForwardRecord{
				ID:         id,
				Name:       name,
				LocalHost:  localHost,
				LocalPort:  localPort,
				TargetPort: targetPort,
				URL:        forwardURL(localHost, localPort),
				Public:     req.Public,
				OpenedBy:   openedBy,
				CreatedAt:  now,
				UpdatedAt:  now,
			}
			forwards = append(forwards, rec)
		}
		if err := s.tunnels.refuseLoop(rec, forwards); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		keep, undo, err := s.tunnels.set(rec)
		if err != nil {
			writeJSONError(w, http.StatusConflict, "the port could not be opened: "+err.Error())
			return
		}
		if err := writeJSONViaTempAtomic(dataDir, fileName, portForwardsFile{Version: 1, Forwards: forwards}); err != nil {
			undo()
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		keep()

		view := PortForwardView{PortForwardRecord: rec}
		if req.Probe {
			healthy, lat, errMsg := s.probeForward(r.Context(), rec)
			view.Probed = true
			view.Healthy = healthy
			view.LatencyMs = lat
			view.ProbeError = errMsg
		}
		writeJSON(w, statusCode, map[string]any{
			"forward":  view,
			"forwards": s.portForwardViews(r.Context(), forwards, false),
			"count":    len(forwards),
		})
	case http.MethodDelete:
		if !s.requireStrictDeleteHeaders(w, r) {
			return
		}
		id, status, msg := extractDeleteID(r, "/api/ports/forwards", maxPortsBodyBytes)
		if status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if id == "" || !portForwardIDPattern.MatchString(id) {
			writeJSONError(w, http.StatusBadRequest, "valid forward id is required")
			return
		}
		b.portsMu.Lock()
		defer b.portsMu.Unlock()
		dataDir, fileName, forwards, err := s.loadPortForwardsLocked()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		next := make([]PortForwardRecord, 0, len(forwards))
		found := false
		for _, f := range forwards {
			if f.ID == id {
				found = true
				continue
			}
			next = append(next, f)
		}
		if !found {
			writeJSONError(w, http.StatusNotFound, "port forward not found")
			return
		}
		if err := writeJSONViaTempAtomic(dataDir, fileName, portForwardsFile{Version: 1, Forwards: next}); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.tunnels.remove(id)
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted":  id,
			"forwards": s.portForwardViews(r.Context(), next, false),
			"count":    len(next),
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
