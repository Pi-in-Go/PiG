package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxPromptSettingsBodyBytes   = 64 * 1024
	maxPromptInstructionsBytes   = 32 * 1024
	maxPromptSettingsEntriesKeys = 256
)

// RoamAgentsFilesSwitches stores per-source AGENTS.md toggle flags.
type RoamAgentsFilesSwitches struct {
	ServerGlobal  bool `json:"serverGlobal"`
	MachineGlobal bool `json:"machineGlobal"`
	WorkingFolder bool `json:"workingFolder"`
}

// RoamTwoSwitches stores user/project toggle flags for skills and templates.
type RoamTwoSwitches struct {
	User    bool `json:"user"`
	Project bool `json:"project"`
}

// RoamPromptSettingsDoc stores persistent prompt configuration for a workspace or global scope.
type RoamPromptSettingsDoc struct {
	Scope        string                  `json:"scope"`
	Instructions string                  `json:"instructions"`
	AgentsFiles  RoamAgentsFilesSwitches `json:"agentsFiles"`
	Skills       RoamTwoSwitches         `json:"skills"`
	Templates    RoamTwoSwitches         `json:"templates"`
	UpdatedAt    string                  `json:"updatedAt,omitempty"`
	// Inherits says the folder has instructions and no switches of its own: the global ones apply.
	Inherits bool `json:"inherits,omitempty"`
}

func defaultRoamPromptSettingsDoc(scope string) RoamPromptSettingsDoc {
	return RoamPromptSettingsDoc{
		Scope:        scope,
		Instructions: "",
		AgentsFiles: RoamAgentsFilesSwitches{
			ServerGlobal:  true,
			MachineGlobal: true,
			WorkingFolder: true,
		},
		Skills: RoamTwoSwitches{
			User:    true,
			Project: true,
		},
		Templates: RoamTwoSwitches{
			User:    true,
			Project: true,
		},
	}
}

var (
	roamPromptMemMu sync.Mutex
	roamPromptMem   = make(map[*Server]map[string]RoamPromptSettingsDoc)
)

func promptSettingsScopeKey(resolvedCWD string) string {
	clean := strings.TrimSpace(resolvedCWD)
	if clean == "" {
		return "global"
	}
	sum := sha256.Sum256([]byte(clean))
	return "ws-" + hex.EncodeToString(sum[:8])
}

func (s *Server) resolvePromptSettingsScope(rawCWD string) (string, string, bool) {
	trimmed := strings.TrimSpace(rawCWD)
	if trimmed == "" || trimmed == "." {
		return "global", "", true
	}
	resolved, ok := s.resolveStrictRequestCWD(trimmed)
	if !ok {
		return "", "", false
	}
	return promptSettingsScopeKey(resolved), resolved, true
}

func (s *Server) promptSettingsDataDir() string {
	if d, err := s.skinDataDir(); err == nil && strings.TrimSpace(d) != "" {
		return d
	}
	if strings.TrimSpace(s.cfg.HomeDir) != "" {
		return filepath.Join(s.cfg.HomeDir, ".pig-roam")
	}
	return ""
}

func (s *Server) loadRoamPromptSettings(scope string) RoamPromptSettingsDoc {
	doc := s.storedRoamPromptSettings(scope)
	if scope != "global" && doc.Inherits {
		global := s.storedRoamPromptSettings("global")
		doc.AgentsFiles, doc.Skills, doc.Templates = global.AgentsFiles, global.Skills, global.Templates
	}
	return doc
}

func (s *Server) storedRoamPromptSettings(scope string) RoamPromptSettingsDoc {
	def := defaultRoamPromptSettingsDoc(scope)
	def.Inherits = scope != "global"
	dataDir := s.promptSettingsDataDir()
	if dataDir == "" {
		roamPromptMemMu.Lock()
		defer roamPromptMemMu.Unlock()
		if m := roamPromptMem[s]; m != nil {
			if doc, ok := m[scope]; ok {
				return doc
			}
		}
		return def
	}
	filePath := filepath.Join(dataDir, "prompt-settings", scope+".json")
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return def
	}
	var doc RoamPromptSettingsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return def
	}
	doc.Scope = scope
	return doc
}

func (s *Server) saveRoamPromptSettings(scope string, doc RoamPromptSettingsDoc) error {
	doc.Scope = scope
	doc.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	dataDir := s.promptSettingsDataDir()
	if dataDir == "" {
		roamPromptMemMu.Lock()
		defer roamPromptMemMu.Unlock()
		m := roamPromptMem[s]
		if m == nil {
			m = make(map[string]RoamPromptSettingsDoc)
			roamPromptMem[s] = m
		}
		if len(m) >= maxPromptSettingsEntriesKeys {
			for k := range m {
				delete(m, k)
				break
			}
		}
		m[scope] = doc
		return nil
	}
	dir := filepath.Join(dataDir, "prompt-settings")
	return writeJSONViaTempAtomic(dir, scope+".json", doc)
}

// handleRoamPromptSettings serves GET/PUT /api/roam/prompt/settings (AudienceOwner).
// Persists prompt instructions and source switches (AGENTS.md, skills, templates) atomically.
func (s *Server) handleRoamPromptSettings(w http.ResponseWriter, r *http.Request) {
	b := s.ensureBatchState()
	b.prefsMu.Lock()
	defer b.prefsMu.Unlock()

	switch r.Method {
	case http.MethodGet:
		scope, resolvedCWD, ok := s.resolvePromptSettingsScope(r.URL.Query().Get("cwd"))
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		doc := s.loadRoamPromptSettings(scope)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"scope":        doc.Scope,
			"cwd":          resolvedCWD,
			"instructions": doc.Instructions,
			"agentsFiles":  doc.AgentsFiles,
			"skills":       doc.Skills,
			"templates":    doc.Templates,
			"updatedAt":    doc.UpdatedAt,
		})

	case http.MethodPut:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			CWD          string                   `json:"cwd"`
			Instructions *string                  `json:"instructions,omitempty"`
			AgentsFiles  *RoamAgentsFilesSwitches `json:"agentsFiles,omitempty"`
			Skills       *RoamTwoSwitches         `json:"skills,omitempty"`
			Templates    *RoamTwoSwitches         `json:"templates,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPromptSettingsBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		rawCWD := req.CWD
		if strings.TrimSpace(rawCWD) == "" {
			rawCWD = r.URL.Query().Get("cwd")
		}
		scope, resolvedCWD, ok := s.resolvePromptSettingsScope(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		doc := s.loadRoamPromptSettings(scope)
		if req.Instructions != nil {
			if len(*req.Instructions) > maxPromptInstructionsBytes {
				writeJSONError(w, http.StatusBadRequest, "instructions exceed maximum length")
				return
			}
			doc.Instructions = *req.Instructions
		}
		if req.AgentsFiles != nil || req.Skills != nil || req.Templates != nil {
			doc.Inherits = false
		}
		if req.AgentsFiles != nil {
			doc.AgentsFiles = *req.AgentsFiles
		}
		if req.Skills != nil {
			doc.Skills = *req.Skills
		}
		if req.Templates != nil {
			doc.Templates = *req.Templates
		}
		if err := s.saveRoamPromptSettings(scope, doc); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		doc = s.loadRoamPromptSettings(scope)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"scope":        doc.Scope,
			"cwd":          resolvedCWD,
			"instructions": doc.Instructions,
			"agentsFiles":  doc.AgentsFiles,
			"skills":       doc.Skills,
			"templates":    doc.Templates,
			"updatedAt":    doc.UpdatedAt,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleRoamEndPersonSignIns serves POST /api/roam/people/end-sign-ins (AudienceOwner).
// Revokes all active sign-ins for a non-owner person in the Things world.
func (s *Server) handleRoamEndPersonSignIns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		PersonID string `json:"personId"`
	}
	if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	personID := strings.TrimSpace(req.PersonID)
	if personID == "" {
		writeJSONError(w, http.StatusBadRequest, "personId is required")
		return
	}
	if personID == world.MachineOwner() {
		writeJSONError(w, http.StatusForbidden, "owners cannot be signed out here")
		return
	}
	if _, err := world.PersonDetails(caller, personID); err != nil {
		writeThingsError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.cfg.Runtime.RevokeAllSignInsOf(ctx, personID); err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"personId": personID,
	})
}
