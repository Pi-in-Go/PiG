package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	currentPreferencesVersion = 1
	maxPreferencesBodyBytes   = 16 * 1024
	maxPromptFileReadBytes    = 64 * 1024
)

var agentsFileCandidates = []string{
	"AGENTS.override.md",
	"AGENTS.md",
	"AGENTS.MD",
	"CLAUDE.md",
	"CLAUDE.MD",
}

// PromptAgentsFile describes a discovered AGENTS.md / CLAUDE.md instruction file in the workspace.
type PromptAgentsFile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Source string `json:"source"`
	Bytes  int64  `json:"bytes"`
}

// PromptSkillEntry describes a discovered skill inside the active workspace.
type PromptSkillEntry struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	Path                   string `json:"path"`
	Source                 string `json:"source"`
	DisableModelInvocation bool   `json:"disableModelInvocation,omitempty"`
}

// PromptTemplateEntry describes a discovered prompt template (.md) inside the active workspace.
type PromptTemplateEntry struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argumentHint,omitempty"`
	Path         string `json:"path"`
	Source       string `json:"source"`
}

// WorkspacePromptSources is the response of GET /api/workspace/prompt-sources.
// Upstream: apps/p4/plugins/prompt/{agents-files-found,skills-found,templates-found}.ts.
type WorkspacePromptSources struct {
	CWD         string                `json:"cwd"`
	AgentsFiles []PromptAgentsFile    `json:"agentsFiles"`
	Skills      []PromptSkillEntry    `json:"skills"`
	Templates   []PromptTemplateEntry `json:"templates"`
	Counts      map[string]int        `json:"counts"`
	Untrusted   *UntrustedPrompts     `json:"untrusted,omitempty"`
}

// UntrustedPrompts names the skill and template files of a folder that is not trusted. The agent does not load them, so
// they are not offered. AGENTS.md files are read in any folder.
type UntrustedPrompts struct {
	Skills    []string `json:"skills"`
	Templates []string `json:"templates"`
}

// holdUntrusted takes the skills and templates of a folder that is not trusted out of what is offered.
func (p *WorkspacePromptSources) holdUntrusted() {
	held := &UntrustedPrompts{Skills: []string{}, Templates: []string{}}
	for _, skill := range p.Skills {
		held.Skills = append(held.Skills, skill.Path)
	}
	for _, template := range p.Templates {
		held.Templates = append(held.Templates, template.Path)
	}
	p.Untrusted, p.Skills, p.Templates = held, []PromptSkillEntry{}, []PromptTemplateEntry{}
	p.Counts["skills"], p.Counts["templates"] = 0, 0
}

type parsedFrontmatter struct {
	name                   string
	description            string
	argumentHint           string
	disableModelInvocation bool
}

func parsePromptMarkdownFrontmatter(data []byte) parsedFrontmatter {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	if !strings.HasPrefix(text, "---\n") {
		return parsedFrontmatter{}
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return parsedFrontmatter{}
	}
	var out parsedFrontmatter
	for _, line := range strings.Split(rest[:end], "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, ":"); ok {
			key := strings.ToLower(strings.TrimSpace(k))
			val := strings.Trim(strings.TrimSpace(v), `"'`)
			switch key {
			case "name":
				out.name = val
			case "description":
				out.description = val
			case "argument-hint", "argumenthint":
				out.argumentHint = val
			case "disable-model-invocation", "disablemodelinvocation":
				out.disableModelInvocation = strings.EqualFold(val, "true")
			}
		}
	}
	return out
}

// openJailedFile opens relPath strictly inside root (os.Root) after verifying symlink
// resolution never escapes resolvedRoot and no .git segment is present.
func openJailedWorkspaceFile(root *os.Root, resolvedRoot, relPath string) ([]byte, os.FileInfo, error) {
	cleaned, err := cleanRelWorkspacePath(relPath)
	if err != nil {
		return nil, nil, err
	}
	if err := verifyNoDotGitAfterSymlinks(resolvedRoot, cleaned); err != nil {
		return nil, nil, err
	}
	full := filepath.Join(resolvedRoot, filepath.FromSlash(cleaned))
	evalTarget, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, nil, err
	}
	if !pathWithinDir(evalTarget, resolvedRoot) {
		return nil, nil, errors.New("path escapes workspace root")
	}
	f, err := root.Open(cleaned)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if info.IsDir() {
		return nil, nil, errors.New("path is a directory")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxPromptFileReadBytes))
	if err != nil {
		return nil, nil, err
	}
	return raw, info, nil
}

// DiscoverWorkspacePromptSources discovers AGENTS.md, skills, and prompt templates strictly
// inside workspaceRoot using os.OpenRoot and filepath.EvalSymlinks confinement.
func DiscoverWorkspacePromptSources(workspaceRoot string) (WorkspacePromptSources, error) {
	absRoot, err := filepath.Abs(strings.TrimSpace(workspaceRoot))
	if err != nil {
		return WorkspacePromptSources{}, err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return WorkspacePromptSources{}, err
	}
	root, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		return WorkspacePromptSources{}, err
	}
	defer root.Close()

	res := WorkspacePromptSources{
		CWD:         resolvedRoot,
		AgentsFiles: []PromptAgentsFile{},
		Skills:      []PromptSkillEntry{},
		Templates:   []PromptTemplateEntry{},
	}

	// 1. Workspace AGENTS.md / CLAUDE.md candidates (in root and .pi/.pig config dirs).
	for _, dirRel := range []string{"", ".pi", ".pig"} {
		for _, cand := range agentsFileCandidates {
			rel := cand
			if dirRel != "" {
				rel = dirRel + "/" + cand
			}
			raw, info, err := openJailedWorkspaceFile(root, resolvedRoot, rel)
			if err != nil || info.Size() == 0 {
				continue
			}
			trimmed := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
			if trimmed == "" {
				continue
			}
			res.AgentsFiles = append(res.AgentsFiles, PromptAgentsFile{
				Name:   cand,
				Path:   rel,
				Source: "project",
				Bytes:  info.Size(),
			})
			break
		}
	}

	// 2. Skills inside .pi/skills, .pig/skills, .agents/skills (jailed to os.Root).
	seenSkills := make(map[string]bool)
	skillRoots := []struct {
		rel      string
		looseTop bool
	}{
		{rel: ".pi/skills", looseTop: true},
		{rel: ".pig/skills", looseTop: true},
		{rel: ".agents/skills", looseTop: false},
	}
	var walkSkills func(dirRel string, top, looseTop bool)
	walkSkills = func(dirRel string, top, looseTop bool) {
		if err := verifyNoDotGitAfterSymlinks(resolvedRoot, dirRel); err != nil {
			return
		}
		dirEval, err := filepath.EvalSymlinks(filepath.Join(resolvedRoot, filepath.FromSlash(dirRel)))
		if err != nil || !pathWithinDir(dirEval, resolvedRoot) {
			return
		}
		entries, err := fs.ReadDir(root.FS(), dirRel)
		if err != nil {
			return
		}
		// If SKILL.md is present directly in dirRel, treat dirRel as a single skill leaf.
		for _, e := range entries {
			if e.Name() == "SKILL.md" && !e.IsDir() {
				skillRel := dirRel + "/SKILL.md"
				if raw, _, err := openJailedWorkspaceFile(root, resolvedRoot, skillRel); err == nil {
					fm := parsePromptMarkdownFrontmatter(raw)
					if fm.description != "" && !seenSkills[skillRel] {
						seenSkills[skillRel] = true
						name := fm.name
						if name == "" {
							name = filepath.Base(dirRel)
						}
						res.Skills = append(res.Skills, PromptSkillEntry{
							Name:                   name,
							Description:            fm.description,
							Path:                   skillRel,
							Source:                 "project",
							DisableModelInvocation: fm.disableModelInvocation,
						})
					}
				}
				return
			}
		}
		allowLoose := (top && looseTop) || (!top && !looseTop)
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			childRel := dirRel + "/" + name
			if e.IsDir() {
				walkSkills(childRel, false, looseTop)
				continue
			}
			if allowLoose && strings.HasSuffix(name, ".md") {
				if raw, _, err := openJailedWorkspaceFile(root, resolvedRoot, childRel); err == nil {
					fm := parsePromptMarkdownFrontmatter(raw)
					if fm.description != "" && !seenSkills[childRel] {
						seenSkills[childRel] = true
						sName := fm.name
						if sName == "" {
							sName = strings.TrimSuffix(name, ".md")
						}
						res.Skills = append(res.Skills, PromptSkillEntry{
							Name:                   sName,
							Description:            fm.description,
							Path:                   childRel,
							Source:                 "project",
							DisableModelInvocation: fm.disableModelInvocation,
						})
					}
				}
			}
		}
	}
	for _, sr := range skillRoots {
		walkSkills(sr.rel, true, sr.looseTop)
	}
	sort.Slice(res.Skills, func(i, j int) bool {
		if res.Skills[i].Name != res.Skills[j].Name {
			return res.Skills[i].Name < res.Skills[j].Name
		}
		return res.Skills[i].Path < res.Skills[j].Path
	})

	// 3. Prompt templates inside .pi/prompts and .pig/prompts (direct .md files).
	seenTemplates := make(map[string]bool)
	for _, pDir := range []string{".pi/prompts", ".pig/prompts"} {
		if err := verifyNoDotGitAfterSymlinks(resolvedRoot, pDir); err != nil {
			continue
		}
		dirEval, err := filepath.EvalSymlinks(filepath.Join(resolvedRoot, filepath.FromSlash(pDir)))
		if err != nil || !pathWithinDir(dirEval, resolvedRoot) {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), pDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			tplRel := pDir + "/" + e.Name()
			if seenTemplates[tplRel] {
				continue
			}
			raw, _, err := openJailedWorkspaceFile(root, resolvedRoot, tplRel)
			if err != nil {
				continue
			}
			seenTemplates[tplRel] = true
			fm := parsePromptMarkdownFrontmatter(raw)
			res.Templates = append(res.Templates, PromptTemplateEntry{
				Name:         strings.TrimSuffix(e.Name(), ".md"),
				Description:  fm.description,
				ArgumentHint: fm.argumentHint,
				Path:         tplRel,
				Source:       "project",
			})
		}
	}
	sort.Slice(res.Templates, func(i, j int) bool {
		if res.Templates[i].Name != res.Templates[j].Name {
			return res.Templates[i].Name < res.Templates[j].Name
		}
		return res.Templates[i].Path < res.Templates[j].Path
	})

	res.Counts = map[string]int{
		"agentsFiles": len(res.AgentsFiles),
		"skills":      len(res.Skills),
		"templates":   len(res.Templates),
	}
	return res, nil
}

// handleWorkspacePromptSources serves GET /api/workspace/prompt-sources (AudienceOwner).
func (s *Server) handleWorkspacePromptSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	sources, err := DiscoverWorkspacePromptSources(rootDir)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !projectTrusted(s.agentDir(), rootDir) {
		sources.holdUntrusted()
	}
	writeJSON(w, http.StatusOK, sources)
}

// ---------------------------------------------------------------------------
// Personal Preferences Store: GET/PUT /api/preferences (AudienceSignedIn)
// Upstream: apps/p4/plugins/preferences/{contract,server,store}.ts
// ---------------------------------------------------------------------------

// NotificationPreferences stores per-person notification delivery preferences.
type NotificationPreferences struct {
	Desktop    bool `json:"desktop"`
	Sound      bool `json:"sound"`
	OnComplete bool `json:"onComplete"`
	OnApproval bool `json:"onApproval"`
	OnError    bool `json:"onError"`
}

// PreferencesDoc is the versioned personal preferences document persisted per signed-in person.
type PreferencesDoc struct {
	Version int    `json:"version"`
	Theme   string `json:"theme"`
	Density string `json:"density"`
	Locale  string `json:"locale"`
	// Detail is how much of a turn the transcript shows, 1 (answers only) to 4 (every step).
	Detail        int                     `json:"detail"`
	Notifications NotificationPreferences `json:"notifications"`
	UpdatedAt     string                  `json:"updatedAt,omitempty"`
}

const (
	defaultDetail = 2
	mostDetail    = 4
)

func defaultPreferencesDoc() PreferencesDoc {
	return PreferencesDoc{
		Version: currentPreferencesVersion,
		Theme:   "system",
		Density: "comfortable",
		Locale:  "en",
		Detail:  defaultDetail,
		Notifications: NotificationPreferences{
			Desktop:    false,
			Sound:      false,
			OnComplete: true,
			OnApproval: true,
			OnError:    true,
		},
	}
}

func safePreferenceFileKey(personID string) string {
	var b strings.Builder
	for i := 0; i < len(personID); i++ {
		c := personID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "owner"
	}
	return b.String()
}

func writeJSONViaTempAtomic(dir, filename string, v any) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmpFile, err := os.CreateTemp(dir, ".prefs-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	target := filepath.Join(dir, filename)
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// handlePreferences serves GET/PUT /api/preferences (AudienceSignedIn, bounded JSON body, atomic temp-file write).
func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	caller, _, ok := s.callerForRequest(r)
	if !ok || caller.Kind != "person" || strings.TrimSpace(caller.Person) == "" {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	dataDir, err := s.skinDataDir()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	prefsDir := filepath.Join(dataDir, "preferences")
	fileName := safePreferenceFileKey(caller.Person) + ".json"
	prefsPath := filepath.Join(prefsDir, fileName)

	b := s.ensureBatchState()
	b.prefsMu.Lock()
	defer b.prefsMu.Unlock()

	load := func() PreferencesDoc {
		doc := defaultPreferencesDoc()
		raw, err := os.ReadFile(prefsPath)
		if err != nil {
			return doc
		}
		var stored PreferencesDoc
		if err := json.Unmarshal(raw, &stored); err != nil {
			return doc
		}
		if stored.Version != currentPreferencesVersion {
			return doc
		}
		if stored.Theme == "system" || stored.Theme == "light" || stored.Theme == "dark" {
			doc.Theme = stored.Theme
		}
		if stored.Density == "comfortable" || stored.Density == "compact" {
			doc.Density = stored.Density
		}
		if canonLoc, ok := normalizePreferenceLocale(stored.Locale); ok {
			doc.Locale = canonLoc
		}
		if stored.Detail >= 1 && stored.Detail <= mostDetail {
			doc.Detail = stored.Detail
		}
		doc.Notifications = stored.Notifications
		doc.UpdatedAt = stored.UpdatedAt
		return doc
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, load())
	case http.MethodPut:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			Version       *int    `json:"version"`
			Theme         *string `json:"theme"`
			Density       *string `json:"density"`
			Locale        *string `json:"locale"`
			Detail        *int    `json:"detail"`
			Notifications *struct {
				Desktop    *bool `json:"desktop"`
				Sound      *bool `json:"sound"`
				OnComplete *bool `json:"onComplete"`
				OnApproval *bool `json:"onApproval"`
				OnError    *bool `json:"onError"`
			} `json:"notifications"`
		}
		if status, msg := decodeLimitedJSON(r, maxPreferencesBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if req.Version != nil && *req.Version != currentPreferencesVersion {
			writeJSONError(w, http.StatusBadRequest, "unsupported preferences version")
			return
		}
		cur := load()
		cur.Version = currentPreferencesVersion
		if req.Theme != nil {
			t := strings.ToLower(strings.TrimSpace(*req.Theme))
			if t != "system" && t != "light" && t != "dark" {
				writeJSONError(w, http.StatusBadRequest, "invalid theme preference")
				return
			}
			cur.Theme = t
		}
		if req.Density != nil {
			d := strings.ToLower(strings.TrimSpace(*req.Density))
			if d != "comfortable" && d != "compact" {
				writeJSONError(w, http.StatusBadRequest, "invalid density preference")
				return
			}
			cur.Density = d
		}
		if req.Locale != nil {
			canonLoc, ok := normalizePreferenceLocale(*req.Locale)
			if !ok {
				writeJSONError(w, http.StatusBadRequest, "invalid locale preference")
				return
			}
			cur.Locale = canonLoc
		}
		if req.Detail != nil {
			if *req.Detail < 1 || *req.Detail > mostDetail {
				writeJSONError(w, http.StatusBadRequest, "invalid detail preference")
				return
			}
			cur.Detail = *req.Detail
		}
		if req.Notifications != nil {
			if req.Notifications.Desktop != nil {
				cur.Notifications.Desktop = *req.Notifications.Desktop
			}
			if req.Notifications.Sound != nil {
				cur.Notifications.Sound = *req.Notifications.Sound
			}
			if req.Notifications.OnComplete != nil {
				cur.Notifications.OnComplete = *req.Notifications.OnComplete
			}
			if req.Notifications.OnApproval != nil {
				cur.Notifications.OnApproval = *req.Notifications.OnApproval
			}
			if req.Notifications.OnError != nil {
				cur.Notifications.OnError = *req.Notifications.OnError
			}
		}
		cur.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := writeJSONViaTempAtomic(prefsDir, fileName, cur); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, cur)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
